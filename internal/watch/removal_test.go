package watch

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func removalFixture(t *testing.T, installed bool) (*Controller, Skill, string, []byte) {
	t.Helper()
	home, root, settings := t.TempDir(), t.TempDir(), t.TempDir()
	for _, k := range []string{"APPDATA", "HOME", "XDG_CONFIG_HOME", "LOCALAPPDATA", "XDG_STATE_HOME", "CODEX_HOME", "CLAUDE_CONFIG_DIR"} {
		t.Setenv(k, settings)
	}
	dir := filepath.Join(root, ".agents", "skills", "demo")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if installed {
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("secret\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	original := []byte("\xef\xbb\xbf" + `{"version":1, "skills":{ "unrelated":{"sourceType":"local","source":"other"}, "demo": { "sourceType":"local" } }}` + "\r\n")
	lock := filepath.Join(root, "skills-lock.json")
	if err := os.WriteFile(lock, original, 0600); err != nil {
		t.Fatal(err)
	}
	controller := New(home, ScanSettings{Roots: []string{root}})
	controller.state.Skills, _ = controller.inventory(controller.scan)
	for _, s := range controller.state.Skills {
		if s.Name == "demo" {
			return controller, s, dir, original
		}
	}
	t.Fatal("missing fixture")
	panic("unreachable")
}

func TestRemovalRequiresFreshPreview(t *testing.T) {
	c, s, dir, original := removalFixture(t, true)
	p, err := c.PreviewRemoval(s.ID)
	if err != nil || len(p.Files) != 2 {
		t.Fatal(p, err)
	}
	if c.ConfirmRemoval(s.ID, "", "30d") == nil || c.ConfirmRemoval("other", p.Token, "30d") == nil {
		t.Fatal("wrong ticket accepted")
	}
	if err = os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("new edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if c.ConfirmRemoval(s.ID, p.Token, "30d") == nil {
		t.Fatal("removed newer data")
	}
	c.checks.Wait()
	if c.ConfirmRemoval(s.ID, p.Token, "30d") == nil {
		t.Fatal("reused ticket")
	}
	if b, _ := os.ReadFile(s.LockPath); !bytes.Equal(b, original) {
		t.Fatal("lock edited")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "config.yaml")); string(b) != "new edit" {
		t.Fatal("config changed")
	}
}

func TestRemovalAndRestoreOneInstallation(t *testing.T) {
	for _, installed := range []bool{false, true} {
		c, s, dir, original := removalFixture(t, installed)
		p, err := c.PreviewRemoval(s.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err = c.ConfirmRemoval(s.ID, p.Token, "30d"); err != nil {
			t.Fatal(err)
		}
		c.checks.Wait()
		if _, err = os.Stat(dir); os.IsNotExist(err) != installed {
			t.Fatal("incorrect local removal")
		}
		lock, err := readLock(s.LockPath)
		if err != nil || len(lock.Skills) != 1 || lock.Skills["unrelated"].Source != "other" {
			t.Fatal("changed another lock entry", err)
		}
		c = New(c.home, c.scan)
		removed, err := c.RemovedSkills()
		if err != nil || len(removed) != 1 || removed[0].RecordOnly == installed {
			t.Fatal("missing archive", err)
		}
		if installed {
			if err = os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if c.RestoreRemoved(removed[0].ID) == nil {
				t.Fatal("overwrote existing directory")
			}
			c.checks.Wait()
			if err = os.Remove(dir); err != nil {
				t.Fatal(err)
			}
		}
		if err = c.RestoreRemoved(removed[0].ID); err != nil {
			t.Fatal(err)
		}
		c.checks.Wait()
		if b, _ := os.ReadFile(s.LockPath); !bytes.Equal(b, original) {
			t.Fatal("lock not restored exactly")
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "config.yaml")); string(b) != "secret\r\n" {
			t.Fatal("config missing")
		}
		if items, _ := c.RemovedSkills(); len(items) != 0 {
			t.Fatal("receipt not consumed")
		}
	}
}

func TestLockRemovalPositionsAndMerge(t *testing.T) {
	for _, name := range []string{"first", "middle", "last"} {
		r := removalArchive{RemovedSkill: RemovedSkill{Name: name}}
		old := []byte(`{"version":2,"skills":{"first":{}, "middle":{"extra":1}, "last":{"nested":{"value":"x"}}}}`)
		after, err := r.removeEntry(old)
		if err != nil {
			t.Fatal(err)
		}
		restored, err := r.restoreEntry(after)
		if err != nil || !bytes.Equal(restored, old) {
			t.Fatal("not exact", name, err)
		}
		newLock := []byte(`{"version":2,"skills":{"new":{"other":true}}}`)
		merged, err := r.restoreEntry(newLock)
		if err != nil || !strings.Contains(string(merged), `"new"`) {
			t.Fatal("overwrote unrelated entry", err)
		}
		if _, err = r.restoreEntry(old); err == nil {
			t.Fatal("duplicate accepted")
		}
	}
}

func TestPrivateFileUpdateRequiresConfirmation(t *testing.T) {
	c := New(t.TempDir(), ScanSettings{})
	c.state.Skills = []Skill{{ID: "a", Name: "demo", Status: "update", UpdateKey: "key", ProtectedFiles: []string{"config.yaml"}}}
	if c.UpdateConfirmed("a", nil, "key").Error == "" || c.UpdateConfirmed("a", []string{"other"}, "key").Error == "" {
		t.Fatal("private files not confirmed")
	}
	if _, ok := c.beginUpdate("a", []string{"config.yaml"}, "key"); !ok {
		t.Fatal("rejected correct confirmation")
	}
}
