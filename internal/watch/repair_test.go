package watch

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func repairFixture(t *testing.T) (Skill, []byte, []byte, string) {
	t.Helper()
	root, stage, config := t.TempDir(), t.TempDir(), t.TempDir()
	for _, name := range []string{"APPDATA", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(name, config)
	}
	lock := []byte("\xef\xbb\xbf" + `{"version":1, "skills":{ "other":{"source":"unrelated"}, "demo": { "source": "old" } }}` + "\r\n")
	next, err := replaceEntry(lock, "demo", []byte(`{"source":"new"}`))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"SKILL.md": []byte("demo\n"), "docs/help.md": []byte("help\n")}
	s := Skill{Name: "demo", Root: root, ID: "abc", Kind: "project", Status: "repair", Managed: true, Missing: true, LockPath: filepath.Join(root, "skills-lock.json"),
		entry: lockEntry{Source: "old"}, plan: &updatePlan{commit: strings.Repeat("a", 40), after: fingerprints(files)}}
	if err = os.WriteFile(s.LockPath, lock, 0600); err != nil {
		t.Fatal(err)
	}
	for k, v := range files {
		target := filepath.Join(stage, k)
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(target, v, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return s, lock, next, stage
}

func TestRepairPreviewRequiredAndBoundToCheck(t *testing.T) {
	s, _, _, _ := repairFixture(t)
	c := New(t.TempDir(), ScanSettings{})
	c.state.Skills = []Skill{s}
	if c.UpdateConfirmed(s.ID, nil, "not-a-repair-ticket").Error == "" {
		t.Fatal("update bypassed confirmation")
	}
	p, err := c.PreviewRepair(s.ID, false)
	if err != nil || len(p.Files) != 2 || p.Token == "" {
		t.Fatal(p, err)
	}
	if c.ConfirmRepair(s.ID, p.Token, true).Error == "" || c.ConfirmRepair("other", p.Token, false).Error == "" {
		t.Fatal("wrong target or action accepted")
	}
	c.state.Checked = time.Now()
	if c.ConfirmRepair(s.ID, p.Token, false).Error == "" {
		t.Fatal("old confirmation accepted")
	}
	if _, err = os.Stat(s.installedDir()); !os.IsNotExist(err) {
		t.Fatal("preview wrote files")
	}
}

func TestRepairUndoExactBytesAndChanges(t *testing.T) {
	s, old, next, stage := repairFixture(t)
	if err := publishPackage(s, stage, old, next, nil); err != nil {
		t.Fatal(err)
	}
	receipt, err := repairFile(s)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(receipt)
	if err != nil || bytes.Contains(raw, []byte("unrelated")) {
		t.Fatal("unexpected repair record", err)
	}
	s.Missing = false
	s.entry.Source = "new"
	newFile := filepath.Join(s.installedDir(), "metadata.json")
	if err := os.WriteFile(newFile, []byte("personal"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := checkedRepair(s, next); err == nil {
		t.Fatal("extra file ignored")
	}
	if err := os.Remove(newFile); err != nil {
		t.Fatal(err)
	}
	record, _, err := checkedRepair(s, next)
	if err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(s.installedDir(), "SKILL.md")
	if err = os.WriteFile(entry, []byte("demo\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if result := undoRepair(s, next, record); result.Error == "" {
		t.Fatal("raw byte edit ignored")
	}
	if data, _ := os.ReadFile(entry); string(data) != "demo\r\n" {
		t.Fatal("user file changed")
	}
	if err = os.WriteFile(entry, []byte("demo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := checkedRepair(s, old); err == nil {
		t.Fatal("different lock accepted")
	}
	// A change to an unrelated entry must survive a later undo.
	changed := bytes.Replace(next, []byte("unrelated"), []byte("another"), 1)
	if err = os.WriteFile(s.LockPath, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := checkedRepair(s, changed); err != nil {
		t.Fatal(err)
	}
	if result := undoRepair(s, changed, record); result.Error != "" {
		t.Fatal(result.Error)
	}
	want := bytes.Replace(old, []byte("unrelated"), []byte("another"), 1)
	if data, _ := os.ReadFile(s.LockPath); !bytes.Equal(data, want) {
		t.Fatalf("bad restore %q", data)
	}
	for _, path := range []string{receipt, filepath.Join(s.Root, ".agents")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("residual path", path)
		}
	}
}

func TestRepairRejectsPartialInstallAndRollsBackOnReceiptFailure(t *testing.T) {
	s, old, next, stage := repairFixture(t)
	file, err := repairFile(s)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(file, 0700); err != nil {
		t.Fatal(err)
	}
	if err = publishPackage(s, stage, old, next, nil); err == nil {
		t.Fatal("repair without undo record")
	}
	if _, err = os.Stat(s.installedDir()); !os.IsNotExist(err) {
		t.Fatal("rollback left install")
	}
	if got, _ := os.ReadFile(s.LockPath); !bytes.Equal(got, old) {
		t.Fatal("lock changed")
	}
	if err = os.MkdirAll(filepath.Join(s.installedDir(), "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = publishPackage(s, stage, old, next, nil); err == nil {
		t.Fatal("non-empty target accepted")
	}
}
