package watch

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

type personalBackup struct {
	directory string
	installed string
	files     []backupFile
}

type backupFile struct {
	path   string
	mode   fs.FileMode
	digest [sha256.Size]byte
}

// Read raw bytes, unlike the line-ending-normalized snapshots used for diffs.
func readPersonalFile(root *os.Root, name string) ([]byte, fs.FileMode, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() || info.Size() > snapshotLimit {
		return nil, 0, errors.New("文件类型或大小超出备份范围")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, info.Size()+1))
	if err != nil {
		return nil, 0, err
	}
	if int64(len(data)) != info.Size() {
		return nil, 0, errors.New("读取时文件发生变化")
	}
	return data, info.Mode().Perm(), nil
}

func backupPersonalFiles(s Skill) (*personalBackup, error) {
	if len(s.ProtectedFiles) == 0 {
		return nil, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	parent := filepath.Join(AppDataDir(cache), "backups")
	if err := os.MkdirAll(parent, 0700); err != nil {
		return nil, err
	}
	directory, err := os.MkdirTemp(parent, "update-")
	if err != nil {
		return nil, err
	}
	complete := false
	defer func() {
		if !complete {
			os.RemoveAll(directory)
		}
	}()
	dest, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer dest.Close()
	source, err := os.OpenRoot(s.installedDir())
	if err != nil {
		return nil, err
	}
	defer source.Close()
	backup := &personalBackup{directory: directory, installed: s.installedDir()}
	for _, name := range s.ProtectedFiles {
		local, err := filepath.Localize(name)
		if err != nil {
			return nil, err
		}
		data, mode, err := readPersonalFile(source, local)
		if err != nil {
			return nil, fmt.Errorf("%s：%w", name, err)
		}
		if err := dest.MkdirAll(filepath.Dir(local), 0700); err != nil {
			return nil, err
		}
		if err := writeNewFile(dest, local, data, 0600); err != nil {
			return nil, err
		}
		digest := sha256.Sum256(data)
		saved, _, err := readPersonalFile(dest, local)
		if err != nil || sha256.Sum256(saved) != digest {
			return nil, fmt.Errorf("%s 的备份校验失败", name)
		}
		backup.files = append(backup.files, backupFile{local, mode, digest})
	}
	complete = true
	return backup, nil
}

func (b *personalBackup) verifyOrRestore() error {
	if b == nil {
		return nil
	}
	root, err := os.OpenRoot(b.installed)
	if err != nil {
		return err
	}
	defer root.Close()
	var failed error
	for _, file := range b.files {
		if err := b.ensureFile(root, file); err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s：%w", file.path, err))
		}
	}
	return failed
}

func (b *personalBackup) ensureFile(root *os.Root, file backupFile) error {
	data, _, err := readPersonalFile(root, file.path)
	if errors.Is(err, fs.ErrNotExist) {
		saved, err := os.OpenRoot(b.directory)
		if err != nil {
			return err
		}
		defer saved.Close()
		original, _, readErr := readPersonalFile(saved, file.path)
		if readErr != nil || sha256.Sum256(original) != file.digest {
			return errors.New("备份校验失败")
		}
		if err := root.MkdirAll(filepath.Dir(file.path), 0700); err != nil {
			return err
		}
		if err := writeNewFile(root, file.path, original, file.mode); err != nil {
			return err
		}
		data, _, err = readPersonalFile(root, file.path)
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if sha256.Sum256(data) != file.digest {
		return errors.New("更新期间本机文件发生了变化，已保留新内容")
	}
	return nil
}
