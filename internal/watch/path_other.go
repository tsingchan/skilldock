//go:build !windows

package watch

import "path/filepath"

func physicalPath(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}
