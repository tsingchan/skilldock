package main

import (
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

const desktopPrefix = "SkillDock.Desktop."
const desktopWindowClass = desktopPrefix + "SingleInstance"

const legacyPrefix = "SkillWatch.Desktop."
const legacyTitle = "Skill Watch"

var legacyReleases = []string{"SingleInstance", "0.8.1", "0.8.0", "0.7.0", "0.6.0", "0.5.1"}

// Releases before 0.8.2 used a different mutex per version. Hold those names
// too, so opening a previously downloaded EXE can't start a second writer.
func claimDesktop() (func(), co.WM, error) {
	var handles []windows.Handle
	release := func() {
		for _, handle := range handles {
			windows.CloseHandle(handle)
		}
	}
	primary, reopen, err := claimClass(desktopWindowClass, "SkillDock")
	if primary == 0 {
		return nil, 0, err
	}
	handles = append(handles, primary)
	for _, suffix := range legacyReleases {
		handle, _, err := claimClass(legacyPrefix+suffix, legacyTitle)
		if handle == 0 {
			release()
			return nil, 0, err
		}
		handles = append(handles, handle)
	}
	return release, reopen, nil
}

// Old EXEs look up their own class by title after seeing the mutex. Without
// these invisible, owned message receivers they time out and open an error
// dialog instead of activating the one real application window.
func acceptLegacyLaunches(owner win.HWND, reveal func()) {
	instance := w32.GetModuleHandle("")
	for _, release := range legacyReleases {
		name := legacyPrefix + release
		message, err := win.RegisterWindowMessage(name + ".Reveal")
		if err != nil {
			continue
		}
		proc := syscall.NewCallback(func(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
			if msg == uint32(message) {
				reveal()
				return 0
			}
			return w32.DefWindowProc(hwnd, msg, wp, lp)
		})
		class := w32.WNDCLASSEX{ClassName: windows.StringToUTF16Ptr(name), Instance: instance, WndProc: proc}
		class.Size = uint32(unsafe.Sizeof(class))
		if w32.RegisterClassEx(&class) != 0 {
			w32.CreateWindowEx(w32.WS_EX_TOOLWINDOW|w32.WS_EX_NOACTIVATE, class.ClassName, windows.StringToUTF16Ptr(legacyTitle),
				w32.WS_POPUP, 0, 0, 0, 0, w32.HWND(owner), 0, instance, nil)
		}
	}
}

func claimClass(class, title string) (windows.Handle, co.WM, error) {
	message, err := win.RegisterWindowMessage(class + ".Reveal")
	if err != nil {
		return 0, 0, fmt.Errorf("无法初始化窗口唤醒: %w", err)
	}
	mutexName := windows.StringToUTF16Ptr(`Local\` + class)
	deadline := time.Now().Add(5 * time.Second)
	for {
		handle, err := windows.CreateMutex(nil, false, mutexName)
		if err == nil {
			return handle, message, nil
		}
		if handle != 0 {
			windows.CloseHandle(handle)
		}
		if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return 0, 0, fmt.Errorf("无法启动 SkillDock: %w", err)
		}
		if window, found := win.FindWindow(win.ClassNameStr(class), title); found {
			_, pid, _ := window.GetWindowThreadProcessId()
			if pid != 0 {
				win.AllowSetForegroundWindow(pid)
			}
			if window.PostMessage(message, 0, 0) == nil {
				return 0, 0, nil
			}
		}
		if time.Now().After(deadline) {
			return 0, 0, errors.New("SkillDock 已在运行，窗口暂时未就绪。请稍后双击重试。")
		}
		time.Sleep(80 * time.Millisecond)
	}
}
