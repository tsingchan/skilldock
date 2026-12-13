package watch

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestInventoryDistinguishesInstallScope(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(t.TempDir(), "repo")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("XDG_STATE_HOME", "")
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	user := filepath.Join(home, ".agents", "skills", "demo")
	cursor := filepath.Join(home, ".cursor", "skills", "demo")
	scoped := filepath.Join(project, ".claude", "skills", "manual")
	write(filepath.Join(home, ".agents", ".skill-lock.json"), `{"skills":{"demo":{"source":"git@gitlab.example.com:team/tools/demo.git","sourceType":"git"}}}`)
	for _, folder := range []string{user, cursor, scoped} {
		write(filepath.Join(folder, "SKILL.md"), "# Fixture")
	}
	scan := ScanSettings{Roots: []string{project}}
	rows, warnings := New(home, scan).inventory(scan)
	if len(rows) != 3 || len(warnings) > 0 {
		t.Fatalf("unexpected inventory: %+v (%v)", rows, warnings)
	}
	assertRow := func(kind, path, agent, owner, status string, managed bool) {
		t.Helper()
		index := slices.IndexFunc(rows, func(s Skill) bool { return s.LocalPath == path })
		if index < 0 {
			t.Fatalf("missing row for %q", path)
		}
		row := rows[index]
		if row.Kind != kind || row.Managed != managed || row.Owner != owner || row.Status != status ||
			row.Missing || !slices.Contains(row.Locations, Location{Path: path, Agent: agent}) {
			t.Fatalf("%s: %+v", path, row)
		}
	}
	assertRow("user", user, "Codex", "team/tools", "pending", true)
	assertRow("agent", cursor, "Cursor", "", "local", false)
	assertRow("project", scoped, "Claude Code", "", "local", false)
}

func TestAgentDirectorySelectionAndSharedPaths(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	write := func(base, folder, name string) {
		t.Helper()
		dir := filepath.Join(base, folder, "skills", name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# Test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(home, ".agents", "common")
	write(home, ".gemini", "gemini-only")
	write(project, ".github", "copilot-project")
	scan := ScanSettings{Roots: []string{project}}
	a := New(home, scan)
	rows, _ := a.inventory(scan)
	if len(rows) != 1 || len(a.Snapshot().Agents) != 3 {
		t.Fatalf("unexpected defaults: %+v", rows)
	}
	scan.AgentIDs = []string{"gemini-cli", "github-copilot"}
	rows, _ = a.inventory(scan)
	if len(rows) != 3 {
		t.Fatalf("unexpected inventory %+v", rows)
	}
	for _, row := range rows {
		if row.Name == "common" && len(row.Locations) != 2 {
			t.Fatal("shared installation should have two associations")
		}
	}
	if a.SetAgents([]string{"../outside"}, func(ScanSettings) error { return nil }) == nil {
		t.Fatal("accepted unknown agent")
	}
}
