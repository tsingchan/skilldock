package watch

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupRestoresRawBytesAndProtectsConcurrentEdits(t *testing.T) {
	cache, installed := t.TempDir(), t.TempDir()
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", cache)
	skill := Skill{LocalPath: installed, ProtectedFiles: []string{"config.yaml", "auth/credentials.json"}}
	content := []byte("\xef\xbb\xbf# private\r\nvalue: demo\r\n")
	for _, name := range skill.ProtectedFiles {
		file := filepath.Join(installed, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	backup, err := backupPersonalFiles(skill)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(installed, "auth", "credentials.json")); err != nil {
		t.Fatal(err)
	}
	if err := backup.verifyOrRestore(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(installed, "auth", "credentials.json"))
	if err != nil || !bytes.Equal(content, got) {
		t.Fatal("did not restore raw bytes including BOM and CRLF")
	}
	newContent := []byte("new user edit\n")
	file := filepath.Join(installed, "config.yaml")
	if err := os.WriteFile(file, newContent, 0600); err != nil {
		t.Fatal(err)
	}
	if err := backup.verifyOrRestore(); err == nil {
		t.Fatal("editing during an update must prevent committing")
	}
	got, err = os.ReadFile(file)
	if err != nil || !bytes.Equal(got, newContent) {
		t.Fatal("a concurrent edit was overwritten")
	}
	got, err = os.ReadFile(filepath.Join(backup.directory, "config.yaml"))
	if err != nil || !bytes.Equal(got, content) {
		t.Fatal("previous configuration was not recoverable")
	}
}

func TestBackupRejectsDamagedRecoveryCopy(t *testing.T) {
	cache, dir := t.TempDir(), t.TempDir()
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", cache)
	file := filepath.Join(dir, ".env")
	if err := os.WriteFile(file, []byte("TEST=original"), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := backupPersonalFiles(Skill{LocalPath: dir, ProtectedFiles: []string{".env"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.directory, ".env"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := b.verifyOrRestore(); err == nil {
		t.Fatal("corrupt backup accepted")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("corrupt data was restored")
	}
}
