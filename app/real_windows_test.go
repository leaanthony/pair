package main

import (
	"fmt"
	"image"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

func cannotPress() string { return "" }

func hover(at image.Point) { call(user32, "SetCursorPos", uintptr(at.X), uintptr(at.Y)) }

func dragged(at image.Point) { hover(at) }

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

// lastRoom is for a second screen, which only Linux can pretend to have.
func lastRoom(aim) (room image.Rectangle) { return room }

func windowsOf(pid uint32) (all []realWindow) {
	eachWindow(func(w uintptr) bool {
		var of uint32
		call(user32, "GetWindowThreadProcessId", w, uintptr(unsafe.Pointer(&of)))
		if of == pid && call(user32, "IsWindowVisible", w) != 0 {
			var r winRect
			call(user32, "GetWindowRect", w, uintptr(unsafe.Pointer(&r)))
			if r.Right-r.Left > 100 {
				title := make([]uint16, 200)
				n := call(user32, "GetWindowTextW", w, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
				all = append(all, realWindow{uint64(w), image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)), syscall.UTF16ToString(title[:n])})
			}
		}
		return true
	})
	return all
}

func troubles(uint32, string) (later func()) { return func() {} }

// follow keeps which window has the keys, each time that this changes, and the last one of
// another program than the app and the one in front of it.
func follow(front uintptr, app uint32, say func(string)) (stranger func() string, stop func()) {
	var other atomic.Value
	other.Store("")
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		for last := uintptr(1); ; time.Sleep(3 * time.Millisecond) {
			select {
			case <-done:
				return
			default:
			}
			w := call(user32, "GetForegroundWindow")
			if w == last {
				continue
			}
			last = w
			text := make([]uint16, 200)
			read := func(what string) string {
				n := call(user32, what, w, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)))
				return syscall.UTF16ToString(text[:n])
			}
			var of uint32
			var r winRect
			call(user32, "GetWindowThreadProcessId", w, uintptr(unsafe.Pointer(&of)))
			call(user32, "GetWindowRect", w, uintptr(unsafe.Pointer(&r)))
			if w != 0 && w != front && of != app {
				other.Store(fmt.Sprintf("%q of another program", read("GetWindowTextW")))
			}
			const styles, more = ^uintptr(15), ^uintptr(19) // GWL_STYLE is -16, and GWL_EXSTYLE is -20
			say(fmt.Sprintf("in front is %#x of %d, %s %q at %v, style %#x and %#x", w, of, read("GetClassNameW"), read("GetWindowTextW"), r,
				uint32(call(user32, "GetWindowLongW", w, styles)), uint32(call(user32, "GetWindowLongW", w, more))))
		}
	}()
	return func() string { return other.Load().(string) }, func() { close(done); <-ended }
}
