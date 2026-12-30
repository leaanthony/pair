package main

import (
	"image"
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
// Windows needs just that: it chooses the field to type in before it shows. hidden says that the
// first window is not shown, as the app starts in the tray.
func keepKeys(hidden bool) {
	const training, creates, activates = 5, 3, 5 // WH_CBT; HCBT_CREATEWND, HCBT_ACTIVATE
	const style, titled = ^uintptr(15), 0xc00000 // GWL_STYLE is -16; WS_CAPTION, which the hidden window of the tray is without
	var hook uintptr
	name := make([]uint16, len(windowClass)+2)
	ours := func(window uintptr) bool {
		n := call(user32, "GetClassNameW", window, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
		return syscall.UTF16ToString(name[:n]) == windowClass && call(user32, "GetWindowLongW", window, style)&titled == titled
	}
	hook = call(user32, "SetWindowsHookExW", training, syscall.NewCallback(func(what, window, more uintptr) uintptr {
		switch {
		case what == creates && hidden && ours(window):
			hidden, staying = false, syscall.NewCallback(stayBehind)
			call(comctl32, "SetWindowSubclass", window, staying, 2, 0)
		case what == activates && call(user32, "IsWindowVisible", window) == 0 && ours(window):
			return 1 // no
		}
		return call(user32, "CallNextHookEx", hook, what, window, more)
	}), 0, call(kernel32, "GetCurrentThreadId"))
}

var staying uintptr // stayBehind, for Windows

// stayBehind is told what happens to a hidden window until it is shown. Where Windows lets the
// app come to the front, the one that is there has lost the keys before they can be refused, and
// then nobody has them. It leaves that one alone for a window that never comes to the front, as
// this one is whenever something about it changes. The small ones always are.
func stayBehind(window, what, w, l, _, _ uintptr) uintptr {
	const more, never = ^uintptr(19), 0x8000000 // GWL_EXSTYLE is -20; WS_EX_NOACTIVATE
	switch style := call(user32, "GetWindowLongW", window, more); what {
	case 0x46: // WM_WINDOWPOSCHANGING
		call(user32, "SetWindowLongW", window, more, style|never)
	case 0x47, 0x18: // WM_WINDOWPOSCHANGED, WM_SHOWWINDOW
		call(user32, "SetWindowLongW", window, more, style&^never)
		if what == 0x18 {
			call(comctl32, "RemoveWindowSubclass", window, staying, 2)
		}
	}
	return call(comctl32, "DefSubclassProc", window, what, w, l)
}

// handBack gives the keys to the window that a picture would be of. After a press on the tray
// nobody has them, and that window would look as if nobody used it.
func handBack() {
	if of, err := winFront(""); err == nil {
		call(user32, "SetForegroundWindow", of.id)
	}
}

// smallStyle keeps a small window above others and out of the taskbar, and leaves the focus
// where it is, also when it is pressed.
const smallStyle = 0x8 | 0x80 | 0x8000000 // WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE

// shadeOf is for GTK, which counts the shadow of a window as a part of it.
func shadeOf(*application.WebviewWindow) image.Point { return image.Point{} }

// spread has a window cover a screen, with the taskbar, to the pixel and however large Windows shows
// everything. Wails makes none larger than what the taskbar leaves. It comes before the first picture
// is drawn in it.
func spread(w *application.WebviewWindow, over *application.Screen) {
	w.SetPhysicalBounds(over.PhysicalBounds)
}

// lift puts a small window in front, which Wails shows behind everything if it is not to take
// the focus.
func lift(w *application.WebviewWindow, _ floating) {
	const topmost, same = ^uintptr(0), 0x1 | 0x2 | 0x10 // HWND_TOPMOST; SWP_NOSIZE | SWP_NOMOVE | SWP_NOACTIVATE
	application.InvokeAsync(func() {
		call(user32, "SetWindowPos", uintptr(w.NativeWindow()), topmost, 0, 0, 0, 0, same)
	})
}

// noGlass says whether someone asked for windows that nothing shines through.
func noGlass() bool {
	key, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	name, _ := syscall.UTF16PtrFromString("EnableTransparency")
	on, size := uint32(1), uint32(4)
	const user, number = 0x80000001, 0x10 // HKEY_CURRENT_USER, RRF_RT_REG_DWORD
	found := call(advapi32, "RegGetValueW", user, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(name)), number, 0, uintptr(unsafe.Pointer(&on)), uintptr(unsafe.Pointer(&size))) == 0
	return found && on == 0
}
