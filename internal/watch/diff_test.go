package watch

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLatestCommitIgnoresNewerUnrelatedChanges(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	source := t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := runGit(t.Context(), dir, 8192, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	t.Setenv("GIT_AUTHOR_NAME", "Skill Author")
	t.Setenv("GIT_AUTHOR_EMAIL", "author@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Skill Committer")
	t.Setenv("GIT_COMMITTER_EMAIL", "committer@example.invalid")
	git(source, "init", "--quiet")
	dir := filepath.Join(source, "skills", "demo")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# Skill"), 0600); err != nil {
		t.Fatal(err)
	}
	git(source, "add", ".")
	git(source, "-c", "commit.gpgSign=false", "commit", "-qm", "Add demo skill")
	skillCommit := git(source, "rev-parse", "HEAD")
	t.Setenv("GIT_COMMITTER_NAME", "Other Committer")
	for _, file := range []string{"readme.md", "notes.md"} {
		if err := os.WriteFile(filepath.Join(source, file), []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
		git(source, "add", file)
		git(source, "-c", "commit.gpgSign=false", "commit", "-qm", "Unrelated update")
	}
	repo := t.TempDir()
	git(repo, "init", "--quiet", "--bare")
	path := filepath.ToSlash(source)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	remote := (&url.URL{Scheme: "file", Path: path}).String()
	git(repo, "fetch", "--depth=2", "--quiet", "--", remote, "HEAD")
	head := git(repo, "rev-parse", "FETCH_HEAD")
	got := latestCommit(t.Context(), repo, remote, "HEAD", head, "skills/demo")
	if got == nil || !got.Precise || got.Hash != skillCommit || got.Author != "Skill Author" ||
		got.Committer != "Skill Committer" || got.Subject != "Add demo skill" {
		t.Fatalf("wrong attribution: %+v", got)
	}
}
