package watch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The official CLI replaces entire target directories. Give it a private
// working tree and a lock containing just the selected skill. Only a verified
// package is allowed to contribute files to the real installation.
func installVerified(s Skill, result *UpdateResult) (err error) {
	if (!s.canUpdate() && !s.canRepair()) || s.plan == nil {
		return errors.New("缺少可验证的更新，请重新检查。")
	}
	lockBytes, err := os.ReadFile(s.LockPath)
	if err != nil {
		return err
	}
	if s.Missing && sha256.Sum256(lockBytes) != s.repairLock {
		return errors.New("补装需要重新预览，未写入文件。")
	}
	var before lockFile
	if json.Unmarshal(bytes.TrimPrefix(lockBytes, []byte{0xef, 0xbb, 0xbf}), &before) != nil || before.Skills[s.Name] != s.entry {
		return errors.New("安装记录已变化，请重新检查。")
	}
	if s.Global && before.Version != 3 || !s.Global && before.Version != 2 && before.Version != 1 {
		return errors.New("暂不支持安全写入此版本的安装记录。")
	}
	if err := validateLocalPackage(s); err != nil {
		return err
	}
	// Never silently expand the list of private files the user approved.
	if !s.Missing {
		now, err := installedSnapshot(s.installedDir())
		if err != nil {
			return err
		}
		for name := range now {
			if _, managed := s.plan.before[name]; !managed && !slices.Contains(s.ProtectedFiles, name) {
				return errors.New("发现新的本机文件，已暂停更新。请重新检查并确认备份清单。")
			}
		}
	}
	personal, err := backupPersonalFiles(s)
	if err != nil {
		return fmt.Errorf("本机文件备份失败，更新已停止：%w", err)
	}
	defer func() {
		if personal == nil {
			return
		}
		if err != nil {
			if recoveryErr := personal.verifyOrRestore(); recoveryErr != nil {
				err = fmt.Errorf("%w。%v。备份已保留在 %s", err, recoveryErr, personal.directory)
				return
			}
		}
		if cleanErr := os.RemoveAll(personal.directory); cleanErr != nil {
			result.BackupWarning = "临时备份清理失败，请检查 " + personal.directory
		}
	}()
	stage, err := os.MkdirTemp("", "skilldock-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	packageDir := filepath.Join(stage, ".agents", "skills", s.Name)
	if err := os.MkdirAll(filepath.Dir(packageDir), 0700); err != nil {
		return err
	}
	stageLock := filepath.Join(stage, "skills-lock.json")
	if s.Global {
		stageLock = filepath.Join(stage, ".agents", ".skill-lock.json")
	}
	if err := writeStageLock(s, lockBytes, stageLock); err != nil {
		return err
	}

	output, execution, err := runSkills(context.Background(), 3*time.Minute, stage, stageEnvironment(stage), "update", s.scope(), "--yes", s.Name)
	result.Log, result.Execution = clip(output, 9000), execution
	if err != nil {
		return fmt.Errorf("准备更新失败：%w", err)
	}
	updated, err := readLock(stageLock)
	if err != nil {
		return errors.New("无法核对临时安装记录。")
	}
	next, ok := updated.Skills[s.Name]
	if !ok || (!s.Missing && next == s.entry) || next.SkillPath != s.entry.SkillPath || next.Source != s.entry.Source ||
		(next.Commit != "" && next.Commit != s.plan.commit) {
		return errors.New("安装来源或版本与预览不一致，请重新检查。")
	}
	files, err := installedSnapshot(packageDir)
	if err != nil || !maps.Equal(fingerprints(files), s.plan.after) {
		return errors.New("下载内容与差异预览不一致，请重新检查。")
	}
	nextLock, err := mergeUpdatedEntry(s, lockBytes, stageLock, before.Version, packageDir)
	if err != nil {
		return err
	}
	if err := publishPackage(s, packageDir, lockBytes, nextLock, personal); err != nil {
		return err
	}
	result.Preserved = s.ProtectedFiles
	return nil
}

func stageEnvironment(stage string) []string {
	env := []string{"HOME=" + stage, "USERPROFILE=" + stage, "XDG_STATE_HOME=",
		"XDG_CONFIG_HOME=" + filepath.Join(stage, ".config"), "APPDATA=" + filepath.Join(stage, "roaming"),
		"LOCALAPPDATA=" + filepath.Join(stage, "local"), "FLATPAK_XDG_CONFIG_HOME="}
	for _, key := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "VIBE_HOME", "HERMES_HOME", "AUTOHAND_HOME", "GROK_HOME", "SARVAM_HOME", "REASONIX_HOME"} {
		env = append(env, key+"=")
	}
	// Git still needs its usual credential helper and URL rewrites.
	if os.Getenv("GIT_CONFIG_GLOBAL") == "" {
		home, _ := os.UserHomeDir()
		if configured := os.Getenv("HOME"); filepath.IsAbs(configured) {
			home = configured
		}
		for _, config := range []string{filepath.Join(home, ".gitconfig"), filepath.Join(home, ".config", "git", "config")} {
			if info, err := os.Stat(config); err == nil && info.Mode().IsRegular() {
				env = append(env, "GIT_CONFIG_GLOBAL="+config)
				break
			}
		}
	}
	return env
}

