package watch

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func physicalPath(path string) (string, error) {
	// EvalSymlinks can leave directory junctions unresolved on Windows.
	// Ask the open handle for the actual destination so previews and labels
	// group aliases to the same installed directory.
	directory, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer directory.Close()
	buffer := make([]uint16, 512)
	for {
		size, err := windows.GetFinalPathNameByHandle(windows.Handle(directory.Fd()), &buffer[0], uint32(len(buffer)), 0)
		if err != nil {
			return filepath.EvalSymlinks(path)
		}
		if size < uint32(len(buffer)) {
			return windows.UTF16ToString(buffer[:size]), nil
		}
		buffer = make([]uint16, size+1)
	}
}
