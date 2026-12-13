package watch

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowsRunsOfficialCLIEntryDirectly(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("PATH", cache)
	node := filepath.Join(cache, "node.exe")
	script := filepath.Join(cache, "SkillDock", "cli", cliVersion, "node_modules", "skills", "bin", "cli.mjs")
	if err := os.MkdirAll(filepath.Dir(script), 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{node, script} {
		if err := os.WriteFile(file, []byte("test fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	command, err := cliCommand(t.Context(), "check", "--global")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(command.Args, []string{node, script, "check", "--global"}) {
		t.Fatalf("command did not use the cached CLI entry directly: %v", command.Args)
	}
}

func TestHiddenConsoleIsInherited(t *testing.T) {
	const helperEnv = "SKILLDOCK_TEST_HIDDEN_CONSOLE"
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	child := exec.Command(exe, "-test.run=^TestHiddenConsoleIsInherited$")
	switch os.Getenv(helperEnv) {
	case "child":
		// Model a launcher such as npm starting CMD with default Windows flags.
		child.Env = append(os.Environ(), helperEnv+"=grandchild")
	case "grandchild":
		kernel := windows.NewLazySystemDLL("kernel32.dll")
		var processes [8]uint32
		count, _, err := kernel.NewProc("GetConsoleProcessList").Call(
			uintptr(unsafe.Pointer(&processes[0])), uintptr(len(processes)),
		)
		if count == 0 || count > uintptr(len(processes)) {
			t.Fatalf("cannot inspect the private console (count %d): %v", count, err)
		}
		if !slices.Contains(processes[:count], uint32(os.Getppid())) {
			t.Fatalf("grandchild created a separate console: console members %v, parent %d", processes[:count], os.Getppid())
		}
		console, _, _ := kernel.NewProc("GetConsoleWindow").Call()
		if console != 0 {
			visible, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("IsWindowVisible").Call(console)
			if visible != 0 {
				t.Fatal("inherited console has a visible window")
			}
		}
		return
	default:
		child.Env = append(os.Environ(), helperEnv+"=child")
		hideCommandWindow(child)
	}

	if output, err := child.CombinedOutput(); err != nil {
		t.Fatalf("helper failed: %v\n%s", err, output)
	}
}
