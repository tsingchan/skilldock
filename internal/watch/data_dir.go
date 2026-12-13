package watch

import (
	"os"
	"path/filepath"
)

// Reuse pre-rename data in place. Never copy or delete private archives as
// a side effect of installing a new build. Config and cache bases can differ.
func AppDataDir(base string) string {
	current := filepath.Join(base, "SkillDock")
	if _, err := os.Lstat(current); !os.IsNotExist(err) {
		return current
	}
	previous := filepath.Join(base, "Skill Watch")
	if info, err := os.Lstat(previous); err == nil && info.IsDir() && info.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 {
		return previous
	}
	return current
}
