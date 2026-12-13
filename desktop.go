//go:build windows || darwin

package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tsingchan/skilldock/internal/watch"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed frontend/public/assets/skilldock.png
var desktopIcon []byte

type Desktop struct {
	controller        *watch.Controller
	window            *application.WebviewWindow
	prefs             desktopPreferences
	mu                sync.Mutex
	platform          desktopPlatform
	trayReady         atomic.Bool
	shown             atomic.Bool
	reopenRequested   atomic.Bool
	quitting          atomic.Bool
	loopDone          chan struct{}
	pendingNavigation *Navigation
	interval          time.Duration
	scheduleChanged   chan struct{}
	reminder          *Reminder
}

type Navigation struct {
	ID      string `json:"id,omitempty"`
	Updates bool   `json:"updates"`
}

func (d *Desktop) TakeNavigation() *Navigation {
	d.mu.Lock()
	defer d.mu.Unlock()
	target := d.pendingNavigation
	d.pendingNavigation = nil
	return target
}

func (d *Desktop) Snapshot() watch.Dashboard          { return d.controller.Snapshot() }
func (d *Desktop) History() watch.ActivityHistory     { return d.controller.History() }
func (d *Desktop) Check() bool                        { return d.controller.StartCheck() }
func (d *Desktop) Latest(id string) *watch.CommitInfo { return d.controller.Latest(id) }
func (d *Desktop) Preview(ctx context.Context, id string) (watch.Difference, error) {
	return d.controller.Preview(ctx, id)
}
func (d *Desktop) UpdateConfirmed(id string, protected []string, key string) watch.UpdateResult {
	return d.controller.UpdateConfirmed(id, protected, key)
}
func (d *Desktop) PreviewRemoval(id string) (watch.RemovalPreview, error) {
	return d.controller.PreviewRemoval(id)
}
func (d *Desktop) PreparePermanentRemoval(id, token string) (string, error) {
	return d.controller.PreparePermanentRemoval(id, token)
}
func (d *Desktop) ConfirmRemoval(id, token, retention string) error {
	return d.controller.ConfirmRemoval(id, token, retention)
}
func (d *Desktop) KeepRemoved(id string) error                  { return d.controller.KeepRemoved(id) }
func (d *Desktop) RemovedSkills() ([]watch.RemovedSkill, error) { return d.controller.RemovedSkills() }
func (d *Desktop) RestoreRemoved(id string) error               { return d.controller.RestoreRemoved(id) }
func (d *Desktop) PreviewPurge(ids []string) (watch.PurgePreview, error) {
	return d.controller.PreviewPurge(ids)
}
func (d *Desktop) ConfirmPurge(token string) error { return d.controller.ConfirmPurge(token) }

func (d *Desktop) PreviewRepair(id string, undo bool) (watch.RepairPreview, error) {
	return d.controller.PreviewRepair(id, undo)
}

func (d *Desktop) ConfirmRepair(id, token string, undo bool) watch.UpdateResult {
	return d.controller.ConfirmRepair(id, token, undo)
}

func (d *Desktop) ChangeScan(action, path string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.controller.ChangeScan(action, path, d.saveScan)
}

func (d *Desktop) PreviewScanRemoval(action, path string) (watch.ScanImpact, error) {
	return d.controller.PreviewScanRemoval(action, path)
}

func (d *Desktop) ConfirmScanRemoval(token string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.controller.ConfirmScanRemoval(token, d.saveScan)
}

func (d *Desktop) UndoScanRemoval(token string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.controller.UndoScanRemoval(token, d.saveScan)
}

func (d *Desktop) AgentCatalog() []watch.Agent { return watch.AgentCatalog() }

func (d *Desktop) SetAgents(ids []string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.controller.SetAgents(ids, d.saveScan)
}

func (d *Desktop) saveScan(scan watch.ScanSettings) error {
	prefs := d.prefs
	prefs.AgentIDs = scan.AgentIDs
	prefs.Roots, prefs.ExcludedProjects = scan.Roots, scan.ExcludedProjects
	if err := saveDesktopPreferences(prefs); err != nil {
		return err
	}
	d.prefs = prefs
	return nil
}

func (d *Desktop) ChooseRoot() (string, error) {
	return application.Get().Dialog.OpenFile().SetTitle("选择项目或工作区目录").
		AttachToWindow(d.window).CanChooseFiles(false).CanChooseDirectories(true).PromptForSingleSelection()
}

func (d *Desktop) NotifyEnabled() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.prefs.Notify
}

func (d *Desktop) Info() AppInfo {
	d.mu.Lock()
	defer d.mu.Unlock()
	return AppInfo{Version: version, Platform: runtime.GOOS, KeepInTray: d.prefs.KeepInTray, IntervalSeconds: int64(d.interval / time.Second)}
}

