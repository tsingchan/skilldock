package watch

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Finder doesn't normally load the user's shell profile. Search standard
// locations without executing a login shell or any project startup scripts.
func init() {
	paths := []string{}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".volta", "bin"), filepath.Join(home, ".local", "bin"))
		nvm := filepath.Join(home, ".nvm")
		if alias, err := os.ReadFile(filepath.Join(nvm, "alias", "default")); err == nil {
			version := strings.TrimPrefix(strings.TrimSpace(string(alias)), "v")
			if version != "" && strings.Trim(version, "0123456789.") == "" {
				paths = append(paths, filepath.Join(nvm, "versions", "node", "v"+version, "bin"))
			}
		}
	}
	paths = append(paths, "/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin")
	// Preserve explicitly configured tool locations ahead of system defaults.
	var preferred, system []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		switch dir {
		case "/usr/bin", "/bin", "/usr/sbin", "/sbin":
			system = append(system, dir)
		default:
			preferred = append(preferred, dir)
		}
	}
	paths = append(preferred, paths...)
	paths = append(paths, system...)
	os.Setenv("PATH", strings.Join(paths, ":"))
}

func hideCommandWindow(*exec.Cmd) {}

func findNPM(node string) (string, error) {
	if npm, err := exec.LookPath("npm"); err == nil {
		if target, err := filepath.EvalSymlinks(npm); err == nil && filepath.Base(target) == "npm-cli.js" && regularFile(target) {
			return target, nil
		}
	}
	for _, binary := range []string{node, resolvedNode(node)} {
		script := filepath.Join(filepath.Dir(binary), "..", "lib", "node_modules", "npm", "bin", "npm-cli.js")
		if regularFile(script) {
			return script, nil
		}
	}
	return "", errors.New("未找到 npm，请安装包含 npm 的 Node.js 后重新打开应用。")
}

func resolvedNode(node string) string {
	resolved, err := filepath.EvalSymlinks(node)
	if err != nil {
		return node
	}
	return resolved
}
