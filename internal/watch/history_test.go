package watch

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func journalForTest(t *testing.T, file string) *Controller {
	t.Helper()
	c := New(t.TempDir(), ScanSettings{})
	c.history = &activityLog{file: file}
	return c
}

func TestHistoryFindingsSurviveRestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "events.jsonl")
	c := journalForTest(t, file)
	secret := "glpat-secret987654"
	when := time.Now()
	project := Skill{ID: "p", Name: "demo", Root: filepath.Join(t.TempDir(), "private-parent", "docs"), Kind: "project",
		Commit: strings.Repeat("a", 40), Status: "update", UpdateKey: "v1", Source: "https://user:" + secret + "@example.invalid/owner/test", Description: secret, Message: secret,
		ProtectedFiles: []string{"local/secret.yaml"}}
	global := Skill{ID: "g", Name: "demo", Kind: "user", Status: "local"}
	state := Dashboard{Checked: when, Skills: []Skill{global, project}, Warnings: []string{"无法读取 " + filepath.Join(project.Root, "skills-lock.json") + " · " + secret}}
	c.logCheck(launchCheck, when.Add(-time.Second), state, map[string]Difference{"p": {To: strings.Repeat("b", 40), Patch: secret, Files: []FileChange{{Path: secret}}}})
	first := c.History().Entries[0]
	if first.Title != "启动检查" || !first.First || first.Result != "attention" || len(first.Items) != 2 || first.Items[0].Files != 1 || first.Items[0].State != "有更新" || first.Items[0].From != "aaaaaaaaaa" || first.Items[0].Scope != "项目级 · docs" {
		t.Fatal(first)
	}
	c.logInstall("更新 Skill", project, when, UpdateResult{Error: "操作错误 " + secret, Log: secret})
	c = journalForTest(t, file)
	project.Status = "current"
	project.UpdateKey = ""
	c.logCheck(scheduledCheck, when, Dashboard{Checked: when.Add(time.Second), Skills: []Skill{project, {Name: "fresh", ID: "fresh", Status: "local"}}}, nil)
	events := c.History().Entries
	if len(events) != 3 || events[0].Title != "定时检查" || events[1].Result != "failed" || events[1].Target != "demo" || events[0].First {
		t.Fatal(events)
	}
	changes := map[string]string{}
	for _, i := range events[0].Items {
		changes[i.ID] = i.Change
	}
	if changes["p"] != "此前有更新" || changes["g"] != "此前仅本地" || changes["fresh"] != "新发现" {
		t.Fatal(changes)
	}
	c.logCheck(manualCheck, when, Dashboard{Checked: when, Skills: []Skill{project}}, nil)
	for _, item := range c.History().Entries[0].Items {
		if item.ID == "g" {
			t.Fatal("absence repeated")
		}
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{secret, "example.invalid", "private-parent", "secret.yaml", "https://"} {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Fatal("private data persisted", forbidden)
		}
	}
}

func TestJournalRotationInterruptedWriteAndFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "events.jsonl")
	c := journalForTest(t, file)
	c.record(Activity{Title: "old", Summary: strings.Repeat("a", historySegmentSize-512)})
	c.record(Activity{Title: "next", Summary: strings.Repeat("b", 1024)})
	if _, err := os.Stat(file + ".previous"); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("{incomplete")
	f.Close()
	c.record(Activity{Title: "latest"})
	h := c.History()
	if len(h.Entries) != 3 || h.Warning == "" || h.Entries[0].Title != "latest" || h.Entries[2].Title != "old" {
		t.Fatal("lost an intact event")
	}
	broken := journalForTest(t, t.TempDir())
	broken.record(Activity{Title: "test"})
	if broken.History().Warning == "" {
		t.Fatal("write failure hidden")
	}
}

func TestActivityRecordsConfirmedOperations(t *testing.T) {
	c, s, dir, _ := removalFixture(t, true)
	c.history = &activityLog{file: filepath.Join(t.TempDir(), "events.jsonl")}
	p, err := c.PreviewRemoval(s.ID)
	if err != nil || len(c.History().Entries) > 0 {
		t.Fatal("preview should not count as a removal", err)
	}
	if err = c.ConfirmRemoval(s.ID, p.Token, "keep"); err != nil {
		t.Fatal(err)
	}
	c.checks.Wait()
	list, _ := c.RemovedSkills()
	if len(list) != 1 {
		t.Fatal(list)
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if c.RestoreRemoved(list[0].ID) == nil {
		t.Fatal("restore should have been rejected")
	}
	c.checks.Wait()
	if err = os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err = c.RestoreRemoved(list[0].ID); err != nil {
		t.Fatal(err)
	}
	c.checks.Wait()
	h := c.History()
	if len(h.Entries) != 6 || h.Entries[1].Title != "恢复 Skill" || h.Entries[3].Result != "failed" || h.Entries[5].Title != "移除 Skill" ||
		h.Entries[5].Target != s.Name || h.Entries[4].Title != "移除后复查" || h.Entries[0].Title != "恢复后复查" {
		t.Fatal(h)
	}
}

func TestActivityConcurrentReaders(t *testing.T) {
	c := journalForTest(t, filepath.Join(t.TempDir(), "events.jsonl"))
	var group sync.WaitGroup
	for range 4 {
		group.Add(1)
		go func() {
			defer group.Done()
			for range 10 {
				c.record(Activity{Title: "one"})
				_ = c.History()
			}
		}()
	}
	group.Wait()
	if got := len(c.History().Entries); got != 40 {
		t.Fatal(got)
	}
}

func TestLocalDirectoryFromKnownSkillOnly(t *testing.T) {
	c, s, dir, _ := removalFixture(t, true)
	if _, err := c.LocalDirectory(dir); err == nil {
		t.Fatal("accepted a path instead of an ID")
	}
	if got, err := c.LocalDirectory(s.ID); err != nil || got != dir {
		t.Fatal(got, err)
	}
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.LocalDirectory(s.ID); err == nil {
		t.Fatal("accepted missing directory")
	}
	if err := os.WriteFile(dir, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.LocalDirectory(s.ID); err == nil {
		t.Fatal("accepted file")
	}
	if !strings.Contains(failureSummary(errors.New("原位置已被占用")), "未覆盖") {
		t.Fatal("unexpected summary")
	}
}
