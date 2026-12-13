package watch

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// A purge is limited to the IDs explicitly shown in the confirmation. New
// archives created after a "clear all" preview are never swept into it.
type PurgePreview struct {
	Token     string `json:"token"`
	Count     int    `json:"count"`
	SizeBytes int64  `json:"sizeBytes"`
}
type purgeTarget struct {
	id     string
	digest [32]byte
	link   string
	item   ActivityItem
}
type purgeTicket struct {
	token   string
	expires time.Time
	targets []purgeTarget
}

func archiveDigest(file string) ([32]byte, error) {
	var digest [32]byte
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() {
		return digest, errors.New("备份位置发生变化，请重新打开已移除列表。")
	}
	f, err := os.Open(file)
	if err != nil {
		return digest, err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return digest, err
	}
	copy(digest[:], hash.Sum(nil))
	return digest, nil
}

func (a *Controller) PreviewPurge(ids []string) (PurgePreview, error) {
	a.archiveMu.Lock()
	defer a.archiveMu.Unlock()
	var p PurgePreview
	a.purge = purgeTicket{}
	if len(ids) == 0 || a.ctx.Err() != nil {
		return p, errors.New("请选择要清理的备份。")
	}
	list, err := a.RemovedSkills()
	if err != nil {
		return p, err
	}
	allowed := make(map[string]RemovedSkill, len(list))
	for _, item := range list {
		allowed[item.ID] = item
	}
	dir, err := removalDir()
	if err != nil {
		return p, err
	}
	var targets []purgeTarget
	for _, id := range ids {
		row, ok := allowed[id]
		if !ok || !validArchiveID(id) {
			return p, errors.New("备份列表已变化，请重新打开后再试。")
		}
		delete(allowed, id)
		digest, err := archiveDigest(filepath.Join(dir, id+".json"))
		if err != nil {
			return p, err
		}
		root := ""
		if row.Lock != "" {
			root = filepath.Dir(row.Lock)
		}
		targets = append(targets, purgeTarget{id, digest, row.Link, ActivityItem{Name: activityName(row.Name), Scope: scopeName(row.Kind, root)}})
		p.SizeBytes += row.SizeBytes
	}
	p.Count = len(targets)
	p.Token = rand.Text()
	a.purge = purgeTicket{p.Token, time.Now().Add(5 * time.Minute), targets}
	return p, nil
}

func (a *Controller) ConfirmPurge(token string) error {
	a.archiveMu.Lock()
	defer a.archiveMu.Unlock()
	t := a.purge
	a.purge = purgeTicket{}
	if token == "" || t.token != token || time.Now().After(t.expires) || a.ctx.Err() != nil {
		return errors.New("删除确认已失效，请重新选择备份。")
	}
	dir, err := removalDir()
	if err != nil {
		return err
	}
	count, err := purgeFiles(dir, t.targets)
	e := Activity{Title: "彻底删除备份", Summary: fmt.Sprintf("已清理 %d 份本机备份", count)}
	for i, target := range t.targets {
		item := target.item
		if i < count {
			item.State = "已清理"
		} else {
			item.State = "未完成"
			item.Attention = true
		}
		e.Items = append(e.Items, item)
	}
	if len(e.Items) == 1 {
		e.Target = e.Items[0].Name
		e.Scope = e.Items[0].Scope
	}
	if err != nil {
		e.Result = "failed"
		e.Summary += fmt.Sprintf(" · %d 份未完成", len(t.targets)-count)
	}
	a.record(e)
	return err
}

func purgeFiles(dir string, targets []purgeTarget) (int, error) {
	// Check every entry before removing anything. Never follow archived links.
	for _, item := range targets {
		file := filepath.Join(dir, item.id+".json")
		sum, err := archiveDigest(file)
		if err != nil || sum != item.digest {
			return 0, errors.New("备份内容已变化，已停止清理。")
		}
		if item.link != "" {
			dest, err := os.Readlink(file + ".link")
			if err != nil || dest != item.link {
				return 0, errors.New("备份中的目录链接已变化，已停止清理。")
			}
		}
	}
	for index, item := range targets {
		file := filepath.Join(dir, item.id+".json")
		if item.link != "" {
			if err := os.Remove(file + ".link"); err != nil {
				return index, fmt.Errorf("已清理 %d 份，无法移除备份链接：%w", index, err)
			}
		}
		if err := os.Remove(file); err != nil {
			return index, fmt.Errorf("已清理 %d 份，部分备份未能清理：%w", index, err)
		}
	}
	return len(targets), nil
}

func (a *Controller) KeepRemoved(id string) error {
	a.archiveMu.Lock()
	defer a.archiveMu.Unlock()
	if !validArchiveID(id) || a.ctx.Err() != nil {
		return errors.New("无效的备份。")
	}
	dir, err := removalDir()
	if err != nil {
		return err
	}
	file := filepath.Join(dir, id+".json")
	r, err := loadRemoval(file)
	if err != nil {
		return err
	}
	if r.ExpiresAt == "" {
		return nil
	}
	r.ExpiresAt = ""
	err = r.save(file)
	a.logOperation(Activity{Title: "调整备份期限", Target: activityName(r.Name), Scope: scopeName(r.Kind, r.Root), Summary: "改为长期保留"}, err)
	return err
}

// Local maintenance is independent of remote Git checks. Never infer a
// deadline from file timestamps: pre-0.9 backups have no expiry.
func (a *Controller) RunArchiveCleanup() {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		a.expireRemoved(time.Now())
		select {
		case <-a.ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (a *Controller) expireRemoved(now time.Time) {
	a.archiveMu.Lock()
	defer a.archiveMu.Unlock()
	rows, err := a.RemovedSkills()
	if err != nil {
		return
	}
	dir, err := removalDir()
	if err != nil {
		return
	}
	for _, row := range rows {
		if a.ctx.Err() != nil {
			return
		}
		if row.ExpiresAt == "" || !validArchiveID(row.ID) {
			continue
		}
		deadline, err := time.Parse(time.RFC3339, row.ExpiresAt)
		if err != nil || now.Before(deadline) || !deadline.After(row.RemovedAt) {
			continue
		}
		file := filepath.Join(dir, row.ID+".json")
		digest, err := archiveDigest(file)
		if err != nil {
			continue
		}
		// A truncated or modified archive must never be auto-deleted on the
		// strength of the metadata header alone.
		r, err := loadRemoval(file)
		if err != nil || r.ExpiresAt != row.ExpiresAt || r.Link != row.Link {
			continue
		}
		_, err = purgeFiles(dir, []purgeTarget{{id: row.ID, digest: digest, link: r.Link}})
		a.logOperation(Activity{Kind: "system", Title: "清理到期备份", Target: activityName(r.Name), Scope: scopeName(r.Kind, r.Root), Summary: "已自动清理 1 份本机备份"}, err)
	}
}
