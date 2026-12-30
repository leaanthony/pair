package main

import (
	"sync"
	"syscall"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

var comctl32 = syscall.NewLazyDLL("comctl32.dll")

// hands are for the small windows that are open. Only the main thread has to do with them.
var hands = map[uintptr]hand{}

var listener = sync.OnceValue(func() uintptr { return syscall.NewCallback(heard) })

func passMouse(w *application.WebviewWindow, h hand) (stop func()) {
	var window uintptr
	application.InvokeAsync(func() {
		if window = uintptr(w.NativeWindow()); window != 0 {
			hands[window] = h
			call(comctl32, "SetWindowSubclass", window, listener(), 1, 0) // it is asked before FluidUI
		}
	})
	return func() {
		application.InvokeAsync(func() {
			delete(hands, window)
			call(comctl32, "RemoveWindowSubclass", window, listener(), 1)
		})
	}
}

// heard is told what happens to a small window.
func heard(window, what, w, l, _, _ uintptr) uintptr {
	if h, ok := hands[window]; ok {
		scale := float64(call(user32, "GetDpiForWindow", window)) / 96
		x, y := float64(int16(l))/scale, float64(int16(l>>16))/scale
		switch what {
		case 0x21: // WM_MOUSEACTIVATE
			return 3 // MA_NOACTIVATE
		case 0x200: // WM_MOUSEMOVE
			leaves := struct {
				Size, What uint32
				Window     uintptr
				Rest       uint32
			}{24, 2, window, 0} // TME_LEAVE
			call(user32, "TrackMouseEvent", uintptr(unsafe.Pointer(&leaves)))
			h.moves(x, y)
			return 0
		case 0x2a3: // WM_MOUSELEAVE
			h.leaves()
			return 0
		case 0x201: // WM_LBUTTONDOWN
			call(user32, "SetCapture", window)
			h.presses(x, y)
			return 0
		case 0x202: // WM_LBUTTONUP
			call(user32, "ReleaseCapture")
			h.lifts(x, y)
			return 0
		case 0x204, 0x205, 0x207, 0x208: // the other buttons, for which FluidUI takes the keys too
			return 0
		}
	}
	return call(comctl32, "DefSubclassProc", window, what, w, l)
}
