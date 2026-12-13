package watch

import (
	"crypto/rand"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Publish the result together with the dashboard for the matching scan.
// A fast local scan may finish before the UI receives its first busy event.
type RootCheck struct {
	ID         string `json:"id"`
	Path       string `json:"path"`
	Done       bool   `json:"done"`
	Records    int    `json:"records"`
	Unverified int    `json:"unverified"`
	Warning    bool   `json:"warning"`
}

func (check *RootCheck) finish(rows []Skill, warnings []string) *RootCheck {
	if check == nil || check.Done {
		return check
	}
	result := *check
	result.Done = true
	scope := ScanSettings{Roots: []string{check.Path}}
	for _, row := range rows {
		if row.Kind != "project" || !scope.covers(row.Root) {
			continue
		}
		result.Records++
		if row.Status == "error" || row.Status == "unverified" {
			result.Unverified++
		}
	}
	result.Warning = slices.ContainsFunc(warnings, func(warning string) bool {
		// "repo" and "repo-old" can both be registered. Match a path
		// component, not the common prefix of two directory names.
		where, _, _ := strings.Cut(warning, " · ")
		for _, prefix := range []string{"无法读取 ", "无法扫描 "} {
			if path, ok := strings.CutPrefix(where, prefix); ok {
				return scope.covers(filepath.Clean(path))
			}
		}
		return false
	})
	return &result
}

type ScanImpact struct {
	Token      string `json:"token"`
	Records    int    `json:"records"`
	Projects   int    `json:"projects"`
	Exclusions int    `json:"exclusions"`
	Covered    bool   `json:"covered"`
}
type scanRemoval struct {
	impact  ScanImpact
	next    ScanSettings
	path    string
	expires time.Time
}
type scanUndo struct {
	token  string
	before ScanSettings
	target string
}

func (a *Controller) canChangeScanLocked() error {
	if a.ctx.Err() != nil {
		return errors.New("应用正在退出。")
	}
	if a.state.Running == "update" {
		return errors.New("正在写入文件，请稍后调整扫描范围。")
	}
	return nil
}

// Adding a directory or restoring an excluded project is non-destructive.
// Removals always go through PreviewScanRemoval and ConfirmScanRemoval.
func (a *Controller) ChangeScan(action, path string, persist func(ScanSettings) error) (err error) {
	e := Activity{Target: folderName(path)}
	if action == "add-root" {
		e.Title = "添加扫描目录"
		e.Summary = "已纳入项目检查范围"
	}
	if action == "restore-project" {
		e.Title = "恢复项目"
		e.Summary = "已恢复到项目汇总"
	}
	if action == "add-root" {
		if strings.TrimSpace(path) == "" {
			return errors.New("请输入或选择一个项目目录。")
		}
		resolved, err := ResolveRoot(path)
		if err != nil {
			problem := errors.New("无法打开此目录，请确认目录存在且当前账号可以访问。")
			a.logOperation(e, problem)
			return problem
		}
		path = resolved
		e.Target = folderName(resolved)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if e.Title != "" {
		defer func() { a.logOperation(e, err) }()
	}
	if err := a.canChangeScanLocked(); err != nil {
		return err
	}
	next := a.scan
	matches := func(value string) bool { return pathKey(value) == pathKey(path) }
	switch action {
	case "add-root":
		if !slices.ContainsFunc(next.Roots, matches) {
			next.Roots = append(slices.Clone(next.Roots), path)
		}
	case "restore-project":
		if !next.excludes(path) {
			return errors.New("该项目已恢复或不在当前扫描范围内。")
		}
	default:
		return errors.New("请先查看移除范围并确认。")
	}
	next.ExcludedProjects = slices.DeleteFunc(slices.Clone(next.ExcludedProjects), matches)
	if a.scan.same(next) {
		return errors.New("该目录已在扫描列表中，无需重复添加。")
	}
	var check *RootCheck
	if action == "add-root" {
		check = &RootCheck{ID: rand.Text(), Path: path}
	}
	return a.setScanLocked(next, check, persist)
}

func (a *Controller) scanImpactLocked(next ScanSettings, path string) ScanImpact {
	impact := ScanImpact{Covered: next.covers(path) && !next.excludes(path), Exclusions: len(a.scan.ExcludedProjects) - len(next.ExcludedProjects)}
	impact.Exclusions = max(0, impact.Exclusions)
	projects := map[string]bool{}
	for _, row := range a.state.Skills {
		if row.Kind == "project" && (!next.covers(row.Root) || next.excludes(row.Root)) {
			impact.Records++
			projects[pathKey(row.Root)] = true
		}
	}
	impact.Projects = len(projects)
	return impact
}

func (a *Controller) PreviewScanRemoval(action, path string) (ScanImpact, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.canChangeScanLocked(); err != nil {
		return ScanImpact{}, err
	}
	next := a.scan
	matches := func(value string) bool { return pathKey(value) == pathKey(path) }
	switch action {
	case "remove-root":
		next.Roots = slices.DeleteFunc(slices.Clone(next.Roots), matches)
		if len(next.Roots) == len(a.scan.Roots) {
			return ScanImpact{}, errors.New("该目录已不在扫描列表中。")
		}
		next.ExcludedProjects = slices.DeleteFunc(slices.Clone(next.ExcludedProjects), func(project string) bool { return !next.covers(project) })
	case "exclude-project":
		if next.excludes(path) || !slices.ContainsFunc(a.state.Skills, func(s Skill) bool { return s.Kind == "project" && matches(s.Root) }) {
			return ScanImpact{}, errors.New("该项目已不在当前清单中。")
		}
		next.ExcludedProjects = append(slices.Clone(next.ExcludedProjects), path)
	default:
		return ScanImpact{}, errors.New("无法识别的移除操作。")
	}
	impact := a.scanImpactLocked(next, path)
	impact.Token = rand.Text()
	a.scanRemoval = &scanRemoval{impact, next, path, time.Now().Add(10 * time.Minute)}
	return impact, nil
}

func (a *Controller) ConfirmScanRemoval(token string, persist func(ScanSettings) error) (value string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.canChangeScanLocked(); err != nil {
		return "", err
	}
	pending := a.scanRemoval
	if pending == nil || token == "" || token != pending.impact.Token || time.Now().After(pending.expires) {
		return "", errors.New("移除确认已失效，请重新核对。")
	}
	e := Activity{Title: "从汇总移除项目", Target: folderName(pending.path), Summary: fmt.Sprintf("隐藏 %d 条记录，文件保留在原位置", pending.impact.Records)}
	if len(pending.next.Roots) < len(a.scan.Roots) {
		e.Title = "移除扫描目录"
	}
	defer func() { a.logOperation(e, err) }()
	impact := a.scanImpactLocked(pending.next, pending.path)
	impact.Token = token
	if impact != pending.impact {
		return "", errors.New("扫描结果已变化，请重新核对移除范围。")
	}
	undo := &scanUndo{token: rand.Text(), before: a.scan, target: e.Target}
	if err := a.setScanLocked(pending.next, nil, persist); err != nil {
		return "", err
	}
	a.scanUndo = undo
	return undo.token, nil
}

func (a *Controller) UndoScanRemoval(token string, persist func(ScanSettings) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.canChangeScanLocked(); err != nil {
		return err
	}
	if a.scanUndo == nil || a.scanUndo.token != token {
		return errors.New("扫描设置已变化，无法撤销上一次移除。")
	}
	target := a.scanUndo.target
	err := a.setScanLocked(a.scanUndo.before, nil, persist)
	a.logOperation(Activity{Title: "撤销移除", Target: target, Summary: "已恢复原扫描范围"}, err)
	return err
}

func (a *Controller) setScanLocked(next ScanSettings, check *RootCheck, persist func(ScanSettings) error) error {
	if err := persist(next); err != nil {
		return err
	}
	a.scan = next
	a.scanRemoval, a.scanUndo = nil, nil
	a.state.Roots, a.state.ExcludedProjects = next.Roots, next.ExcludedProjects
	if check != nil || a.state.RootCheck != nil && !slices.Contains(next.Roots, a.state.RootCheck.Path) {
		a.state.RootCheck = check
	}
	a.state.Skills = slices.DeleteFunc(slices.Clone(a.state.Skills), func(s Skill) bool {
		return s.Kind == "project" && (!next.covers(s.Root) || next.excludes(s.Root))
	})
	if a.state.Running == "" {
		a.startCheckLocked(scopeCheck)
	}
	a.signalChange()
	return nil
}
