//go:build windows || darwin

package watch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type ToolStatus struct {
	Name   string `json:"name"`
	Ready  bool   `json:"ready"`
	Detail string `json:"detail"`
}

func CheckTools() []ToolStatus {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	nodePath, _ := exec.LookPath("node")
	node := inspectTool(ctx, "Node.js", nodePath, "--version")
	if node.Ready && !supportedNode(node.Detail) {
		node.Ready = false
		node.Detail += "，需要 22.20.0 或更高版本"
	}
	npm := ToolStatus{Name: "npm", Detail: "随 Node.js 安装"}
	if nodePath != "" {
		if script, err := findNPM(nodePath); err == nil {
			npm = inspectTool(ctx, "npm", nodePath, script, "--version")
		}
	}
	gitPath, _ := exec.LookPath("git")
	git := ToolStatus{Name: "Git", Detail: "请安装 Git 或 Xcode 命令行工具"}
	if runtime.GOOS != "darwin" || gitPath != "/usr/bin/git" || appleCommandLineToolsAvailable(ctx) {
		git = inspectTool(ctx, "Git", gitPath, "--version")
	}
	return []ToolStatus{node, npm, git}
}

func checkRequirements() string {
	tools := CheckTools()
	missing := []string{}
	for _, tool := range tools {
		if tool.Ready {
			continue
		}
		if tool.Name == "npm" {
			cache, err := os.UserCacheDir()
			if err == nil && regularFile(filepath.Join(AppDataDir(cache), "cli", cliVersion, "node_modules", "skills", "bin", "cli.mjs")) {
				continue
			}
		}
		if tool.Name == "Node.js" {
			missing = append(missing, "Node.js 22.20.0 或更高版本")
		} else {
			missing = append(missing, tool.Name)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return "可以浏览本机清单。要检查更新，请先配置 " + strings.Join(missing, "、") + "，然后重新打开应用。"
}

func appleCommandLineToolsAvailable(ctx context.Context) bool {
	return exec.CommandContext(ctx, "/usr/bin/xcode-select", "-p").Run() == nil
}

func inspectTool(ctx context.Context, name, binary string, args ...string) ToolStatus {
	status := ToolStatus{Name: name, Detail: "未找到，请安装后重新打开应用"}
	if binary == "" {
		return status
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	hideCommandWindow(cmd)
	cmd.Env = commandEnv()
	cmd.Dir, _ = os.UserHomeDir()
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		status.Detail = "无法运行，请检查安装"
		return status
	}
	status.Detail = strings.TrimPrefix(strings.TrimSpace(string(out)), "git version ")
	status.Ready = true
	return status
}

func supportedNode(version string) bool {
	fields := strings.Split(strings.TrimPrefix(version, "v"), ".")
	if len(fields) != 3 {
		return false
	}
	major, majorErr := strconv.Atoi(fields[0])
	minor, minorErr := strconv.Atoi(fields[1])
	return majorErr == nil && minorErr == nil && (major > 22 || major == 22 && minor >= 20)
}
