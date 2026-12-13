package watch

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// This is a local activity journal, not the CLI's raw transcript. Only the
// fields below can cross the persistence boundary.
type ActivityItem struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Scope     string `json:"scope,omitempty"`
	State     string `json:"state,omitempty"`
	Change    string `json:"change,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	Files     int    `json:"files,omitempty"`
	Protected int    `json:"protected,omitempty"`
	Attention bool   `json:"attention,omitempty"`
	Absent    bool   `json:"absent,omitempty"`
}

type Activity struct {
	ID      string         `json:"id"`
	At      time.Time      `json:"at"`
	Started time.Time      `json:"started"`
	Kind    string         `json:"kind"`
	Title   string         `json:"title"`
	Target  string         `json:"target,omitempty"`
	Scope   string         `json:"scope,omitempty"`
	Result  string         `json:"result"`
	Summary string         `json:"summary"`
	Items   []ActivityItem `json:"items,omitempty"`
	Notes   []string       `json:"notes,omitempty"`
	First   bool           `json:"first,omitempty"`
}

type ActivityHistory struct {
	Entries []Activity `json:"entries"`
	Warning string     `json:"warning,omitempty"`
	More    bool       `json:"more"`
}

const historySegmentSize = 4 << 20
const historyLimit = 1000

type activityLog struct {
	mu          sync.Mutex
	file        string
	version     atomic.Uint64
	writeFailed bool
	initialized bool
	previous    []ActivityItem
}

func (a *Controller) EnableActivityHistory() {
	base, err := os.UserConfigDir()
	if runtime.GOOS == "windows" {
		base, err = os.UserCacheDir()
	}
	a.history = &activityLog{}
	if err == nil {
		a.history.file = filepath.Join(AppDataDir(base), "history", "events.jsonl")
	}
}

func (a *Controller) History() ActivityHistory {
	if a.history == nil {
		return ActivityHistory{Entries: []Activity{}}
	}
	h := a.history
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.readLocked(false)
}

// Read most recent first. An incomplete final line after an interrupted
// write must not make earlier, intact events unreadable.
func (h *activityLog) readLocked(lastCheckOnly bool) ActivityHistory {
	result := ActivityHistory{Entries: []Activity{}}
	if h.file == "" || h.writeFailed {
		result.Warning = "部分活动记录未能保存，请检查本机存储空间和目录权限。"
	}
	if h.file == "" {
		return result
	}
	for _, file := range []string{h.file, h.file + ".previous"} {
		info, err := os.Lstat(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() > 2*historySegmentSize {
			result.Warning = "部分活动记录无法读取。"
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			result.Warning = "部分活动记录无法读取。"
			continue
		}
		for len(raw) > 0 {
			raw = bytes.TrimRight(raw, "\r\n")
			if len(raw) == 0 {
				break
			}
			if len(result.Entries) == historyLimit {
				result.More = true
				return result
			}
			i := bytes.LastIndexByte(raw, '\n')
			line := raw[i+1:]
			raw = raw[:max(i, 0)]
			var e Activity
			if json.Unmarshal(line, &e) != nil || e.ID == "" || e.At.IsZero() {
				result.Warning = "有不完整的记录，已略过。"
				continue
			}
			if lastCheckOnly && e.Kind != "check" {
				continue
			}
			result.Entries = append(result.Entries, e)
			if lastCheckOnly {
				return result
			}
		}
	}
	return result
}

func (h *activityLog) appendLocked(e Activity) error {
	if h.file == "" {
		return errors.New("activity directory unavailable")
	}
	if err := os.MkdirAll(filepath.Dir(h.file), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if len(data)+2 > historySegmentSize {
		return errors.New("activity exceeds segment limit")
	}
	st, err := os.Lstat(h.file)
	if err == nil {
		if !st.Mode().IsRegular() {
			return errors.New("invalid activity file")
		}
		if st.Size()+int64(len(data))+2 > historySegmentSize {
			if err = os.Rename(h.file, h.file+".previous"); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(h.file, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	// Leave a torn final record on its own line after an interrupted write.
	if info, statErr := f.Stat(); statErr == nil && info.Size() > 0 {
		var last [1]byte
		if _, readErr := f.ReadAt(last[:], info.Size()-1); readErr != nil || last[0] != '\n' {
			data = append([]byte{'\n'}, data...)
		}
	}
	_, err = f.Write(append(data, '\n'))
	return errors.Join(err, f.Close())
}

func (a *Controller) record(e Activity) {
	h := a.history
	if h == nil {
		return
	}
	h.mu.Lock()
	if e.Kind == "check" {
		if !h.initialized {
			prev := h.readLocked(true)
			if len(prev.Entries) > 0 {
				h.previous = prev.Entries[0].Items
				h.initialized = true
			}
		}
		e.First = !h.initialized
		if h.initialized {
			e.compare(h.previous)
		}
		slices.SortStableFunc(e.Items, func(x, y ActivityItem) int { return itemRank(x) - itemRank(y) })
		h.previous = e.Items
		h.initialized = true
	}
	e.ID = rand.Text()
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	if e.Started.IsZero() {
		e.Started = e.At
	}
	if e.Kind == "" {
		e.Kind = "user"
	}
	if e.Result == "" {
		e.Result = "success"
	}
	if h.appendLocked(e) != nil {
		h.writeFailed = true
	}
	h.version.Add(1)
	h.mu.Unlock()
	a.signalChange()
}

// Inventory changes are observations. A path can disappear because the
// selected scopes changed, so never attribute a deletion to the user here.
func (e *Activity) compare(prior []ActivityItem) {
	before := make(map[string]ActivityItem, len(prior))
	for _, item := range prior {
		if !item.Absent {
			before[item.ID] = item
		}
	}
	added, gone := 0, 0
	for i := range e.Items {
		item := &e.Items[i]
		old, ok := before[item.ID]
		switch {
		case !ok:
			item.Change = "新发现"
			added++
		case old.State != item.State:
			item.Change = "此前" + old.State
		case old.From != "" && item.From != "" && old.From != item.From:
			item.Change = "安装版本变化"
		case old.To != "" && item.To != "" && old.To != item.To:
			item.Change = "上游版本变化"
		}
		delete(before, item.ID)
	}
	for _, old := range prior {
		if _, missing := before[old.ID]; !missing {
			continue
		}
		e.Items = append(e.Items, ActivityItem{ID: old.ID, Name: old.Name, Scope: old.Scope, Absent: true, State: "未再发现", Change: "此前" + old.State})
		gone++
	}
	if added > 0 {
		e.Summary += " · 新发现 " + countText(added)
	}
	if gone > 0 {
		e.Summary += " · 未再发现 " + countText(gone)
	}
}

func itemRank(i ActivityItem) int {
	switch {
	case i.State == "有更新":
		return 0
	case i.Attention:
		return 1
	case i.Change != "":
		return 2
	default:
		return 3
	}
}
