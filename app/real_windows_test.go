package main

import (
	"image"
	"unsafe"
)

func cannotPress() string { return "" }

func hover(at image.Point) { call(user32, "SetCursorPos", uintptr(at.X), uintptr(at.Y)) }

func button(_ image.Point, down bool) {
	what := uintptr(4) // MOUSEEVENTF_LEFTUP
	if down {
		what = 2
	}
	call(user32, "mouse_event", what, 0, 0, 0, 0)
}

type realKeys []uintptr

var theHotkey, theEscape = realKeys{0x11, 0x10, '2'}, realKeys{0x1b} // Control, Shift

func press(keys realKeys) {
	const up = 2 // KEYEVENTF_KEYUP
	for _, k := range keys {
		call(user32, "keybd_event", k, 0, 0, 0)
	}
	for i := range keys {
		call(user32, "keybd_event", keys[len(keys)-1-i], 0, up, 0)
	}
}

func scale() float64 { return float64(call(user32, "GetDpiForSystem")) / 96 }

func windowsOf(pid uint32) (at []image.Rectangle) {
	eachWindow(func(w uintptr) bool {
		var of uint32
		call(user32, "GetWindowThreadProcessId", w, uintptr(unsafe.Pointer(&of)))
		if of == pid && call(user32, "IsWindowVisible", w) != 0 {
			var r winRect
			call(user32, "GetWindowRect", w, uintptr(unsafe.Pointer(&r)))
			if r.Right-r.Left > 100 {
				at = append(at, image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)))
			}
		}
		return true
	})
	return at
}

func troubles(uint32, string) {}
