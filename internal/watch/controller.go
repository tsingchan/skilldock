package watch

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

type Controller struct {
	scan         ScanSettings
	home         string
	mu           sync.Mutex
	state        Dashboard
	differences  map[string]Difference
	ctx          context.Context
	cancel       context.CancelFunc
	checks       sync.WaitGroup
	commitLookup sync.Mutex
	commits      map[commitKey]cachedCommit
	stateChanged chan struct{}
	heads        map[repoKey]string
	repair       repairTicket
	removal      removalTicket
	archiveMu    sync.Mutex
	purge        purgeTicket
	scanRemoval  *scanRemoval
	scanUndo     *scanUndo
	history      *activityLog
}

type Dashboard struct {
	Agents           []Agent    `json:"agents"`
	Skills           []Skill    `json:"skills"`
	Roots            []string   `json:"roots"`
	ExcludedProjects []string   `json:"excludedProjects"`
	Warnings         []string   `json:"warnings"`
	Running          string     `json:"running"`
	Checked          time.Time  `json:"checked"`
	RootCheck        *RootCheck `json:"rootCheck,omitempty"`
	ActivityRevision uint64     `json:"activityRevision"`
}

type ScanSettings struct {
	AgentIDs         []string
	Roots            []string
	ExcludedProjects []string
}

func (s ScanSettings) covers(project string) bool {
	return slices.ContainsFunc(s.Roots, func(root string) bool {
		relative, err := filepath.Rel(root, project)
		return err == nil && filepath.IsLocal(relative)
	})
}

func (s ScanSettings) excludes(project string) bool {
	return slices.ContainsFunc(s.ExcludedProjects, func(path string) bool {
		return pathKey(path) == pathKey(project)
	})
}

func (s ScanSettings) same(other ScanSettings) bool {
	return slices.Equal(s.AgentIDs, other.AgentIDs) && slices.Equal(s.Roots, other.Roots) && slices.Equal(s.ExcludedProjects, other.ExcludedProjects)
}

func New(home string, scan ScanSettings) *Controller {
	if scan.AgentIDs == nil {
		scan.AgentIDs = slices.Clone(defaultAgentIDs)
	}
	scan.Roots = append([]string{}, scan.Roots...)
	scan.ExcludedProjects = slices.DeleteFunc(append([]string{}, scan.ExcludedProjects...), func(project string) bool {
		return !scan.covers(project)
	})
	ctx, cancel := context.WithCancel(context.Background())
	return &Controller{home: home, scan: scan, ctx: ctx, cancel: cancel, stateChanged: make(chan struct{}, 1),
		state: Dashboard{Agents: selectedAgents(scan.AgentIDs), Roots: scan.Roots, ExcludedProjects: scan.ExcludedProjects}}
}

func (a *Controller) Changes() <-chan struct{} { return a.stateChanged }

func (a *Controller) signalChange() {
	select {
	case a.stateChanged <- struct{}{}:
	default:
	}
}

// Block new work before exiting. A write that has already started must finish.
func (a *Controller) BeginShutdown() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Running == "update" {
		return false
	}
	a.cancel()
	return true
}