type rawObject = map[string]json.RawMessage

func lockObjects(data []byte) (rawObject, rawObject, error) {
	var top, entries rawObject
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &top); err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(top["skills"], &entries); err != nil {
		return nil, nil, err
	}
	return top, entries, nil
}

func writeStageLock(s Skill, data []byte, target string) error {
	top, entries, err := lockObjects(data)
	if err != nil {
		return err
	}
	// The real lock and unrelated entries are never copied to the sandbox.
	raw, err := json.Marshal(map[string]any{"version": top["version"], "skills": rawObject{s.Name: entries[s.Name]}})
	if err != nil {
		return err
	}
	return os.WriteFile(target, raw, 0600)
}

func mergeUpdatedEntry(s Skill, original []byte, stageLock string, version int, packageDir string) ([]byte, error) {
	data, err := os.ReadFile(stageLock)
	if err != nil {
		return nil, err
	}
	_, staged, err := lockObjects(data)
	if err != nil {
		return nil, err
	}
	var updated rawObject
	if err := json.Unmarshal(staged[s.Name], &updated); err != nil {
		return nil, err
	}
	if version == 1 {
		// Keep unrelated legacy entries byte-for-byte equivalent. Their v1
		// checksums would be invalid if we changed the whole lock to v2.
		hash, err := legacyDigest(context.Background(), packageDir, nil)
		if err != nil {
			return nil, err
		}
		updated["computedHash"], err = json.Marshal(hash)
		if err != nil {
			return nil, err
		}
	}
	encoded, err := json.Marshal(updated)
	if err != nil {
		return nil, err
	}
	return replaceEntry(original, s.Name, encoded)
}

// v1 sorted with JavaScript localeCompare and hashed the raw file bytes.
// Use Node's own collation to match the pinned CLI across platforms.
func legacyDigest(parent context.Context, dir string, exclude []string) (string, error) {
	const code = `
const fs = require('node:fs'), path = require('node:path');
const hash = require('node:crypto').createHash('sha256');
const exclude = new Set(JSON.parse(fs.readFileSync(0, 'utf8')) || []);
const names = fs.readdirSync('.', {recursive:true, withFileTypes:true})
  .filter(file => file.isFile())
  .map(file => path.relative('.',path.join(file.parentPath,file.name)).split(path.sep).join('/'))
  .filter(name => !exclude.has(name) && !name.split('/').some(piece => piece === '.git' || piece === 'node_modules'))
  .sort((a,b) => a.localeCompare(b));
for (const name of names) hash.update(name).update(fs.readFileSync(name));
process.stdout.write(hash.digest('hex'));`
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "-e", code)
	cmd.Dir = dir
	paths, err := json.Marshal(exclude)
	if err != nil {
		return "", err
	}
	cmd.Stdin = bytes.NewReader(paths)
	hideCommandWindow(cmd)
	out, err := cmd.Output()
	if err != nil || len(out) != 64 {
		return "", errors.New("无法生成兼容旧版的安装记录。")
	}
	return strings.TrimSpace(string(out)), nil
}
