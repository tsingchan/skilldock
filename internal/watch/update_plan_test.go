package watch

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPlanPreservesConfigOverridesAndBlocksOverlappingCodeChanges(t *testing.T) {
	original := map[string][]byte{"SKILL.md": []byte("old"), "config.example.yaml": []byte("old template")}
	upstream := map[string][]byte{"SKILL.md": []byte("new"), "config.example.yaml": []byte("new template")}
	installed := maps.Clone(original)
	installed["config.yaml"] = []byte("user value")
	installed["settings/extra.json"] = []byte("nested value")
	for _, global := range []bool{false, true} {
		s := Skill{Global: global, Modified: !global, Name: "demo", Status: "update"}
		d := Difference{To: "new revision"}
		base := d.planChanges(s, installed, original, upstream)
		if d.plan == nil || d.blocked != "" || !maps.EqualFunc(base, original, bytes.Equal) ||
			!slices.Equal(d.protected, []string{"config.yaml", "settings/extra.json"}) {
			t.Fatalf("unexpected protection plan: %+v", d)
		}
		conflict := maps.Clone(upstream)
		conflict["config.yaml"] = []byte("new default")
		d = Difference{}
		d.planChanges(s, installed, original, conflict)
		if d.plan == nil || d.blocked != "" || !slices.Contains(d.protected, "config.yaml") {
			t.Fatal("a same-name default should be masked by the local configuration")
		}
		colliding := maps.Clone(upstream)
		colliding["local.py"] = []byte("upstream")
		working := maps.Clone(installed)
		working["local.py"] = []byte("local")
		d = Difference{}
		d.planChanges(s, working, original, colliding)
		if d.plan != nil || d.blocked == "" {
			t.Fatal("a colliding script should still block an update")
		}
		edited := maps.Clone(installed)
		edited["SKILL.md"] = []byte("local edits")
		d = Difference{}
		d.planChanges(s, edited, original, upstream)
		if d.plan != nil || d.blocked == "" {
			t.Fatal("would overwrite a locally edited package file")
		}
	}
}

func TestLegacyConfigComparison(t *testing.T) {
	upstream := map[string][]byte{"SKILL.md": []byte("v1"), "config.example.yaml": []byte("template")}
	local := maps.Clone(upstream)
	local["config.yaml"] = []byte("secret")
	d := Difference{}
	base := d.planChanges(Skill{Modified: true}, local, nil, upstream)
	if _, found := base["config.yaml"]; found || d.blocked != "" || !slices.Equal(d.protected, []string{"config.yaml"}) {
		t.Fatalf("a legacy template copy was treated as an upstream deletion: %+v", d)
	}
	changed := maps.Clone(upstream)
	changed["SKILL.md"] = []byte("v2")
	d = Difference{}
	d.planChanges(Skill{Modified: true}, local, nil, changed)
	if d.plan != nil || d.blocked == "" {
		t.Fatal("an ambiguous revision could overwrite local content")
	}
	d = Difference{}
	d.planChanges(Skill{Modified: true, entry: lockEntry{ComputedHash: folderDigest(upstream)}}, local, nil, changed)
	if d.plan == nil || d.blocked != "" {
		t.Fatal("a verified hash should allow the upgrade")
	}
}

func TestPublishRollsBackOnWriteFailureAndProtectsLateConfig(t *testing.T) {
	dir, stage := t.TempDir(), t.TempDir()
	lockPath := filepath.Join(t.TempDir(), "skills-lock.json")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(path, text string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || string(data) != text {
			t.Fatalf("unexpected contents of %s: %v", path, err)
		}
	}
	const personal = "my config\r\n"
	write(lockPath, "lock-v1")
	write(filepath.Join(dir, "SKILL.md"), "original")
	write(filepath.Join(dir, "config.yaml"), personal)
	write(filepath.Join(stage, "SKILL.md"), "upgrade")
	write(filepath.Join(stage, "other.txt"), "invalid download")
	s := Skill{LocalPath: dir, LockPath: lockPath, plan: &updatePlan{
		before: fingerprints(map[string][]byte{"SKILL.md": []byte("original")}),
		after:  fingerprints(map[string][]byte{"SKILL.md": []byte("upgrade"), "other.txt": []byte("expected")}),
	}}
	if err := publishPackage(s, stage, []byte("lock-v1"), []byte("lock-v2"), nil); err == nil {
		t.Fatal("a damaged staged file should abort publishing")
	}
	expect(filepath.Join(dir, "SKILL.md"), "original")
	expect(filepath.Join(dir, "config.yaml"), personal)
	expect(lockPath, "lock-v1")
	write(filepath.Join(dir, "other.txt"), "created after check")
	if err := validateLocalPackage(s); err == nil {
		t.Fatal("missed late path collision")
	}
	expect(filepath.Join(dir, "other.txt"), "created after check")
}

func TestShutdownRejectsNewWorkAndWaitsForUpdates(t *testing.T) {
	controller := New(t.TempDir(), ScanSettings{})
	controller.state.Running = "update"
	if controller.BeginShutdown() {
		t.Fatal("cannot exit during a write")
	}
	controller.state.Running = "check"
	if !controller.BeginShutdown() || controller.ctx.Err() == nil {
		t.Fatal("check not cancelled")
	}
	controller.state.Running = ""
	if controller.StartCheck() {
		t.Fatal("started a check after shutdown")
	}
}
