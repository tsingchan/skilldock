package main

import (
	_ "embed"
	"io/fs"
	"os"
	"sync/atomic"
	"time"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
	"github.com/tsingchan/skilldock/internal/watch"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

//go:generate go run github.com/akavel/rsrc@v0.10.2 -manifest skilldock.manifest -ico skilldock.ico -arch amd64 -o manifest_windows_amd64.syso

//go:embed skilldock.ico
var windowsIcons []byte

type desktopPlatform struct {
	trayWindow    atomic.Uintptr
	trayReset     atomic.Bool
	tray          desktopTray
	menuOpen      bool // Only accessed on the window thread, including nested menu dispatch.
	balloonTarget atomic.Pointer[Navigation]
}

const quitWindowMessage = 0x8000 + 0x4a

func openDirectory(path string) error {
	dir, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("explore"), dir, nil, nil, windows.SW_SHOWNORMAL)
}

func desktopError(message string) {
	win.HWND(0).MessageBox(message, "SkillDock", co.MB_ICONERROR)
}

func runDesktop(controller *watch.Controller, prefs desktopPreferences, interval time.Duration, assets fs.FS) error {
	release, reopenMessage, err := claimDesktop()
	if release == nil {
		return err
	}
	defer release()
	d := &Desktop{controller: controller, prefs: prefs}
	taskbarCreated, _ := win.RegisterWindowMessage("TaskbarCreated")
	return d.run(interval, assets, application.Options{
		Windows: application.WindowsOptions{WndClass: desktopWindowClass, WndProcInterceptor: func(hwnd uintptr, message uint32, wParam, lParam uintptr) (uintptr, bool) {
			if message == uint32(reopenMessage) {
				d.reopenRequested.Store(true)
				return 0, true
			}
			if message == uint32(co.WM_SHOWWINDOW) && wParam != 0 && d.platform.trayWindow.Load() == 0 {
				d.platform.trayWindow.CompareAndSwap(0, hwnd)
			}
			if hwnd != d.platform.trayWindow.Load() {
				return 0, false
			}
			if message == quitWindowMessage && d.quitting.Load() {
				if d.platform.menuOpen {
					_ = win.EndMenu()
				}
				// Dispatch on the window's own UI thread. The auxiliary Wails
				// dispatcher may have disappeared during an earlier close.
				application.Get().Quit()
				win.PostQuitMessage(0)
				return 0, true
			}
			if message == uint32(co.WM_CLOSE) && !d.quitting.Load() {
				if d.Info().KeepInTray && d.trayReady.Load() {
					win.HWND(hwnd).ShowWindow(co.SW_HIDE)
				} else {
					go d.requestExit()
				}
				return 0, true
			}
			if taskbarCreated != 0 && message == uint32(taskbarCreated) {
				d.trayReady.Store(false)
				d.platform.trayReset.Store(true)
				return 0, false
			}
			if message != trayMessage {
				return 0, false
			}
			d.onTrayMessage(win.HWND(hwnd), wParam, lParam)
			return 0, true
		}},
	})
}

func (d *Desktop) exitPlatform() {
	hwnd := win.HWND(d.platform.trayWindow.Load())
	if hwnd == 0 {
		hwnd = win.HWND(uintptr(d.window.NativeWindow()))
	}
	if tid, pid, err := hwnd.GetWindowThreadProcessId(); err == nil && tid != 0 && pid == uint32(os.Getpid()) {
		// A nested native loop can consume WM_QUIT while Wails destroys its
		// dispatcher. The dispatch window is then gone, but GetMessage still
		// runs. Signal the actual UI thread independently until it returns.
		go func() {
			timer := time.NewTicker(300 * time.Millisecond)
			defer timer.Stop()
			for {
				select {
				case <-d.loopDone:
					return
				case <-timer.C:
					if win.PostThreadMessage(tid, co.WM_QUIT, 0, 0) != nil {
						return
					}
				}
			}
		}()
	}
	if hwnd == 0 || hwnd.PostMessage(quitWindowMessage, 0, 0) != nil {
		go application.Get().Quit()
	}
}

// NOTIFYICON_VERSION_4 packs the icon ID in HIWORD(lParam) and the
// pointer position in wParam. Explorer can send both WM_RBUTTONUP and
// WM_CONTEXTMENU for one click. Only the latter opens a v4 menu.
// If NIM_SETVERSION failed, the legacy callback has the ID in wParam.
func trayEvent(wParam, lParam uintptr) uint16 {
	event, id := uint16(lParam), uint16(lParam>>16)
	if id != 0 {
		if id != trayIconID || event == uint16(co.WM_RBUTTONUP) {
			return 0
		}
	} else {
		if wParam != trayIconID {
			return 0
		}
		if event == uint16(co.WM_RBUTTONUP) {
			return uint16(co.WM_CONTEXTMENU)
		}
	}
	return event
}

func (d *Desktop) onTrayMessage(hwnd win.HWND, wParam, lParam uintptr) {
	if d.quitting.Load() {
		return
	}
	switch trayEvent(wParam, lParam) {
	case trayBalloonClick:
		go d.navigateTo(d.platform.balloonTarget.Load())
	case traySelect, trayKeySelect, uint16(co.WM_LBUTTONUP):
		go d.reveal()
	case uint16(co.WM_CONTEXTMENU):
		if d.platform.menuOpen {
			return
		}
		// Set this before SetForegroundWindow, which can re-enter WndProc.
		d.platform.menuOpen = true
		choice := trayMenu(hwnd)
		d.platform.menuOpen = false
		switch choice {
		case trayOpen:
			go d.reveal()
		case trayExit:
			// Mark quitting before returning to the message loop. Exit posts
			// the actual shutdown back to the window after this callback.
			d.requestExit()
		}
	}
}

func (d *Desktop) setupPlatform(_ *application.App) {}
func (d *Desktop) closePlatform()                   { d.platform.tray.dispose() }
func (d *Desktop) allowNotifications() error        { return nil }

func (d *Desktop) foreground() bool {
	// Windows may return NULL during activation or in a remote session.
	// Prefer the quieter card in a visible window when focus is unknown.
	active := w32.GetForegroundWindow()
	return active == 0 || uintptr(active) == d.platform.trayWindow.Load()
}

func (d *Desktop) sendReminder(title, body string, target *Navigation) bool {
	d.platform.balloonTarget.Store(target)
	return d.platform.tray.balloon(title, body)
}

func (d *Desktop) refreshPlatform() {
	handle := win.HWND(uintptr(d.window.NativeWindow()))
	if handle == 0 {
		return
	}
	tray := &d.platform.tray
	if tray.window != handle {
		application.InvokeSync(func() {
			acceptLegacyLaunches(handle, func() { d.reopenRequested.Store(true) })
		})
		tray.dispose()
		small, _ := w32.CreateSmallHIconFromImage(windowsIcons)
		large, _ := w32.CreateLargeHIconFromImage(windowsIcons)
		*tray = desktopTray{window: handle, icon: win.HICON(small), large: win.HICON(large)}
		if small != 0 {
			handle.SendMessage(co.WM_SETICON, 0, win.LPARAM(small))
		}
		if large != 0 {
			handle.SendMessage(co.WM_SETICON, 1, win.LPARAM(large))
		}
		d.platform.trayWindow.Store(uintptr(handle))
	}
	if d.platform.trayReset.Swap(false) {
		tray.active = false
	}
	d.trayReady.Store(tray.add())
}
