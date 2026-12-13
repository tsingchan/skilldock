package main

import (
	"testing"

	"github.com/rodrigocfd/windigo/co"
)

func TestRightClickOpensExactlyOneTrayMenu(t *testing.T) {
	// Explorer's Windows 11 overflow menu sent these three messages for
	// one right click. WM_CONTEXTMENU can re-enter the window procedure.
	const id = uintptr(trayIconID) << 16
	for _, test := range []struct {
		name     string
		wp       uintptr
		messages []uintptr
		want     int
	}{
		{"v4 overflow click", 62588479, []uintptr{66052, 66053, 65659}, 1},
		{"v4 right button up is not a command", 62588479, []uintptr{id | uintptr(co.WM_RBUTTONUP)}, 0},
		{"v4 keyboard", 0xffffffff, []uintptr{id | uintptr(co.WM_CONTEXTMENU)}, 1},
		{"legacy", trayIconID, []uintptr{uintptr(co.WM_RBUTTONDOWN), uintptr(co.WM_RBUTTONUP)}, 1},
		{"other icon with matching cursor coordinate", trayIconID, []uintptr{2<<16 | uintptr(co.WM_CONTEXTMENU)}, 0},
		{"two separate clicks", 62588479, []uintptr{66052, 66053, 65659, 66052, 66053, 65659}, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			count := 0
			for _, message := range test.messages {
				if trayEvent(test.wp, message) == uint16(co.WM_CONTEXTMENU) {
					count++
				}
			}
			if count != test.want {
				t.Fatalf("menu count %d, want %d", count, test.want)
			}
		})
	}
}

func TestTraySelectAndReminderCallbacks(t *testing.T) {
	for _, msg := range []uintptr{traySelect, trayKeySelect, trayBalloonClick, uintptr(co.WM_LBUTTONUP)} {
		if trayEvent(62588479, 1<<16|msg) != uint16(msg) || trayEvent(trayIconID, msg) != uint16(msg) {
			t.Fatalf("lost callback %#x", msg)
		}
	}
}
