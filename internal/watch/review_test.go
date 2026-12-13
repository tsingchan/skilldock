package watch

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArchivedExpiryAndLegacyCompatibility(t *testing.T) {
	c, s, _, _ := removalFixture(t, true)
	p, err := c.PreviewRemoval(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	end, err := time.Parse(time.RFC3339, p.ExpiresAt)
	if err != nil || time.Until(end) < 29*24*time.Hour || time.Until(end) > 31*24*time.Hour {
		t.Fatal("incorrect deadline", end, err)
	}
	if err = c.ConfirmRemoval(s.ID, p.Token, "30d"); err != nil {
		t.Fatal(err)
	}
	c.checks.Wait()
	dir, _ := removalDir()
	entries, err := c.RemovedSkills()
	if err != nil || len(entries) != 1 || entries[0].ExpiresAt != p.ExpiresAt || entries[0].SizeBytes == 0 {
		t.Fatal("preview and actual expiry differ", entries, err)
	}
	file := filepath.Join(dir, entries[0].ID+".json")
	data, err := os.ReadFile(file)
	if err != nil || protectedArchives && (bytes.Contains(data, []byte("config.yaml")) || bytes.Contains(data, []byte("c2VjcmV0"))) {
		t.Fatal("unexpected unprotected backup", err)
	}
	rec, err := loadRemoval(file)
	if err != nil || string(rec.Files["config.yaml"].Data) != "secret\r\n" {
		t.Fatal("backup failed to roundtrip", err)
	}
	// A legacy v0.8.2 archive uses an unencrypted body without an expiry.
	rec.ID, rec.Protected, rec.ExpiresAt, rec.RemovedAt = rand.Text(), false, "", time.Now().AddDate(-1, 0, 0)
	header, _ := json.Marshal(rec.RemovedSkill)
	body, _ := json.Marshal(rec)
	plain := append(append(header, '\n'), body...)
	legacy := filepath.Join(dir, rec.ID+".json")
	if err = os.WriteFile(legacy, fmt.Appendf(plain, "\n%x", sha256.Sum256(plain)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = loadRemoval(legacy); err != nil {
		t.Fatal(err)
	}
	c.expireRemoved(end.Add(-time.Second))
	if items, _ := c.RemovedSkills(); len(items) != 2 {
		t.Fatal("early deletion")
	}
	c.expireRemoved(end)
	if items, _ := c.RemovedSkills(); len(items) != 1 || items[0].ID != rec.ID {
		t.Fatal("wrong expired set", items)
	}
}

func TestKeepArchiveAndPurgeConfirmation(t *testing.T) {
	c, s, _, _ := removalFixture(t, true)
	plan, _ := c.PreviewRemoval(s.ID)
	if err := c.ConfirmRemoval(s.ID, plan.Token, "30d"); err != nil {
		t.Fatal(err)
	}
	c.checks.Wait()
	items, _ := c.RemovedSkills()
	id := items[0].ID
	if _, err := c.PreviewPurge([]string{id, "../other"}); err == nil {
		t.Fatal("unknown backup accepted")
	}
	old, err := c.PreviewPurge([]string{id})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.KeepRemoved(id); err != nil {
		t.Fatal(err)
	}
	c.expireRemoved(time.Now().AddDate(1, 0, 0))
	if err = c.ConfirmPurge(old.Token); err == nil {
		t.Fatal("changed backup deleted")
	}
	if items, _ = c.RemovedSkills(); len(items) != 1 || items[0].ExpiresAt != "" {
		t.Fatal("keep did not persist")
	}
	p, err := c.PreviewPurge([]string{id})
	if err != nil || p.Count != 1 || p.SizeBytes != items[0].SizeBytes {
		t.Fatal(p, err)
	}
	if err = c.ConfirmPurge(p.Token); err != nil {
		t.Fatal(err)
	}
	if c.ConfirmPurge(p.Token) == nil {
		t.Fatal("reused purge confirmation")
	}
	if items, _ = c.RemovedSkills(); len(items) != 0 {
		t.Fatal("backup not removed")
	}
}

func TestPermanentRemovalNeedsSeparateConfirmation(t *testing.T) {
	c, s, dir, old := removalFixture(t, true)
	p, _ := c.PreviewRemoval(s.ID)
	if c.ConfirmRemoval(s.ID, p.Token, "none") == nil || c.ConfirmRemoval(s.ID, p.Token, "typo") == nil {
		t.Fatal("missing permanent confirmation")
	}
	token, err := c.PreparePermanentRemoval(s.ID, p.Token)
	if err != nil || token == p.Token {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(s.LockPath); !bytes.Equal(got, old) {
		t.Fatal("modified before confirmation")
	}
	if err = c.ConfirmRemoval(s.ID, token, "none"); err != nil {
		t.Fatal(err)
	}
	c.checks.Wait()
	if _, err = os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("files not removed")
	}
	if archives, _ := c.RemovedSkills(); len(archives) != 0 {
		t.Fatal("unexpected backup")
	}
}

func TestOnlyReviewedUnblockedUpdatesCanRun(t *testing.T) {
	c := New(t.TempDir(), ScanSettings{})
	review := func(rev, block string) Skill {
		rows := []Skill{{ID: "1", Name: "test", Status: "update"}}
		verifyUpdates(rows, func(context.Context, Skill) (Difference, error) {
			return Difference{To: rev, Files: []FileChange{{"README.md", "changed"}}, blocked: block, plan: &updatePlan{commit: rev}}, nil
		}, t.Context())
		return rows[0]
	}
	a, b := review("old", ""), review("new", "")
	c.state.Skills = []Skill{b}
	if _, ok := c.beginUpdate("1", nil, a.UpdateKey); ok {
		t.Fatal("accepted superseded diff")
	}
	if _, ok := c.beginUpdate("1", nil, b.UpdateKey); !ok {
		t.Fatal("rejected current diff")
	}
	blocked := review("new", "local edit")
	if blocked.Status == "update" || blocked.UpdateKey != "" {
		t.Fatal("blocked update counted")
	}
	if configOverride(".env.js", nil, nil) || !configOverride(".env.local", nil, nil) {
		t.Fatal("configuration suffix handling")
	}
}

func TestUpdatePreservesOtherLockBytes(t *testing.T) {
	stage := filepath.Join(t.TempDir(), "lock.json")
	if err := os.WriteFile(stage, []byte(`{"version":2,"skills":{"demo":{"source":"changed"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	old := "\xef\xbb\xbf{\r\n" + `  "version":2, "extra": "ok", "skills":{ "demo":{"source":"old"}, "other": { "order": 1, "custom": true } }}` + "\r\n"
	got, err := mergeUpdatedEntry(Skill{Name: "demo"}, []byte(old), stage, 2, "")
	if err != nil || string(got) != strings.Replace(old, "old", "changed", 1) {
		t.Fatalf("other lock bytes changed: %s %v", got, err)
	}
}
