package main

import (
	"syscall"
	"unsafe"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
	"github.com/rodrigocfd/windigo/wstr"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

const (
	trayAdd          = 0
	trayModify       = 1
	trayDelete       = 2
	traySetVersion   = 4
	trayIconFlag     = 2
	trayTipFlag      = 4
	trayInfoFlag     = 0x10
	trayShowTipFlag  = 0x80
	trayMessage      = 0x8000 + 0x49
	trayMessageFlag  = 1
	trayIconID       = 1
	traySelect       = 0x400
	trayKeySelect    = 0x401
	trayBalloonClick = 0x405
	trayOpen         = 1
	trayExit         = 2
)

var shellNotifyIcon = syscall.NewLazyDLL("shell32.dll").NewProc("Shell_NotifyIconW")
var appendMenu = syscall.NewLazyDLL("user32.dll").NewProc("AppendMenuW")

type trayData struct {
	size                uint32
	window              win.HWND
	id, flags, callback uint32
	icon                win.HICON
	tip                 [128]uint16
	state, stateMask    uint32
	info                [256]uint16
	timeoutOrVersion    uint32
	infoTitle           [64]uint16
	infoFlags           uint32
	guid                [16]byte
	balloonIcon         win.HICON
}

type desktopTray struct {
	window win.HWND
	icon   win.HICON
	large  win.HICON
	active bool
}

func (t *desktopTray) data() trayData {
	return trayData{size: uint32(unsafe.Sizeof(trayData{})), window: t.window, id: trayIconID}
}

func trayCall(action uintptr, data *trayData) bool {
	ok, _, _ := shellNotifyIcon.Call(action, uintptr(unsafe.Pointer(data)))
	return ok != 0
}

func (t *desktopTray) add() bool {
	if t.active {
		return true
	}
	data := t.data()
	data.flags = trayIconFlag | trayTipFlag | trayShowTipFlag | trayMessageFlag
	data.callback = trayMessage
	data.icon = t.icon
	wstr.EncodeToBuf(data.tip[:], "SkillDock v"+version)
	t.active = trayCall(trayAdd, &data)
	if t.active {
		data.timeoutOrVersion = 4
		trayCall(traySetVersion, &data)
	}
	return t.active
}

func trayMenu(owner win.HWND) int {
	menu, err := win.CreatePopupMenu()
	if err != nil {
		return 0
	}
	defer menu.DestroyMenu()
	open, _ := syscall.UTF16PtrFromString("打开 SkillDock")
	exit, _ := syscall.UTF16PtrFromString("退出")
	appendMenu.Call(uintptr(menu), 0, trayOpen, uintptr(unsafe.Pointer(open)))
	appendMenu.Call(uintptr(menu), 0, trayExit, uintptr(unsafe.Pointer(exit)))
	position, _ := win.GetCursorPos()
	owner.SetForegroundWindow()
	choice, _ := menu.TrackPopupMenu(co.TPM_RETURNCMD|co.TPM_NONOTIFY|co.TPM_RIGHTBUTTON, int(position.X), int(position.Y), owner)
	owner.PostMessage(co.WM_NULL, 0, 0)
	return choice
}
func (t *desktopTray) remove() {
	if t.active {
		data := t.data()
		trayCall(trayDelete, &data)
		t.active = false
	}
}

func (t *desktopTray) dispose() {
	t.remove()
	if t.icon != 0 {
		w32.DestroyIcon(w32.HICON(t.icon))
	}
	if t.large != 0 {
		w32.DestroyIcon(w32.HICON(t.large))
	}
}

func (t *desktopTray) balloon(title, body string) bool {
	if !t.add() {
		return false
	}
	data := t.data()
	data.flags = trayInfoFlag
	if t.large != 0 {
		data.infoFlags = 4 | 0x20 | 0x80 // NIIF_USER, LARGE_ICON, RESPECT_QUIET_TIME
		data.balloonIcon = t.large
	} else {
		data.infoFlags = 1 | 0x80
	}
	wstr.EncodeToBuf(data.infoTitle[:], title)
	wstr.EncodeToBuf(data.info[:], body)
	if !trayCall(trayModify, &data) {
		t.active = false
		return false
	}
	return true
}
