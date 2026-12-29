package main

import (
	"errors"
	"syscall"
	"time"
	"unsafe"
)

const colourTolerance = 0

// patterns are the ways to show it. The program of an "old" window knows nothing of screens with
// more pixels, and Windows enlarges it on one.
var patterns = []string{"window", "old"}

// getReady has Windows tell the true sizes, as an app does as it starts.
func getReady() {
	const eachScreen = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 is -4
	call(user32, "SetProcessDpiAwarenessContext", eachScreen)
}

// systemIsDark reads what the settings of Windows write.
func systemIsDark() bool {
	key, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	name, _ := syscall.UTF16PtrFromString("AppsUseLightTheme")
	light, size := uint32(1), uint32(4)
	const user, number = 0x80000001, 0x10 // HKEY_CURRENT_USER, RRF_RT_REG_DWORD
	call(advapi32, "RegGetValueW", user, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(name)), number, 0, uintptr(unsafe.Pointer(&light)), uintptr(unsafe.Pointer(&size)))
	return light == 0
}

// showPattern shows the window for as long as the process is there.
func showPattern(how string, there func(window uintptr)) error {
	if how != "old" {
		getReady()
	}
	name, _ := syscall.UTF16PtrFromString("Pattern")
	self := call(kernel32, "GetModuleHandleW", 0)
	class := struct {
		Size, Style                uint32
		Do                         uintptr
		ClassMore, WindowMore      int32
		Instance, Icon, Cursor, Of uintptr
		Menu, Name                 *uint16
		SmallIcon                  uintptr
	}{Instance: self, Name: name}
	class.Size = uint32(unsafe.Sizeof(class))
	class.Do = syscall.NewCallback(func(w, what, a, b uintptr) uintptr {
		if what != 0xf { // WM_PAINT
			return call(user32, "DefWindowProcW", w, what, a, b)
		}
		var paint struct {
			To    uintptr
			Erase int32
			At    winRect
			_     [40]byte
		}
		to := call(user32, "BeginPaint", w, uintptr(unsafe.Pointer(&paint)))
		for i := range across * down {
			v := squareColour(i)
			ink := call(gdi32, "CreateSolidBrush", uintptr(v[0])|uintptr(v[1])<<8|uintptr(v[2])<<16)
			x, y := int32(i%across*square), int32(i/across*square)
			at := winRect{x, y, x + square, y + square}
			call(user32, "FillRect", to, uintptr(unsafe.Pointer(&at)), ink)
			call(gdi32, "DeleteObject", ink)
		}
		call(user32, "EndPaint", w, uintptr(unsafe.Pointer(&paint)))
		return 0
	})
	if call(user32, "RegisterClassExW", uintptr(unsafe.Pointer(&class))) == 0 {
		return errors.New("Windows takes no such window")
	}
	const topmost, bare = 0x8, 0x80000000 | 0x10000000 // WS_EX_TOPMOST; WS_POPUP | WS_VISIBLE
	w := call(user32, "CreateWindowExW", topmost, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), bare, 100, 80, square*across, square*down, 0, 0, self, 0)
	if w == 0 {
		return errors.New("Windows shows no window")
	}
	call(user32, "UpdateWindow", w)
	// A new Windows has something of its own in front, and does not give the keys to a program
	// that asks for them. A click does, at the latest the one after that which closed a menu.
	go func() {
		for range 5 {
			const press, release = 2, 4
			call(user32, "SetCursorPos", 100+square/2, 80+square/2)
			call(user32, "mouse_event", press, 0, 0, 0, 0)
			call(user32, "mouse_event", release, 0, 0, 0, 0)
			if time.Sleep(150 * time.Millisecond); call(user32, "GetForegroundWindow") == w {
				return
			}
		}
	}()
	there(w)
	var m struct {
		Window, What, A, B uintptr
		Time               uint32
		X, Y               int32
		_                  uint32
	}
	for int32(call(user32, "GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)) > 0 {
		call(user32, "DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
	return errors.New("the window has gone")
}
