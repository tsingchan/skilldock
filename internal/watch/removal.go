package watch

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type RemovalPreview struct {
	ExpiresAt string   `json:"expiresAt"`
	Protected bool     `json:"protected"`
	Token     string   `json:"token"`
	Lock      string   `json:"lock"`
	Link      string   `json:"link"`
	Files     []string `json:"files"`
}
type removalTicket struct {
	id, token      string
	permanentToken string
	expiresAt      string
	validUntil     time.Time
	checked        time.Time
	lock, files    [32]byte
}

var changedRemoval = errors.New("预览后文件或安装记录发生变化，已取消操作。请重新检查。")

// Never accept a path from the UI. Restrict both directions to the original
// installation, including the current scan scope after restarting the app.
func (r *removalArchive) validate(home string, scan ScanSettings) error {
	invalid := errors.New("无法确认原安装范围，请检查项目扫描目录和 Agent 选择。")
	if r.Name == "" || filepath.Base(r.Path) != r.Name || !filepath.IsLocal(r.Name) || strings.HasPrefix(r.Name, ".") {
		return invalid
	}
	users, projects := agentDirectories(home, scan.AgentIDs)
	parent := filepath.Dir(r.Path)
	valid := false
	if r.Kind == "project" {
		if !scan.covers(r.Root) || scan.excludes(r.Root) {
			return invalid
		}
		for sub := range projects {
			if parent == filepath.Join(r.Root, sub, "skills") {
				valid = true
				break
			}
		}
		if r.Lock != "" && r.Lock != filepath.Join(r.Root, "skills-lock.json") {
			return invalid
		}
	} else {
		if r.Root != home {
			return invalid
		}
		for _, d := range users {
			if d.path == parent && d.kind == r.Kind {
				valid = true
				break
			}
		}
		if r.Lock != "" && r.Lock != globalLockPath(home) {
			return invalid
		}
	}
	if !valid || r.Lock != "" && parent != filepath.Join(r.Root, ".agents", "skills") {
		return invalid
	}
	if r.RecordOnly && r.Lock == "" {
		return invalid
	}
	if r.Lock != "" {
		info, err := os.Lstat(r.Lock)
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("安装记录不存在或指向其他位置。")
		}
	}
	if r.RecordOnly {
		return nil
	}
	// Directory junctions at the leaf can be detached as links. Never move
	// a physical install through a redirected parent.
	for dir := parent; dir != r.Root; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return errors.New("上级目录不存在或是链接，无法安全操作。")
		}
		if filepath.Dir(dir) == dir || !strings.HasPrefix(pathKey(dir), pathKey(r.Root)+string(filepath.Separator)) {
			break
		}
	}
	return nil
}

func captureRemoval(dir string) (map[string]archivedFile, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files := map[string]archivedFile{}
	var size int64
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		if !utf8.ValidString(path) || strings.EqualFold(d.Name(), ".git") || !d.IsDir() && !d.Type().IsRegular() {
			return errors.New("目录中含独立 Git 仓库、链接或特殊文件，已停止移除。")
		}
		if d.IsDir() {
			files[path] = archivedFile{Mode: fs.ModeDir}
			return nil
		}
		local, err := filepath.Localize(path)
		if err != nil {
			return err
		}
		data, mode, err := readPersonalFile(root, local)
		if err != nil {
			return err
		}
		size += int64(len(data))
		if size > snapshotLimit {
			return errors.New("目录超过 32 MiB，无法完整备份，已停止移除。")
		}
		files[path] = archivedFile{mode, data}
		return nil
	})
	if err == nil && files["SKILL.md"].Data == nil {
		return nil, changedRemoval
	}
	return files, err
}

func (r *removalArchive) inspect() ([32]byte, error) {
	var sum [32]byte
	if r.RecordOnly {
		if _, err := os.Stat(filepath.Join(r.Path, "SKILL.md")); !errors.Is(err, fs.ErrNotExist) {
			return sum, changedRemoval
		}
		return sum, nil
	}
	info, err := os.Lstat(r.Path)
	if err != nil {
		return sum, err
	}
	// On Windows os.Lstat reports directory junctions as ModeIrregular.
	// Readlink confirms the reparse point before we move the link itself.
	if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		r.Link, err = os.Readlink(r.Path)
		return sha256.Sum256([]byte(r.Link)), err
	}
	if !info.IsDir() {
		return sum, errors.New("无法安全识别该安装目录。")
	}
	r.Files, err = captureRemoval(r.Path)
	if err != nil {
		return sum, err
	}
	data, err := json.Marshal(r.Files)
	return sha256.Sum256(data), err
}