func (d *Desktop) SetInterval(minutes int) (err error) {
	if !supportedInterval(minutes) {
		return errors.New("不支持该检查间隔。")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if time.Duration(minutes)*time.Minute != d.interval {
		label := fmt.Sprintf("每 %d 分钟", minutes)
		if minutes == 0 {
			label = "仅启动时和手动"
		}
		defer func() { d.controller.RecordSetting("自动检查更新", label, err) }()
	}
	prefs := d.prefs
	prefs.IntervalMinutes = &minutes
	if err := saveDesktopPreferences(prefs); err != nil {
		return err
	}
	d.prefs = prefs
	d.interval = time.Duration(minutes) * time.Minute
	select {
	case d.scheduleChanged <- struct{}{}:
	default:
	}
	return nil
}

func (d *Desktop) SetKeepInTray(enabled bool) (err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if enabled != d.prefs.KeepInTray {
		defer func() { d.controller.RecordSetting("关闭后驻留", switchLabel(enabled), err) }()
	}
	prefs := d.prefs
	prefs.KeepInTray = enabled
	if err := saveDesktopPreferences(prefs); err != nil {
		return err
	}
	d.prefs = prefs
	return nil
}

func switchLabel(enabled bool) string {
	if enabled {
		return "已开启"
	}
	return "已关闭"
}

func (d *Desktop) SetNotify(enabled bool) (err error) {
	if enabled != d.NotifyEnabled() {
		defer func() { d.controller.RecordSetting("桌面提醒", switchLabel(enabled), err) }()
	}
	if enabled {
		if err := d.allowNotifications(); err != nil {
			return err
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	prefs := d.prefs
	prefs.Notify = enabled
	if err := saveDesktopPreferences(prefs); err != nil {
		return err
	}
	d.prefs = prefs
	return nil
}

func (d *Desktop) OpenRepository(id string) error {
	link, err := d.controller.RepositoryURL(id)
	if err != nil {
		return err
	}
	return application.Get().Browser.OpenURL(link)
}

func (d *Desktop) OpenSkillDirectory(id string) error {
	path, err := d.controller.LocalDirectory(id)
	if err != nil {
		return err
	}
	if err = openDirectory(path); err != nil {
		return errors.New("无法打开此目录，请检查文件访问权限。")
	}
	return nil
}

func (d *Desktop) Tools() []watch.ToolStatus { return watch.CheckTools() }

func (d *Desktop) run(interval time.Duration, assets fs.FS, options application.Options) error {
	d.interval = interval
	d.scheduleChanged = make(chan struct{}, 1)
	options.Name = "SkillDock"
	options.Icon = desktopIcon
	options.Services = []application.Service{application.NewService(d)}
	options.Assets = application.AssetOptions{Handler: application.BundledAssetFileServer(assets)}
	options.ShouldQuit = func() bool {
		if !d.controller.BeginShutdown() {
			application.Get().Event.Emit("skilldock:message", "正在更新 Skill，请等更新完成后再退出。")
			return false
		}
		return true
	}
	app := application.New(options)
	d.window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "SkillDock", Name: "main", Width: 1240, Height: 850, MinWidth: 850, MinHeight: 580,
		BackgroundColour: application.NewRGB(246, 247, 243), URL: "/",
	})
	d.window.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		d.shown.Store(true)
	})
	d.window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if d.quitting.Load() {
			return
		}
		if d.Info().KeepInTray && d.trayReady.Load() {
			event.Cancel()
			go d.window.Hide()
			return
		}
		if !d.controller.BeginShutdown() {
			event.Cancel()
			app.Event.Emit("skilldock:message", "正在更新 Skill，请等更新完成后再退出。")
		}
	})
	d.setupPlatform(app)
	d.loopDone = make(chan struct{})
	finished := make(chan struct{})
	go d.observe(app, d.loopDone, finished)
	err := app.Run()
	close(d.loopDone)
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		// The event dispatcher may already have stopped with the native loop.
	}
	d.controller.WaitForChecks()
	return err
}

func (d *Desktop) reveal() {
	if d.window == nil || d.quitting.Load() {
		return
	}
	if runtime.GOOS == "darwin" {
		application.Get().Show()
	}
	d.window.Show()
	if d.window.IsMinimised() {
		d.window.UnMinimise()
	}
	d.window.Focus()
}

func (d *Desktop) navigateTo(target *Navigation) {
	d.mu.Lock()
	d.pendingNavigation = target
	d.mu.Unlock()
	d.reveal()
	application.Get().Event.Emit("skilldock:navigate")
}

func (d *Desktop) requestExit() {
	if err := d.Exit(); err != nil {
		d.reveal()
		application.Get().Event.Emit("skilldock:message", err.Error())
	}
}

