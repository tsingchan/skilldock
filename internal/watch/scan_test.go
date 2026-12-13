package watch

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestScanRemovalAndExclusionKeepOtherProjects(t *testing.T) {
	workspace := t.TempDir()
	shared := filepath.Join(workspace, "alpha")
	beta := filepath.Join(workspace, "beta")
	controller := New(t.TempDir(), ScanSettings{Roots: []string{workspace, shared}})
	controller.state.Running = "check"
	controller.state.Skills = []Skill{{ID: "a", Root: shared, Kind: "project"}, {ID: "b", Root: beta, Kind: "project"}}
	failed := func(ScanSettings) error { return errors.New("settings unavailable") }
	if err := controller.ChangeScan("remove-root", workspace, failed); err == nil {
		t.Fatal("direct removal bypassed confirmation")
	}
	p, err := controller.PreviewScanRemoval("remove-root", workspace)
	if err != nil || p.Records != 1 || p.Projects != 1 || len(controller.Snapshot().Roots) != 2 {
		t.Fatal("unexpected scope preview", p, err)
	}
	if _, err := controller.ConfirmScanRemoval(p.Token, failed); err == nil || len(controller.Snapshot().Roots) != 2 {
		t.Fatal("the scan changed before settings were saved")
	}
	save := func(ScanSettings) error { return nil }
	b, err := controller.PreviewScanRemoval("exclude-project", beta)
	if err != nil || b.Records != 1 {
		t.Fatal(b, err)
	}
	if _, err := controller.ConfirmScanRemoval(p.Token, save); err == nil {
		t.Fatal("obsolete preview accepted")
	}
	if _, err := controller.ConfirmScanRemoval(b.Token, save); err != nil {
		t.Fatal(err)
	}
	state := controller.Snapshot()
	if !slices.Equal(state.ExcludedProjects, []string{beta}) || len(state.Skills) != 1 || state.Skills[0].ID != "a" {
		t.Fatalf("excluding one project affected another project: %+v", state)
	}
	p, err = controller.PreviewScanRemoval("remove-root", workspace)
	if err != nil || p.Records != 0 || p.Exclusions != 1 {
		t.Fatal(p, err)
	}
	undo, err := controller.ConfirmScanRemoval(p.Token, save)
	if err != nil {
		t.Fatal(err)
	}
	state = controller.Snapshot()
	if !slices.Equal(state.Roots, []string{shared}) || len(state.ExcludedProjects) != 0 || len(state.Skills) != 1 {
		t.Fatalf("a separately registered project must remain after removing its parent: %+v", state)
	}
	if _, err = controller.ConfirmScanRemoval(p.Token, save); err == nil {
		t.Fatal("replayed confirmation")
	}
	if err = controller.UndoScanRemoval(undo, save); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(controller.Snapshot().Roots, []string{workspace, shared}) || !slices.Equal(controller.Snapshot().ExcludedProjects, []string{beta}) {
		t.Fatal("undo did not restore exclusions")
	}
	if controller.UndoScanRemoval(undo, save) == nil {
		t.Fatal("replayed undo")
	}
}

func TestRootCheckScopeAndCompletion(t *testing.T) {
	dir := t.TempDir()
	c := New(t.TempDir(), ScanSettings{})
	c.state.Running = "check"
	save := func(ScanSettings) error { return nil }
	if err := c.ChangeScan("add-root", dir, save); err != nil {
		t.Fatal(err)
	}
	p := c.Snapshot().RootCheck
	if p == nil || p.Done {
		t.Fatal("missing pending directory check")
	}
	dir = p.Path // Windows can expand the short name of the temp directory.
	if err := c.ChangeScan("add-root", dir, save); err == nil {
		t.Fatal("silent duplicate")
	}
	done := p.finish([]Skill{{Kind: "project", Root: dir, Status: "error"}, {Kind: "project", Root: filepath.Join(dir, "inner")}, {Kind: "user", Root: dir}, {Kind: "project", Root: dir + "-other"}}, []string{"无法扫描 " + dir})
	if p.Done || !done.Done || done.ID != p.ID || done.Records != 2 || done.Unverified != 1 || !done.Warning {
		t.Fatal(p, done)
	}
	if done.finish(nil, nil) != done {
		t.Fatal("a later check must not republish an old tip")
	}
	if p.finish(nil, []string{"无法读取 " + dir + "-other · test"}).Warning {
		t.Fatal("sibling directory warning leaked into result")
	}
}
