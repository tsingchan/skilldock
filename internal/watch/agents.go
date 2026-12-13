package watch

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type Agent struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Project string `json:"project"`
	User    string `json:"user"`
	Shared  bool   `json:"shared"`
}

var defaultAgentIDs = []string{"claude-code", "cursor", "codex"}

var homeOverrides = map[string]string{
	"claude-code": "CLAUDE_CONFIG_DIR", "autohand-code": "AUTOHAND_HOME",
	"mistral-vibe": "VIBE_HOME", "hermes-agent": "HERMES_HOME", "grok": "GROK_HOME", "reasonix": "REASONIX_HOME",
}

var projectAliases = map[string]string{
	"codex": ".codex", "cursor": ".cursor", "github-copilot": ".github", "cline": ".cline",
	"opencode": ".opencode", "droid": ".factory", "kilo": ".kilo", "pi": ".pi", "gemini-cli": ".gemini",
}

func AgentCatalog() []Agent { return slices.Clone(catalog) }

func selectedAgents(ids []string) []Agent {
	if ids == nil {
		ids = defaultAgentIDs
	}
	selected := []Agent{}
	for _, agent := range catalog {
		if slices.Contains(ids, agent.ID) {
			selected = append(selected, agent)
		}
	}
	return selected
}

func (a *Controller) SetAgents(ids []string, persist func(ScanSettings) error) (err error) {
	agents := selectedAgents(ids)
	if len(agents) != len(ids) {
		return errors.New("Agent 选项无效，请重新选择。")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ctx.Err() != nil || a.state.Running == "update" {
		return errors.New("当前任务结束后再调整 Agent。")
	}
	next := a.scan
	next.AgentIDs = make([]string, len(agents))
	for i, agent := range agents {
		next.AgentIDs[i] = agent.ID
	}
	if a.scan.same(next) {
		return nil
	}
	e := Activity{Title: "调整 Agent 范围", Summary: "已选择 " + countText(len(agents))}
	for _, ag := range catalog {
		was, now := slices.Contains(a.scan.AgentIDs, ag.ID), slices.Contains(next.AgentIDs, ag.ID)
		if was == now {
			continue
		}
		change := "取消选择"
		if now {
			change = "新增选择"
		}
		e.Items = append(e.Items, ActivityItem{Name: ag.Name, State: change})
	}
	if len(e.Items) == 0 {
		return nil
	}
	defer func() { a.logOperation(e, err) }()
	if err := persist(next); err != nil {
		return err
	}
	a.scan = next
	a.scanRemoval, a.scanUndo = nil, nil
	a.state.Agents = agents
	if a.state.Running == "" {
		a.startCheckLocked(agentCheck)
	}
	a.signalChange()
	return nil
}

func agentHome(home string, agent Agent) string {
	if key := homeOverrides[agent.ID]; key != "" {
		if dir := strings.TrimSpace(os.Getenv(key)); filepath.IsAbs(dir) {
			return filepath.Join(dir, "skills")
		}
	}
	if agent.ID == "reasonix" && runtime.GOOS == "windows" && filepath.IsAbs(os.Getenv("APPDATA")) {
		return filepath.Join(os.Getenv("APPDATA"), "reasonix", "skills")
	}
	if agent.ID == "openclaw" {
		for _, old := range []string{".openclaw", ".clawdbot", ".moltbot"} {
			if info, err := os.Stat(filepath.Join(home, old)); err == nil && info.IsDir() {
				return filepath.Join(home, old, "skills")
			}
		}
	}
	if strings.HasPrefix(agent.User, ".config/") {
		if config := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(config) {
			return filepath.Join(config, strings.TrimPrefix(agent.User, ".config/"))
		}
	}
	return filepath.Join(home, agent.User)
}

// Keep all selected aliases. addDiscovered merges matching physical installations.
func agentDirectories(home string, ids []string) ([]skillDirectory, map[string][]string) {
	shared := filepath.Join(home, ".agents", "skills")
	users := []skillDirectory{{path: shared, root: home, kind: "user"}}
	projects := map[string][]string{".agents": {}}
	for _, agent := range selectedAgents(ids) {
		if agent.Shared {
			users[0].agents = append(users[0].agents, agent.Name)
		}
		if agent.User != "" && agent.User != ".agents/skills" {
			users = append(users, skillDirectory{agentHome(home, agent), home, "agent", []string{agent.Name}})
		}
		if agent.ID == "codex" {
			codex := strings.TrimSpace(os.Getenv("CODEX_HOME"))
			if !filepath.IsAbs(codex) {
				codex = filepath.Join(home, ".codex")
			}
			users = append(users, skillDirectory{filepath.Join(codex, "skills"), home, "agent", []string{agent.Name}})
		}
		parent := strings.TrimSuffix(agent.Project, "/skills")
		if agent.Project == "skills" {
			parent = ""
		}
		projects[parent] = append(projects[parent], agent.Name)
		if alias := projectAliases[agent.ID]; alias != "" && alias != parent {
			projects[alias] = append(projects[alias], agent.Name)
		}
	}
	return users, projects
}
