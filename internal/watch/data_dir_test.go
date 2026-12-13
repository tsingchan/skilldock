package watch

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDataDirSelection(t *testing.T) {
	base := t.TempDir()
	previous, current := filepath.Join(base, "Skill Watch"), filepath.Join(base, "SkillDock")
	if AppDataDir(base) != current {
		t.Fatal("unexpected location for new installation")
	}
	if err := os.Mkdir(previous, 0700); err != nil {
		t.Fatal(err)
	}
	if AppDataDir(base) != previous {
		t.Fatal("existing private data lost")
	}
	if err := os.Mkdir(current, 0700); err != nil {
		t.Fatal(err)
	}
	if AppDataDir(base) != current {
		t.Fatal("new location must take precedence")
	}
}
