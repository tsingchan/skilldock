package watch

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type RepairPreview struct {
	Token         string   `json:"token"`
	Lock          string   `json:"lock"`
	Files         []string `json:"files"`
	Commit        string   `json:"commit"`
	OutsideSparse bool     `json:"outsideSparse"`
}

type repairTicket struct {
	id, token            string
	undo                 bool
	checked              time.Time
	lockHash, recordHash [32]byte
}

func (s Skill) canRepair() bool {
	return s.Status == "repair" && s.Missing && s.UpdateBlocked == "" && s.plan != nil &&
		len(s.plan.before) == 0 && shaPattern.MatchString(s.plan.commit) && skillNamePattern.MatchString(s.Name) && filepath.IsLocal(s.Name)
}

// Never follow a directory link to populate (or undo) a different installation.
func repairTarget(s Skill, undo bool) (int, error) {
	if !s.Managed || !skillNamePattern.MatchString(s.Name) || !filepath.IsLocal(s.Name) ||
		s.installedDir() != filepath.Join(s.Root, ".agents", "skills", s.Name) {
		return 0, errors.New("无法确定安装范围。")
	}
	dir := s.Root
	for i, name := range []string{".agents", "skills", s.Name} {
		dir = filepath.Join(dir, name)
		info, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) && !undo {
			return 3 - i, nil
		}
		if err != nil || !info.IsDir() || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return 0, errors.New("安装目录缺失、不可读或指向其他位置，已停止操作。")
		}
	}
	if !undo {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			return 0, errors.New("目录中已有文件或子目录。为保护本机内容，已暂停补装，请重新检查。")
		}
	}
	return 0, nil
}

func outsideSparse(ctx context.Context, s Skill) bool {
	if s.Global {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	config, err := runGit(ctx, s.Root, 32, "config", "--bool", "core.sparseCheckout")
	if err != nil || strings.TrimSpace(string(config)) != "true" {
		return false
	}
	prefix, err := runGit(ctx, s.Root, 4096, "rev-parse", "--show-prefix")
	if err != nil {
		return false
	}
	path := strings.TrimRight(string(prefix), "\r\n") + ".agents/skills/" + s.Name + "/SKILL.md"
	cmd := gitCommand(ctx, s.Root, "sparse-checkout", "check-rules", "-z")
	cmd.Stdin = strings.NewReader(path + "\x00")
	match, err := cmd.Output()
	return err == nil && len(match) == 0
}

func readRepairLock(s Skill) ([]byte, error) {
	info, err := os.Lstat(s.LockPath)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("无法确认安装记录路径。")
	}
	data, err := os.ReadFile(s.LockPath)
	if err != nil {
		return nil, err
	}
	var lock lockFile
	if json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &lock) != nil || lock.Skills[s.Name] != s.entry {
		return nil, errors.New("安装记录已变化，请重新检查。")
	}
	if s.Global && lock.Version != 3 || !s.Global && lock.Version != 1 && lock.Version != 2 {
		return nil, errors.New("当前安装记录版本不支持安全补装。")
	}
	return data, nil
}

func (a *Controller) PreviewRepair(id string, undo bool) (RepairPreview, error) {
	var p RepairPreview
	a.mu.Lock()
	s, ok := a.findLocked(id)
	checked, busy := a.state.Checked, a.state.Running == "update"
	a.mu.Unlock()
	if !ok || busy || (!undo && !s.canRepair()) || (undo && !s.HasRepair) {
		return p, errors.New("这条记录暂时无法操作，请刷新清单。")
	}
	if _, err := repairTarget(s, undo); err != nil {
		return p, err
	}
	lock, err := readRepairLock(s)
	if err != nil {
		return p, err
	}
	t := repairTicket{id: id, undo: undo, token: rand.Text(), checked: checked, lockHash: sha256.Sum256(lock)}
	p.Lock = s.LockPath
	if undo {
		record, hash, err := checkedRepair(s, lock)
		if err != nil {
			return p, err
		}
		t.recordHash = hash
		p.Files = slices.Sorted(maps.Keys(record.Files))
		p.Commit = record.Commit
	} else {
		if _, err := repairFile(s); err != nil {
			return p, err
		}
		if _, ok := s.plan.after["SKILL.md"]; !ok {
			return p, errors.New("上游缺少入口文件，无法补装。")
		}
		p.Commit = s.plan.commit
		p.Files = slices.Sorted(maps.Keys(s.plan.after))
		p.OutsideSparse = outsideSparse(a.ctx, s)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Checked != checked || a.state.Running == "update" {
		return RepairPreview{}, errors.New("检查结果已刷新，请重新预览。")
	}
	a.repair = t
	p.Token = t.token
	return p, nil
}

// The generic update endpoint rejects missing installs. A confirmation here
// consumes one preview and is bound to its scope, operation and check result.
func (a *Controller) ConfirmRepair(id, token string, undo bool) (outcome UpdateResult) {
	started := time.Now()
	title := "补装 Skill"
	if undo {
		title = "撤销补装"
	}
	a.mu.Lock()
	s, ok := a.findLocked(id)
	t := a.repair
	if !ok || a.ctx.Err() != nil || a.state.Running != "" || t.id != id || token == "" || token != t.token ||
		undo != t.undo || a.state.Checked != t.checked || (!undo && !s.canRepair()) || undo && !s.HasRepair {
		a.mu.Unlock()
		outcome = UpdateResult{Error: "预览已失效或正在检查，请稍后重新预览。"}
		if ok {
			a.logInstall(title, s, started, outcome)
		}
		return outcome
	}
	a.repair = repairTicket{}
	a.state.Running = "update"
	a.signalChange()
	a.mu.Unlock()
	defer func() {
		a.logInstall(title, s, started, outcome)
		a.mu.Lock()
		a.startCheckLocked(repairCheck)
		a.mu.Unlock()
	}()
	lock, err := readRepairLock(s)
	if err != nil || sha256.Sum256(lock) != t.lockHash {
		return UpdateResult{Error: "安装记录已发生变化，请重新预览。"}
	}
	if undo {
		rec, hash, err := checkedRepair(s, lock)
		if err != nil {
			return UpdateResult{Error: err.Error()}
		}
		if hash != t.recordHash {
			return UpdateResult{Error: "撤销记录已变化，请重新预览。"}
		}
		return undoRepair(s, lock, rec)
	}
	s.repairLock = t.lockHash
	return applyUpdate(s)
}