func (a *Controller) PreviewRemoval(id string) (RemovalPreview, error) {
	var p RemovalPreview
	a.mu.Lock()
	s, ok := a.findLocked(id)
	scan, checked, busy := a.scan, a.state.Checked, a.state.Running == "update"
	a.mu.Unlock()
	if !ok || busy || a.ctx.Err() != nil {
		return p, errors.New("无法移除，请刷新后重试。")
	}
	r := archiveFor(s)
	if err := r.validate(a.home, scan); err != nil {
		return p, err
	}
	now := time.Now()
	t := removalTicket{id: id, checked: checked, token: rand.Text(), validUntil: now.Add(10 * time.Minute),
		expiresAt: now.AddDate(0, 0, 30).UTC().Format(time.RFC3339)}
	if s.Managed {
		lock, err := readRepairLock(s)
		if err != nil {
			return p, err
		}
		if _, err = r.removeEntry(lock); err != nil {
			return p, err
		}
		t.lock = sha256.Sum256(lock)
	}
	digest, err := r.inspect()
	if err != nil {
		return p, err
	}
	t.files = digest
	p.Files = []string{}
	for name, f := range r.Files {
		if !f.Mode.IsDir() {
			p.Files = append(p.Files, name)
		}
	}
	slices.Sort(p.Files)
	p.Token, p.Link, p.Lock = t.token, r.Link, r.Lock
	p.Protected = protectedArchives
	p.ExpiresAt = t.expiresAt
	a.mu.Lock()
	defer a.mu.Unlock()
	if checked != a.state.Checked || a.state.Running == "update" || !scan.same(a.scan) {
		return RemovalPreview{}, changedRemoval
	}
	a.removal = t
	return p, nil
}

func archiveFor(s Skill) removalArchive {
	return removalArchive{RemovedSkill: RemovedSkill{Name: s.Name, Kind: s.Kind, Path: s.LocalPath, Lock: s.LockPath, RecordOnly: s.Missing}, Root: s.Root}
}

// The ordinary preview token alone must never authorize permanent removal.
func (a *Controller) PreparePermanentRemoval(id, token string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := &a.removal
	if token == "" || t.id != id || t.token != token || a.ctx.Err() != nil || a.state.Running != "" || t.checked != a.state.Checked || time.Now().After(t.validUntil) {
		return "", changedRemoval
	}
	t.permanentToken = rand.Text()
	return t.permanentToken, nil
}

func (a *Controller) ConfirmRemoval(id, token, retention string) error {
	started := time.Now()
	a.mu.Lock()
	s, ok := a.findLocked(id)
	t := a.removal
	valid := (retention == "30d" || retention == "keep") && t.token == token || retention == "none" && t.permanentToken == token
	if !ok || a.ctx.Err() != nil || a.state.Running != "" || token == "" || !valid || t.id != id || t.checked != a.state.Checked || time.Now().After(t.validUntil) {
		a.mu.Unlock()
		return errors.New("确认已失效或有任务正在进行，请重新预览。")
	}
	a.removal = removalTicket{}
	a.state.Running = "update"
	a.signalChange()
	scan := a.scan
	a.mu.Unlock()
	r := archiveFor(s)
	if retention == "30d" {
		r.ExpiresAt = t.expiresAt
	}
	a.archiveMu.Lock()
	err := r.remove(a.home, scan, s, t, retention != "none")
	a.archiveMu.Unlock()
	title := "移除 Skill"
	if s.Missing {
		title = "移除安装记录"
	} else if r.Link != "" {
		title = "移除 Skill 链接"
	}
	backup := map[string]string{"30d": "备份保留 30 天", "keep": "备份长期保留", "none": "永久移除，未留备份"}
	e := Activity{Title: title, Target: activityName(s.Name), Scope: activityItem(s).Scope, Summary: backup[retention], Started: started.UTC()}
	if err != nil && strings.Contains(err.Error(), "安装已移除。") {
		e.Result = "attention"
		e.Summary += " · 有文件未能清理"
		a.record(e)
	} else {
		a.logOperation(e, err)
	}
	a.mu.Lock()
	if err == nil {
		a.state.Skills = slices.DeleteFunc(slices.Clone(a.state.Skills), func(row Skill) bool { return row.ID == id })
	}
	a.startCheckLocked(removalCheck)
	a.mu.Unlock()
	return err
}

