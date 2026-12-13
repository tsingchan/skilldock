package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/tsingchan/skilldock/internal/watch"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

//go:embed scripts/menu-template.png
var menuTemplate []byte

func openDirectory(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/open", "-a", "Finder", "--", path).Run()
}

type desktopPlatform struct {
	notifier           *notifications.NotificationService
	startNotifications sync.Once
	notificationError  error
}

func desktopError(message string) {
	// Startup can fail before Wails has created a window. Pass text as an
	// argument, never as AppleScript code.
	script := `on run argv
	display alert "SkillDock" message (item 1 of argv) as critical
end run`
	_ = exec.Command("/usr/bin/osascript", "-e", script, "--", message).Run()
}

func runDesktop(controller *watch.Controller, prefs desktopPreferences, interval time.Duration, assets fs.FS) error {
	d := &Desktop{controller: controller, prefs: prefs}
	return d.run(interval, assets, application.Options{
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               "io.github.tsingchan.skilldock",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { d.reopenRequested.Store(true) },
		},
	})
}

func (d *Desktop) setupPlatform(app *application.App) {
	tray := app.SystemTray.New().SetTemplateIcon(menuTemplate)
	tray.SetTooltip("SkillDock " + version)
	menu := app.Menu.New()
	menu.Add("打开 SkillDock").OnClick(func(*application.Context) { go d.reveal() })
	menu.Add("检查更新").OnClick(func(*application.Context) {
		d.Check()
		go d.reveal()
	})
	menu.AddSeparator()
	menu.Add("退出").OnClick(func(*application.Context) { go d.requestExit() })
	tray.SetMenu(menu)
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		go d.reveal()
	})
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		d.trayReady.Store(true)
	})
}

func (d *Desktop) refreshPlatform() {}
func (d *Desktop) closePlatform()   {}
func (d *Desktop) exitPlatform()    { go application.Get().Quit() }
func (d *Desktop) foreground() bool { return d.window.IsFocused() }

func (d *Desktop) startNotifier() error {
	// A missing entitlement or a development launch outside a bundle must
	// not prevent local inventory and updates from working.
	p := &d.platform
	p.startNotifications.Do(func() {
		p.notifier = notifications.New()
		p.notificationError = p.notifier.ServiceStartup(context.Background(), application.ServiceOptions{})
		if p.notificationError != nil {
			return
		}
		p.notifier.OnNotificationResponse(func(result notifications.NotificationResult) {
			if result.Error != nil || result.Response.ActionIdentifier != notifications.DefaultActionIdentifier {
				return
			}
			id, ok := strings.CutPrefix(result.Response.ID, "skilldock-")
			if !ok {
				return
			}
			target := &Navigation{Updates: true}
			for _, row := range d.Snapshot().Skills {
				if row.ID == id {
					target = &Navigation{ID: id}
					break
				}
			}
			go d.navigateTo(target)
		})
	})
	return p.notificationError
}

func (d *Desktop) allowNotifications() error {
	if err := d.startNotifier(); err != nil {
		return errors.New("通知服务不可用，请从“应用程序”打开已签名的 SkillDock。")
	}
	enabled, err := d.platform.notifier.RequestNotificationAuthorization()
	if err != nil || !enabled {
		return errors.New("请在“系统设置 → 通知”里允许 SkillDock 发送通知。")
	}
	return nil
}

func (d *Desktop) sendReminder(title, body string, target *Navigation) bool {
	err := d.startNotifier()
	if err == nil {
		id := target.ID
		if target.Updates {
			id = "updates"
		}
		err = d.platform.notifier.SendNotification(notifications.NotificationOptions{
			ID: "skilldock-" + id, Title: title, Body: body, ThreadID: "skilldock-updates",
		})
	}
	if err != nil {
		application.Get().Event.Emit("skilldock:message", fmt.Sprintf("%s，请检查系统通知权限。", title))
	}
	// Avoid submitting a failed or declined notification every 300 ms.
	return true
}
