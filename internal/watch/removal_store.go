package watch

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Each archive belongs to a single installation. Only the affected JSON member
// is kept, never another skill's lock entry or the whole project lock.
type RemovedSkill struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	Path       string    `json:"path"`
	Lock       string    `json:"lock,omitempty"`
	RecordOnly bool      `json:"recordOnly"`
	Link       string    `json:"link,omitempty"`
	RemovedAt  time.Time `json:"removedAt"`
	ExpiresAt  string    `json:"expiresAt,omitempty"`
	Protected  bool      `json:"protected,omitempty"`
	SizeBytes  int64     `json:"sizeBytes,omitempty"`
}
type archivedFile struct {
	Mode fs.FileMode
	Data []byte
}
type removalArchive struct {
	RemovedSkill
	Root      string
	Files     map[string]archivedFile
	Version   int
	Cut       []byte
	Offset    int
	Remainder [32]byte
	Entry     []byte
}

func removalDir() (string, error) {
	base, err := os.UserConfigDir()
	if runtime.GOOS == "windows" {
		base, err = os.UserCacheDir()
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(AppDataDir(base), "removed"), nil
}

func (a *Controller) RemovedSkills() ([]RemovedSkill, error) {
	dir, err := removalDir()
	if err != nil {
		return nil, err
	}
	items := []RemovedSkill{}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return items, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		f, err := os.Open(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		// The first JSON value is only the display metadata.
		var row RemovedSkill
		err = json.NewDecoder(f).Decode(&row)
		f.Close()
		if err == nil && row.ID+".json" == entry.Name() {
			info, err := entry.Info()
			if err != nil {
				return nil, err
			}
			row.SizeBytes = info.Size()
			items = append(items, row)
		}
	}
	slices.SortFunc(items, func(x, y RemovedSkill) int { return y.RemovedAt.Compare(x.RemovedAt) })
	return items, nil
}

func (r *removalArchive) save(file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	r.Protected = protectedArchives
	meta, err := json.Marshal(r.RemovedSkill)
	if err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if r.Protected {
		encrypted, err := protectArchive(data, true)
		if err != nil {
			return err
		}
		original, err := protectArchive(encrypted, false)
		if err != nil || !bytes.Equal(original, data) {
			return errors.New("无法验证加密备份，取消移除。")
		}
		data = encrypted
	}
	body := append(append(meta, '\n'), data...)
	digest := sha256.Sum256(body)
	body = fmt.Appendf(body, "\n%x", digest)
	tmp, err := os.CreateTemp(filepath.Dir(file), "archive-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(body)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	saved, err := os.ReadFile(tmp.Name())
	if err != nil || !bytes.Equal(saved, body) {
		return errors.New("备份校验失败，已取消移除。")
	}
	return os.Rename(tmp.Name(), file)
}

func loadRemoval(file string) (removalArchive, error) {
	var r removalArchive
	invalid := errors.New("本机备份缺失或校验失败，无法恢复。")
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() {
		return r, invalid
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return r, err
	}
	sep := bytes.LastIndexByte(data, '\n')
	if sep < 0 || fmt.Sprintf("%x", sha256.Sum256(data[:sep])) != string(data[sep+1:]) {
		return r, invalid
	}
	meta, body, ok := bytes.Cut(data[:sep], []byte{'\n'})
	var display RemovedSkill
	if !ok || json.Unmarshal(meta, &display) != nil {
		return r, invalid
	}
	if display.Protected {
		body, err = protectArchive(body, false)
		if err != nil {
			return r, err
		}
	}
	if json.Unmarshal(body, &r) != nil || display != r.RemovedSkill ||
		r.ID+".json" != filepath.Base(file) || filepath.Base(r.Path) != r.Name || !filepath.IsAbs(r.Path) || !filepath.IsAbs(r.Root) {
		return r, invalid
	}
	return r, nil
}

// Remove a member together with one adjacent comma. Keep the original bytes
// so an unmodified lock can be restored exactly, including BOM and CRLF.
func (r *removalArchive) removeEntry(lock []byte) ([]byte, error) {
	top, entries, err := lockObjects(lock)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(top["version"], &r.Version); err != nil {
		return nil, err
	}
	r.Entry = entries[r.Name]
	data := bytes.TrimPrefix(lock, []byte{0xef, 0xbb, 0xbf})
	start, end, err := member(data, "skills")
	if err != nil {
		return nil, err
	}
	obj := data[start:end]
	_, stop, err := member(obj, r.Name)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(obj))
	if _, err = dec.Token(); err != nil {
		return nil, err
	}
	for dec.More() {
		i := int(dec.InputOffset())
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if key == r.Name {
			if i == 1 && len(entries) > 1 {
				comma := bytes.IndexByte(obj[stop:], ',')
				if comma < 0 {
					return nil, errors.New("安装记录格式无效。")
				}
				stop += comma + 1
			}
			pos := len(lock) - len(data) + start
			r.Offset = pos + i
			r.Cut = lock[r.Offset : pos+stop]
			next := bytes.Join([][]byte{lock[:r.Offset], lock[pos+stop:]}, nil)
			_, after, err := lockObjects(next)
			if err != nil || after[r.Name] != nil || len(after) != len(entries)-1 {
				return nil, errors.New("无法单独移除此条记录。")
			}
			r.Remainder = sha256.Sum256(next)
			return next, nil
		}
		var raw json.RawMessage
		if err = dec.Decode(&raw); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("没有找到对应安装记录。")
}

func (r *removalArchive) restoreEntry(lock []byte) ([]byte, error) {
	top, entries, err := lockObjects(lock)
	if err != nil {
		return nil, err
	}
	var version int
	if json.Unmarshal(top["version"], &version) != nil || version != r.Version || !json.Valid(r.Entry) {
		return nil, errors.New("安装记录版本已变化，已保留备份。")
	}
	if _, exists := entries[r.Name]; exists {
		return nil, errors.New("已有同名安装记录，无法覆盖。")
	}
	if sha256.Sum256(lock) == r.Remainder && r.Offset > 0 && r.Offset < len(lock) {
		return bytes.Join([][]byte{lock[:r.Offset], r.Cut, lock[r.Offset:]}, nil), nil
	}
	// Other skills changed after removal. Insert only our own entry.
	data := bytes.TrimPrefix(lock, []byte{0xef, 0xbb, 0xbf})
	pos, _, err := member(data, "skills")
	if err != nil {
		return nil, err
	}
	pos += len(lock) - len(data) + 1
	key, _ := json.Marshal(r.Name)
	field := bytes.Join([][]byte{[]byte("\n    "), key, []byte(": "), r.Entry}, nil)
	if len(entries) != 0 {
		field = append(field, ',')
	}
	out := bytes.Join([][]byte{lock[:pos], field, lock[pos:]}, nil)
	if !json.Valid(bytes.TrimPrefix(out, []byte{0xef, 0xbb, 0xbf})) {
		return nil, errors.New("无法安全恢复安装记录。")
	}
	return out, nil
}

func swapRemovalLock(file string, before, after []byte) error {
	if file == "" {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".skilldock-lock-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(after)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	current, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(current, before) {
		return errors.New("安装记录发生变化，已停止操作。")
	}
	return os.Rename(tmp.Name(), file)
}
