package watch

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// Save only the single original JSON value. Never copy the entire lock,
// unrelated repository URLs, or user configuration into an undo record.
type repairRecord struct {
	Before      []byte
	BeforeHash  [32]byte
	After       [32]byte
	Version     int
	Commit      string
	Files       map[string][32]byte
	CreatedDirs int
}

// Writing other entries can re-indent the lock file. Only a change to this
// entry should prevent undoing a repair.
func entryHash(entry []byte) [32]byte {
	var compact bytes.Buffer
	if json.Compact(&compact, entry) != nil {
		return [32]byte{}
	}
	return sha256.Sum256(compact.Bytes())
}

func repairFile(s Skill) (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(AppDataDir(config), "repairs", s.ID+".json"), nil
}

// Locate a JSON member without reformatting any surrounding bytes. Reject
// duplicate names to avoid writing a different value from the one we read.
func member(data []byte, key string) (int, int, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	first, err := d.Token()
	invalid := errors.New("无法唯一定位安装记录，已停止写入。")
	if err != nil || first != json.Delim('{') {
		return 0, 0, invalid
	}
	start, end := 0, 0
	for d.More() {
		name, err := d.Token()
		var v json.RawMessage
		if err != nil || d.Decode(&v) != nil {
			return 0, 0, invalid
		}
		if name == key {
			if end != 0 {
				return 0, 0, invalid
			}
			end = int(d.InputOffset())
			start = end - len(v)
		}
	}
	if end == 0 {
		return 0, 0, invalid
	}
	return start, end, nil
}

func replaceEntry(lock []byte, name string, entry []byte) ([]byte, error) {
	if !json.Valid(entry) {
		return nil, errors.New("安装记录内容无效。")
	}
	data := bytes.TrimPrefix(lock, []byte{0xef, 0xbb, 0xbf})
	offset, end, err := member(data, "skills")
	if err != nil {
		return nil, err
	}
	i, j, err := member(data[offset:end], name)
	if err != nil {
		return nil, err
	}
	offset += len(lock) - len(data)
	return bytes.Join([][]byte{lock[:offset+i], entry, lock[offset+j:]}, nil), nil
}

// Hash exact bytes including line endings. Do not skip metadata, newly
// created personal files, unreadable paths or symlinks during undo checks.
func repairFiles(dir string) (map[string][32]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	sums := map[string][32]byte{}
	var total int64
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		native, err := filepath.Localize(path)
		if err != nil {
			return err
		}
		data, _, err := readPersonalFile(root, native)
		if err != nil {
			return err
		}
		total += int64(len(data))
		if total > snapshotLimit {
			return errors.New("文件大小超出核对范围。")
		}
		sums[path] = sha256.Sum256(data)
		return nil
	})
	return sums, err
}

func saveRepair(s Skill, original, next []byte, dirCount int, created map[string][32]byte) (string, error) {
	file, err := repairFile(s)
	if err != nil {
		return "", err
	}
	_, old, err := lockObjects(original)
	if err != nil {
		return "", err
	}
	top, entries, err := lockObjects(next)
	if err != nil {
		return "", err
	}
	rec := repairRecord{Before: old[s.Name], BeforeHash: sha256.Sum256(old[s.Name]), After: entryHash(entries[s.Name]), Commit: s.plan.commit, CreatedDirs: dirCount}
	if err = json.Unmarshal(top["version"], &rec.Version); err != nil {
		return "", err
	}
	rec.Files, err = repairFiles(s.installedDir())
	if err != nil || !maps.Equal(rec.Files, created) || len(rec.Files) != len(s.plan.after) {
		return "", errors.New("写入期间安装目录发生变化，已停止补装。")
	}
	for path := range s.plan.after {
		if _, ok := rec.Files[path]; !ok {
			return "", errors.New("未找到刚写入的文件。")
		}
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "repair-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return "", err
	}
	check, err := os.ReadFile(tmp.Name())
	if err != nil || !bytes.Equal(check, data) {
		return "", errors.New("撤销记录校验失败。")
	}
	if err = os.Rename(tmp.Name(), file); err != nil {
		return "", err
	}
	return file, nil
}

func checkedRepair(s Skill, lock []byte) (*repairRecord, [32]byte, error) {
	var hash [32]byte
	if _, err := repairTarget(s, true); err != nil {
		return nil, hash, err
	}
	file, err := repairFile(s)
	if err != nil {
		return nil, hash, err
	}
	raw, err := os.ReadFile(file)
	var rec repairRecord
	if err != nil || json.Unmarshal(raw, &rec) != nil || !json.Valid(rec.Before) || sha256.Sum256(rec.Before) != rec.BeforeHash || !shaPattern.MatchString(rec.Commit) ||
		rec.CreatedDirs < 0 || rec.CreatedDirs > 3 || len(rec.Files) == 0 {
		return nil, hash, errors.New("撤销记录缺失或不完整，已保留当前文件。")
	}
	top, entries, err := lockObjects(lock)
	var version int
	if err != nil || json.Unmarshal(top["version"], &version) != nil || version != rec.Version || entryHash(entries[s.Name]) != rec.After {
		return nil, hash, errors.New("该 Skill 的安装记录在补装后发生了变化，无法安全撤销。")
	}
	sums, err := repairFiles(s.installedDir())
	if err != nil || !maps.Equal(sums, rec.Files) {
		return nil, hash, errors.New("补装后有文件新增、修改、移除或无法读取。为保护本机内容，已停止撤销。")
	}
	return &rec, sha256.Sum256(raw), nil
}

// Only attempt to remove empty directories that did not exist previously.
func cleanRepairDirs(s Skill, count int) {
	names := map[string]bool{}
	for name := range s.plan.after {
		path, err := filepath.Localize(name)
		if err != nil {
			continue
		}
		for parent := filepath.Dir(path); parent != "."; parent = filepath.Dir(parent) {
			names[parent] = true
		}
	}
	dirs := slices.Sorted(maps.Keys(names))
	slices.Reverse(dirs)
	removeEmpty := func(dir string) {
		if info, err := os.Lstat(dir); err == nil && info.IsDir() && info.Mode()&fs.ModeSymlink == 0 {
			_ = os.Remove(dir)
		}
	}
	dir := s.installedDir()
	for _, name := range dirs {
		removeEmpty(filepath.Join(dir, name))
	}
	for i := 0; i < count; i++ {
		removeEmpty(dir)
		dir = filepath.Dir(dir)
	}
}

func undoRepair(s Skill, lock []byte, rec *repairRecord) UpdateResult {
	result := UpdateResult{}
	next, err := replaceEntry(lock, s.Name, rec.Before)
	if err != nil {
		return UpdateResult{Error: err.Error()}
	}
	files, err := installedSnapshot(s.installedDir())
	if err != nil || len(files) != len(rec.Files) {
		return UpdateResult{Error: "无法核实补装文件，已停止撤销。"}
	}
	s.Missing = false
	s.ProtectedFiles = nil
	s.undo = rec
	s.plan = &updatePlan{before: fingerprints(files), after: map[string][32]byte{}}
	if err = publishPackage(s, "", lock, next, nil); err != nil {
		return UpdateResult{Error: err.Error()}
	}
	s.plan.after = rec.Files
	cleanRepairDirs(s, rec.CreatedDirs)
	file, _ := repairFile(s)
	if err := os.Remove(file); err != nil {
		result.BackupWarning = fmt.Sprintf("已撤销，请检查残留的撤销记录 %s", file)
	}
	return result
}
