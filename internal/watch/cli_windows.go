package watch

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

func findNPM(node string) (string, error) {
	prefixes := []string{}
	if appdata := os.Getenv("APPDATA"); appdata != "" {
		prefixes = append(prefixes, filepath.Join(appdata, "npm"))
	}
	if npm, err := exec.LookPath("npm.cmd"); err == nil {
		prefixes = append(prefixes, filepath.Dir(npm))
	}
	prefixes = append(prefixes, filepath.Dir(node))
	for _, prefix := range prefixes {
		script := filepath.Join(prefix, "node_modules", "npm", "bin", "npm-cli.js")
		if regularFile(script) {
			return script, nil
		}
	}
	return "", errors.New("找不到 npm 提供的 npm-cli.js，请确认 npm 已安装")
}
