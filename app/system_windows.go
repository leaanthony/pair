package main

import (
	"syscall"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func hasTray(time.Duration) bool { return true }

func hasHotkeys() (can, change bool) { return true, true }

func untilUp() func(keys string) { return nil } // one that is held down counts once

const canLogin = true

var user32 = syscall.NewLazyDLL("user32.dll")

// toastStyle keeps a toast above other windows and out of the taskbar, and leaves the focus
// where it is, also when it is pressed.
const toastStyle = 0x8 | 0x80 | 0x8000000 // WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE

// lift puts a toast in front, which Wails shows behind everything if it is not to take the
// focus.
func lift(w *application.WebviewWindow) {
	const topmost, still = ^uintptr(0), 0x1 | 0x2 | 0x10 // HWND_TOPMOST; SWP_NOSIZE | SWP_NOMOVE | SWP_NOACTIVATE
	application.InvokeAsync(func() {
		_, _, _ = user32.NewProc("SetWindowPos").Call(uintptr(w.NativeWindow()), topmost, 0, 0, 0, 0, still)
	})
}
