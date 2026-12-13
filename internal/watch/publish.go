package watch

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

func validateLocalPackage(s Skill) error {
	if s.Missing {
		_, err := repairTarget(s, false)
		return err
	}
	if s.undo != nil {
		if _, err := repairTarget(s, true); err != nil {
			return err
		}
		sums, err := repairFiles(s.installedDir())
		if err != nil || !maps.Equal(sums, s.undo.Files) {
			return errors.New("补装文件有变化，已停止撤销。")
		}
	}
	dir := s.installedDir()
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return errors.New("无法确认安装目录，已暂停更新。")
	}
	installed, err := installedSnapshot(dir)
	if err != nil {
		return err
	}
	for name, sum := range s.plan.before {
		if slices.Contains(s.ProtectedFiles, name) {
			continue
		}
		content, ok := installed[name]
		if !ok || sha256.Sum256(content) != sum {
			return fmt.Errorf("%s 已在本机发生变化，请重新检查。", name)
		}
	}
	for name := range s.plan.after {
		if slices.Contains(s.ProtectedFiles, name) {
			continue
		}
		if _, tracked := s.plan.before[name]; tracked {
			continue
		}
		path, err := filepath.Localize(name)
		if err != nil {
			return err
		}
		if _, err := os.Lstat(filepath.Join(dir, path)); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("本机已有 %s，新版需要使用同一路径，已暂停更新。", name)
		}
	}
	return nil
}

func writeNewFile(root *os.Root, name string, data []byte, mode fs.FileMode) error {
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	err = errors.Join(err, file.Sync(), file.Close())
	if err != nil {
		root.Remove(name)
	}
	return err
}

// Before replacing a file, move it aside on the same volume. Local-only
// files stay at their original paths throughout the update and rollback.
func publishPackage(s Skill, stage string, originalLock, nextLock []byte, personal *personalBackup) (err error) {
	lock, err := os.OpenFile(s.LockPath+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("无法锁定安装记录，请稍后重试。")
	}
	lock.Close()
	defer os.Remove(lock.Name())
	if err := validateLocalPackage(s); err != nil {
		return err
	}
	lockInfo, err := os.Lstat(s.LockPath)
	if err != nil || !lockInfo.Mode().IsRegular() {
		return errors.New("安装记录路径无法验证。")
	}
	checkLock := func() error {
		current, err := os.ReadFile(s.LockPath)
		if err != nil || !bytes.Equal(current, originalLock) {
			return errors.New("安装记录已变化，请重新检查。")
		}
		return nil
	}
	if err := checkLock(); err != nil {
		return err
	}
	ready, err := os.CreateTemp(filepath.Dir(s.LockPath), ".skilldock-lock-")
	if err != nil {
		return err
	}
	defer os.Remove(ready.Name())
	_, err = ready.Write(nextLock)
	if err = errors.Join(err, ready.Sync(), ready.Close()); err != nil {
		return err
	}

	dir := s.installedDir()
	dirCount := 0
	if s.Missing {
		dirCount, err = repairTarget(s, false)
		if err != nil {
			return err
		}
		defer func() {
			if err != nil {
				cleanRepairDirs(s, dirCount)
			}
		}()
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		if _, err := repairTarget(s, false); err != nil {
			return err
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	backup, err := os.MkdirTemp(dir, ".skilldock-rollback-")
	if err != nil {
		return err
	}
	recovery := filepath.Base(backup)
	moved, created := []string{}, []string{}
	written := map[string][32]byte{}
	defer func() {
		if err != nil {
			var rollback error
			for _, path := range created {
				content, readErr := root.ReadFile(path)
				if readErr != nil || sha256.Sum256(content) != written[filepath.ToSlash(path)] {
					rollback = errors.Join(rollback, fmt.Errorf("文件已变化：%s", path))
					continue
				}
				rollback = errors.Join(rollback, root.Remove(path))
			}
			for _, path := range moved {
				if _, statErr := root.Lstat(path); !errors.Is(statErr, fs.ErrNotExist) {
					rollback = errors.Join(rollback, fmt.Errorf("已保留本机文件 %s", path))
					continue
				}
				rollback = errors.Join(rollback, root.Rename(filepath.Join(recovery, path), path))
			}
			if rollback != nil {
				err = fmt.Errorf("%w。部分文件需手动恢复，原文件保存在 %s：%v", err, backup, rollback)
				return
			}
		}
		root.RemoveAll(recovery)
	}()
	for _, name := range slices.Sorted(maps.Keys(s.plan.before)) {
		if slices.Contains(s.ProtectedFiles, name) {
			continue
		}
		old := s.plan.before[name]
		if next, ok := s.plan.after[name]; ok && old == next {
			continue
		}
		path, err := filepath.Localize(name)
		if err != nil {
			return err
		}
		saved := filepath.Join(recovery, path)
		if err := root.MkdirAll(filepath.Dir(saved), 0700); err != nil {
			return err
		}
		if err := root.Rename(path, saved); err != nil {
			return err
		}
		moved = append(moved, path)
		content, err := root.ReadFile(saved)
		if err != nil || sha256.Sum256(compareContent(content)) != old || (s.undo != nil && sha256.Sum256(content) != s.undo.Files[name]) {
			return fmt.Errorf("更新时 %s 发生变化，已停止写入。", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.plan.after)) {
		if slices.Contains(s.ProtectedFiles, name) {
			continue
		}
		next := s.plan.after[name]
		if old, ok := s.plan.before[name]; ok && old == next {
			continue
		}
		path, err := filepath.Localize(name)
		if err != nil {
			return err
		}
		src := filepath.Join(stage, path)
		info, err := os.Lstat(src)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("安装文件 %s 不可读。", name)
		}
		content, err := os.ReadFile(src)
		if err != nil || sha256.Sum256(compareContent(content)) != next {
			return fmt.Errorf("安装文件 %s 校验失败。", name)
		}
		if err := root.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err := writeNewFile(root, path, content, info.Mode()); err != nil {
			return err
		}
		created = append(created, path)
		written[name] = sha256.Sum256(content)
	}
	// The user's files must be intact before the new lock can be committed.
	if err := personal.verifyOrRestore(); err != nil {
		return err
	}
	if err := checkLock(); err != nil {
		return err
	}
	if s.Missing {
		receipt, saveErr := saveRepair(s, originalLock, nextLock, dirCount, written)
		if saveErr != nil {
			return fmt.Errorf("无法保存撤销记录，已停止补装：%w", saveErr)
		}
		defer func() {
			if err != nil {
				os.Remove(receipt)
			}
		}()
		if err := checkLock(); err != nil {
			return err
		}
	}
	return os.Rename(ready.Name(), s.LockPath)
}