func lockRemoval(lock string) (func(), error) {
	if lock == "" {
		return func() {}, nil
	}
	file, err := os.OpenFile(lock+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, errors.New("安装记录正在使用或不可写，请稍后重试。")
	}
	file.Close()
	return func() { _ = os.Remove(file.Name()) }, nil
}

func (r *removalArchive) remove(home string, scan ScanSettings, s Skill, t removalTicket, archive bool) (err error) {
	if err = r.validate(home, scan); err != nil {
		return err
	}
	unlock, err := lockRemoval(r.Lock)
	if err != nil {
		return err
	}
	defer unlock()
	var before, after []byte
	if s.Managed {
		before, err = readRepairLock(s)
		if err != nil || sha256.Sum256(before) != t.lock {
			return changedRemoval
		}
		after, err = r.removeEntry(before)
		if err != nil {
			return err
		}
	}
	digest, err := r.inspect()
	if err != nil || digest != t.files {
		return changedRemoval
	}
	r.ID, r.RemovedAt = rand.Text(), time.Now().UTC()
	var file string
	if archive {
		dir, e := removalDir()
		if e != nil {
			return e
		}
		file = filepath.Join(dir, r.ID+".json")
		if err = r.save(file); err != nil {
			return fmt.Errorf("备份失败，未移除：%w", err)
		}
	}
	keep := false
	defer func() {
		if archive && !keep {
			_ = os.Remove(file)
		}
	}()
	if !r.RecordOnly {
		parent := filepath.Dir(r.Path)
		parked := filepath.Join(parent, ".skilldock-"+r.ID)
		if r.Link != "" && archive {
			parked = file + ".link"
		}
		if err = os.Rename(r.Path, parked); err != nil {
			return fmt.Errorf("无法将安装移入备份区，原位置未变：%w", err)
		}
		defer func() {
			if err != nil {
				if rollback := os.Rename(parked, r.Path); rollback != nil {
					keep = true
					err = fmt.Errorf("%w。原内容保存在 %s", err, parked)
				}
			} else if r.Link == "" {
				if cleanup := r.discardArchivedFiles(parked); cleanup != nil {
					err = fmt.Errorf("安装已移除。部分文件发生变化或无法清理，已保留在 %s", parked)
				}
			} else if !archive {
				if dest, e := os.Readlink(parked); e != nil || dest != r.Link || os.Remove(parked) != nil {
					err = fmt.Errorf("链接已停用，但未能清理 %s", parked)
				}
			}
		}()
		moved := *r
		moved.Path = parked
		if got, e := moved.inspect(); e != nil || got != digest {
			return changedRemoval
		}
	}
	if err = swapRemovalLock(r.Lock, before, after); err != nil {
		return err
	}
	keep = true
	if !archive && s.HasRepair {
		if receipt, e := repairFile(s); e == nil {
			_ = os.Remove(receipt)
		}
	}
	return nil
}

// A sync tool can still have a handle open after the rename. Only remove
// files whose current bytes are in the verified archive, then empty folders.
func (r *removalArchive) discardArchivedFiles(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	names := slices.Sorted(maps.Keys(r.Files))
	slices.Reverse(names)
	for _, name := range names {
		local, e := filepath.Localize(name)
		if e != nil {
			root.Close()
			return e
		}
		if f := r.Files[name]; !f.Mode.IsDir() {
			data, mode, e := readPersonalFile(root, local)
			if e != nil || mode != f.Mode || !bytes.Equal(data, f.Data) {
				root.Close()
				return changedRemoval
			}
		}
		if e := root.Remove(local); e != nil {
			root.Close()
			return e
		}
	}
	root.Close()
	return os.Remove(dir)
}

func validArchiveID(id string) bool { return len(id) == 26 && skillNamePattern.MatchString(id) }

