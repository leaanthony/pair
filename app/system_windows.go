package main

import (
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func hasTray(time.Duration) bool { return true }

func hasHotkeys() (can, change bool) { return true, true }

func untilUp() func(keys string) { return nil } // one that is held down counts once

const canLogin = true

var user32 = syscall.NewLazyDLL("user32.dll")

// Windows takes the graphics down when a program ends. After a crash in a window that calls the
// same window again, and the program would stay for ever, with its window on the screen.
func init() {
	const itself = ^uintptr(0)
	ends = func() { call(kernel32, "TerminateProcess", itself, 2) }
}

// keepKeys leaves the keys where they are when a window is made. Wails gives them to one without
// a frame before anybody can see it, also if it is to stay hidden, or is a small one. A dialog of
// Windows needs just that: it chooses the field to type in before it shows.
func keepKeys() {
	const training, activate = 5, 5              // WH_CBT, HCBT_ACTIVATE
	const style, titled = ^uintptr(15), 0xc00000 // GWL_STYLE is -16; WS_CAPTION, which the hidden window of the tray is without
	var hook uintptr
	name := make([]uint16, len(windowClass)+2)
	ours := func(window uintptr) bool {
		n := call(user32, "GetClassNameW", window, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
		return syscall.UTF16ToString(name[:n]) == windowClass && call(user32, "GetWindowLongW", window, style)&titled == titled
	}
	hook = call(user32, "SetWindowsHookExW", training, syscall.NewCallback(func(what, window, more uintptr) uintptr {
		if what == activate && call(user32, "IsWindowVisible", window) == 0 && ours(window) {
			return 1 // no
		}
		return call(user32, "CallNextHookEx", hook, what, window, more)
	}), 0, call(kernel32, "GetCurrentThreadId"))
}

// smallStyle keeps a small window above others and out of the taskbar, and leaves the focus
// where it is, also when it is pressed.
const smallStyle = 0x8 | 0x80 | 0x8000000 // WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE

// lift puts a small window in front, which Wails shows behind everything if it is not to take
// the focus.
func lift(w *application.WebviewWindow, _ string) {
	const topmost, still = ^uintptr(0), 0x1 | 0x2 | 0x10 // HWND_TOPMOST; SWP_NOSIZE | SWP_NOMOVE | SWP_NOACTIVATE
	application.InvokeAsync(func() {
		_, _, _ = user32.NewProc("SetWindowPos").Call(uintptr(w.NativeWindow()), topmost, 0, 0, 0, 0, still)
	})
}
