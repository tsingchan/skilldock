//go:build windows || darwin

package watch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

var cliInstallMu sync.Mutex

func cliCommand(ctx context.Context, args ...string) (*exec.Cmd, error) {
	node, err := exec.LookPath("node")
	if err != nil {
		return nil, errors.New("缺少 Node.js，请安装 Node.js 22.20 或更高版本后重新打开应用")
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("无法定位本机 CLI 缓存: %w", err)
	}
	script, err := cachedSkillsCLI(ctx, node, filepath.Join(AppDataDir(cache), "cli"))
	if err != nil {
		return nil, err
	}
	// npm exec uses cmd.exe to run package shims on Windows. Once installed,
	// invoke the official package's Node entry directly to avoid that shell.
	return exec.CommandContext(ctx, node, append([]string{script}, args...)...), nil
}

func cachedSkillsCLI(ctx context.Context, node, cache string) (string, error) {
	prefix := filepath.Join(cache, cliVersion)
	entry := filepath.Join("node_modules", "skills", "bin", "cli.mjs")
	script := filepath.Join(prefix, entry)
	if regularFile(script) {
		return script, nil
	}

	cliInstallMu.Lock()
	defer cliInstallMu.Unlock()
	if regularFile(script) {
		return script, nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	npm, err := findNPM(node)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(cache, 0700); err != nil {
		return "", fmt.Errorf("无法创建 CLI 缓存: %w", err)
	}
	stage, err := os.MkdirTemp(cache, "install-")
	if err != nil {
		return "", fmt.Errorf("无法准备 CLI 缓存: %w", err)
	}
	defer os.RemoveAll(stage)

	// Installation has no lifecycle scripts and does not run package shims.
	cmd := exec.CommandContext(ctx, node, npm, "install", "--prefix", stage, "--ignore-scripts",
		"--no-save", "--package-lock=false", "--no-audit", "--no-fund", "--no-update-notifier",
		"--prefer-offline", "--", cliPackage)
	cmd.Dir = stage
	cmd.Env = commandEnv()
	cmd.WaitDelay = 3 * time.Second
	hideCommandWindow(cmd)
	log := limitedOutput{limit: 16384}
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("初始化 skills CLI 失败: %w\n%s", err, cleanLog(log.buf.String()))
	}
	if !regularFile(filepath.Join(stage, entry)) {
		return "", errors.New("npm 安装结束，但未找到官方 skills CLI 入口")
	}
	// A successful rename publishes a complete package tree. If another app
	// instance published first, use its completed installation.
	if err := os.Rename(stage, prefix); err != nil && !regularFile(script) {
		return "", fmt.Errorf("无法启用本机 CLI 缓存: %w", err)
	}
	return script, nil
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