func (a *Controller) RestoreRemoved(id string) (err error) {
	if !validArchiveID(id) {
		return errors.New("无效的恢复请求。")
	}
	a.mu.Lock()
	if a.ctx.Err() != nil || a.state.Running != "" {
		a.mu.Unlock()
		return errors.New("请等待当前操作结束。")
	}
	a.state.Running = "update"
	a.signalChange()
	scan := a.scan
	a.mu.Unlock()
	e := Activity{Title: "恢复 Skill", Started: time.Now().UTC(), Summary: "已从本机备份恢复"}
	defer func() {
		a.logOperation(e, err)
		a.mu.Lock()
		a.startCheckLocked(restoreCheck)
		a.mu.Unlock()
	}()
	a.archiveMu.Lock()
	defer a.archiveMu.Unlock()
	dir, err := removalDir()
	if err != nil {
		return err
	}
	file := filepath.Join(dir, id+".json")
	r, err := loadRemoval(file)
	if err != nil {
		return err
	}
	e.Target = activityName(r.Name)
	e.Scope = scopeName(r.Kind, r.Root)
	if r.RecordOnly {
		e.Title = "恢复安装记录"
	} else if r.Link != "" {
		e.Title = "恢复 Skill 链接"
	}
	if err = r.validate(a.home, scan); err != nil {
		return err
	}
	return r.restore(file)
}

func (r *removalArchive) restore(file string) (err error) {
	if r.RecordOnly {
		if _, e := os.Stat(filepath.Join(r.Path, "SKILL.md")); !errors.Is(e, fs.ErrNotExist) {
			return errors.New("原路径已有 Skill 或无法确认其状态，不能关联旧安装记录。")
		}
	}
	unlock, err := lockRemoval(r.Lock)
	if err != nil {
		return err
	}
	defer unlock()
	var before, after []byte
	if r.Lock != "" {
		before, err = os.ReadFile(r.Lock)
		if err != nil {
			return err
		}
		after, err = r.restoreEntry(before)
		if err != nil {
			return err
		}
	}
	if !r.RecordOnly {
		if _, e := os.Lstat(r.Path); !errors.Is(e, fs.ErrNotExist) {
			return errors.New("原位置已被占用，不会覆盖现有文件。")
		}
		if r.Link != "" {
			target, e := os.Readlink(file + ".link")
			if e != nil || target != r.Link {
				return errors.New("无法确认原链接，已停止恢复。")
			}
			if err = os.Rename(file+".link", r.Path); err != nil {
				return err
			}
			defer func() {
				if err != nil {
					_ = os.Rename(r.Path, file+".link")
				}
			}()
		} else {
			if _, ok := r.Files["SKILL.md"]; !ok {
				return errors.New("备份不完整。")
			}
			tmp, e := os.MkdirTemp(filepath.Dir(r.Path), ".skilldock-restore-")
			if e != nil {
				return e
			}
			defer os.RemoveAll(tmp)
			if err = r.unpack(tmp); err != nil {
				return err
			}
			if err = os.Rename(tmp, r.Path); err != nil {
				return err
			}
			defer func() {
				if err != nil {
					actual, e := captureRemoval(r.Path)
					if e != nil || !sameFiles(actual, r.Files) || os.Rename(r.Path, tmp) != nil {
						err = fmt.Errorf("%w。已保留恢复目录和备份", err)
					}
				}
			}()
		}
	}
	if err = swapRemovalLock(r.Lock, before, after); err != nil {
		return err
	}
	_ = os.Remove(file)
	return nil
}

func sameFiles(a, b map[string]archivedFile) bool {
	return maps.EqualFunc(a, b, func(x, y archivedFile) bool { return x.Mode == y.Mode && bytes.Equal(x.Data, y.Data) })
}

func (r *removalArchive) unpack(tmp string) error {
	root, err := os.OpenRoot(tmp)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, name := range slices.Sorted(maps.Keys(r.Files)) {
		local, err := filepath.Localize(name)
		if err != nil {
			return err
		}
		f := r.Files[name]
		if f.Mode.IsDir() {
			err = root.Mkdir(local, 0700)
		} else {
			err = writeNewFile(root, local, f.Data, f.Mode)
		}
		if err != nil {
			return err
		}
	}
	actual, err := captureRemoval(tmp)
	if err != nil || !sameFiles(actual, r.Files) {
		return errors.New("恢复文件校验失败，备份仍然保留。")
	}
	return nil
}