func (a *Controller) WaitForChecks() {
	if !a.BeginShutdown() {
		return
	}
	done := make(chan struct{})
	go func() {
		a.checks.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

func (a *Controller) Preview(_ context.Context, id string) (Difference, error) {
	a.mu.Lock()
	_, ok := a.findLocked(id)
	saved, verified := a.differences[id]
	a.mu.Unlock()
	if !ok {
		return Difference{}, errors.New("找不到该 Skill，请重新检查。")
	}
	if verified {
		return saved, nil
	}
	return Difference{}, errors.New("清单当前没有已确认的文件差异，请返回查看最新状态。")
}

type UpdateResult struct {
	Log           string     `json:"log"`
	Error         string     `json:"error,omitempty"`
	Execution     *Execution `json:"execution,omitempty"`
	Preserved     []string   `json:"preserved,omitempty"`
	BackupWarning string     `json:"backupWarning,omitempty"`
}

func (a *Controller) UpdateConfirmed(id string, protected []string, key string) UpdateResult {
	started := time.Now()
	s, ok := a.beginUpdate(id, protected, key)
	if !ok {
		result := UpdateResult{Error: "检查结果已变化或正在执行其他任务。请重新查看差异后再更新。"}
		a.logInstall("更新 Skill", s, started, result)
		return result
	}
	outcome := applyUpdate(s)
	a.logInstall("更新 Skill", s, started, outcome)
	a.mu.Lock()
	a.startCheckLocked(updatedCheck)
	a.mu.Unlock()
	return outcome
}
func (a *Controller) findLocked(id string) (Skill, bool) {
	i := slices.IndexFunc(a.state.Skills, func(s Skill) bool { return s.ID == id })
	if i < 0 {
		return Skill{}, false
	}
	return a.state.Skills[i], true
}

func (a *Controller) Snapshot() Dashboard {
	a.mu.Lock()
	defer a.mu.Unlock()
	state := a.state
	if a.history != nil {
		state.ActivityRevision = a.history.version.Load()
	}
	return state
}

func (a *Controller) StartLaunchCheck() bool { return a.start(launchCheck) }

func (a *Controller) StartCheck() bool {
	return a.start(manualCheck)
}

func (a *Controller) StartScheduledCheck() bool {
	return a.start(scheduledCheck)
}

func (a *Controller) start(trigger checkTrigger) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ctx.Err() != nil || a.state.Running != "" {
		return false
	}
	a.startCheckLocked(trigger)
	return true
}

func (a *Controller) startCheckLocked(trigger checkTrigger) {
	a.state.Running = "check"
	a.signalChange()
	a.checks.Add(1)
	go a.check(trigger, time.Now())
}

func (a *Controller) check(trigger checkTrigger, started time.Time) {
	scheduled := trigger != launchCheck && trigger != manualCheck && trigger != updatedCheck && trigger != repairCheck
	defer a.checks.Done()
	a.mu.Lock()
	scan := a.scan
	rootCheck := a.state.RootCheck
	previous, priorDiffs, previousHeads := a.state.Skills, a.differences, a.heads
	a.mu.Unlock()
	skills, warnings := a.inventory(scan)
	a.mu.Lock()
	if a.state.Checked.IsZero() && scan.same(a.scan) && rootCheck == a.state.RootCheck {
		a.state.Skills, a.state.Warnings = slices.Clone(skills), warnings
		a.signalChange()
	}
	a.mu.Unlock()
	reused, heads := reusableResults(a.ctx, scheduled, skills, previous, previousHeads)
	scopeRows := make(map[string][]int)
	for i, s := range skills {
		if _, ok := reused[i]; ok {
			skills[i].Status = "cached"
		} else if s.Status == "pending" {
			scopeRows[s.LockPath] = append(scopeRows[s.LockPath], i)
		}
	}
	if len(scopeRows) > 0 {
		if reason := checkRequirements(); reason != "" {
			warnings = append(slices.Clone(warnings), reason)
			for _, indexes := range scopeRows {
				for _, index := range indexes {
					skills[index].Status = "unverified"
				}
			}
			clear(scopeRows)
		}
	}
	repositories := &repositoryPool{}
	defer repositories.close()
	queue := make(chan []int)
	var wg sync.WaitGroup
	for range min(2, len(scopeRows)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for indexes := range queue {
				group := make([]Skill, 0, len(indexes))
				for _, i := range indexes {
					group = append(group, skills[i])
				}
				group = checkScope(a.ctx, group, repositories, scheduled)
				for j, i := range indexes {
					skills[i] = group[j]
				}
			}
		}()
	}
	for _, indexes := range scopeRows {
		queue <- indexes
	}
	close(queue)
	wg.Wait()
	if a.ctx.Err() != nil {
		return
	}
	differences := verifyUpdates(skills, repositories.preview, a.ctx)
	for index, old := range reused {
		old.Locations = skills[index].Locations
		old.NoDirectory = skills[index].NoDirectory
		old.HasRepair = skills[index].HasRepair
		old.Description = skills[index].Description
		skills[index] = old
		if diff, ok := priorDiffs[old.ID]; ok {
			differences[old.ID] = diff
		}
	}
	repositories.checkouts.Range(func(key, value any) bool {
		if repo := value.(*checkout); repo.err == nil {
			heads[key.(repoKey)] = repo.head
		}
		return true
	})
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ctx.Err() != nil {
		return
	}
	if !scan.same(a.scan) || rootCheck != a.state.RootCheck {
		a.startCheckLocked(scopeCheck)
		return
	}
	result := a.state.RootCheck.finish(skills, warnings)
	a.state = Dashboard{Skills: skills, Agents: selectedAgents(scan.AgentIDs), Roots: scan.Roots, ExcludedProjects: scan.ExcludedProjects, Warnings: warnings, Checked: time.Now(), RootCheck: result}
	a.differences = differences
	a.heads = heads
	a.logCheck(trigger, started, a.state, differences)
	a.signalChange()
}

func (a *Controller) beginUpdate(id string, protected []string, key string) (Skill, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.findLocked(id)
	if a.ctx.Err() != nil || a.state.Running != "" || !ok || key == "" || s.UpdateKey != key || !s.canUpdate() || !slices.Equal(s.ProtectedFiles, protected) {
		return s, false
	}
	a.state.Running = "update"
	a.signalChange()
	return s, true
}