func (d *Desktop) Exit() error {
	if !d.controller.BeginShutdown() {
		return errors.New("正在更新 Skill，请等更新完成后再退出。")
	}
	if d.quitting.CompareAndSwap(false, true) {
		d.exitPlatform()
	}
	return nil
}

func (d *Desktop) observe(app *application.App, done <-chan struct{}, finished chan<- struct{}) {
	defer close(finished)
	defer d.closePlatform()
	// The UI and tray report state changes by events. This heartbeat only
	// checks for platform readiness, Explorer restarts and reopen requests.
	platform := time.NewTicker(500 * time.Millisecond)
	defer platform.Stop()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	reschedule := func() {
		timer.Stop()
		d.mu.Lock()
		delay := d.interval
		d.mu.Unlock()
		if delay > 0 {
			timer.Reset(delay)
		}
	}
	timer.Stop()
	go d.controller.RunArchiveCleanup()
	d.controller.StartLaunchCheck()
	delivered := map[string]bool{}
	var checked time.Time
	retry := false
	for {
		select {
		case <-done:
			return
		case <-d.scheduleChanged:
			reschedule()
			continue
		case <-timer.C:
			d.controller.StartScheduledCheck()
			continue
		case <-platform.C:
			d.refreshPlatform()
			if !d.shown.Load() && d.window.IsVisible() {
				d.shown.Store(true)
			}
			if d.reopenRequested.Load() && d.trayReady.Load() {
				d.reopenRequested.Store(false)
				go d.reveal()
			}
			if !retry || !d.trayReady.Load() {
				continue
			}
		case <-d.controller.Changes():
			app.Event.Emit("skilldock:state")
		}
		state := d.Snapshot()
		if state.Running != "" || state.Checked.IsZero() {
			continue
		}
		if checked != state.Checked {
			checked = state.Checked
			reschedule()
		}
		// A fast initial check can finish before the WebView first appears.
		// Wait for the first show before choosing between the card and the OS.
		retry = !d.trayReady.Load() || !d.shown.Load()
		if retry {
			continue
		}
		next, reminder := pendingUpdates(state.Skills, delivered)
		delivered = next
		if reminder == nil || !d.NotifyEnabled() || d.quitting.Load() {
			continue
		}
		if d.window.IsVisible() && !d.window.IsMinimised() && d.foreground() {
			d.mu.Lock()
			d.reminder = reminder
			d.mu.Unlock()
			app.Event.Emit("skilldock:reminder")
		} else {
			action := "点击查看更新详情"
			if reminder.Target.Updates {
				action = "点击查看待更新清单"
			}
			d.sendReminder(reminder.Title, reminder.Body+"\n"+action, &reminder.Target)
		}
	}
}

type Reminder struct {
	Title  string     `json:"title"`
	Body   string     `json:"body"`
	Target Navigation `json:"target"`
}

func (d *Desktop) TakeReminder() *Reminder {
	d.mu.Lock()
	defer d.mu.Unlock()
	result := d.reminder
	d.reminder = nil
	return result
}

func pendingUpdates(rows []watch.Skill, delivered map[string]bool) (map[string]bool, *Reminder) {
	next := map[string]bool{}
	var fresh []watch.Skill
	for _, row := range rows {
		if row.Status != "update" || row.UpdateBlocked != "" || row.Missing {
			continue
		}
		key := row.ID
		if row.Latest != nil && row.Latest.Precise {
			key += ":" + row.Latest.Hash
		}
		next[key] = true
		if !delivered[key] {
			fresh = append(fresh, row)
		}
	}
	if len(fresh) == 0 {
		return next, nil
	}
	if len(fresh) == 1 {
		row := fresh[0]
		scope := "项目级"
		if row.Global {
			scope = "用户共享"
		}
		body := scope + " · 可查看本次文件变更"
		if len(row.ProtectedFiles) > 0 {
			body = scope + " · 更新前会备份本机文件"
		}
		return next, &Reminder{Title: row.Name + " 有更新", Body: body, Target: Navigation{ID: row.ID}}
	}
	var names []string
	counts := map[string]int{}
	for _, row := range fresh {
		if counts[row.Name] == 0 && len(names) < 3 {
			names = append(names, row.Name)
		}
		counts[row.Name]++
	}
	for i, name := range names {
		if counts[name] > 1 {
			names[i] = fmt.Sprintf("%s（%d 份安装）", name, counts[name])
		}
	}
	body := strings.Join(names, "、")
	if len(counts) > len(names) {
		body += " 等"
	}
	return next, &Reminder{Title: fmt.Sprintf("有 %d 项 Skill 更新", len(fresh)), Body: body, Target: Navigation{Updates: true}}
}
