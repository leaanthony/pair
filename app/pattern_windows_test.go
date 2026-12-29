package main

import (
	"errors"
	"fmt"
	"image"
	"os"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/leaanthony/pair/app/internal/document"
)

const colourTolerance = 0

// patterns are the ways to show it. The program of an "old" window knows nothing of screens with
// more pixels, and Windows enlarges it on one. Two more: "keys" says when it has the keys, and "own"
// sees to itsOwn.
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

// hang is a message to the window: its app does nothing for so many milliseconds.
const hang = 0x8000 // WM_APP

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
		switch what {
		case hang:
			time.Sleep(time.Duration(a) * time.Millisecond)
			return 0
		case 7, 8: // WM_SETFOCUS, WM_KILLFOCUS
			if how == "keys" {
				fmt.Println(map[uintptr]string{7: "keys", 8: "no keys"}[what])
			}
			return 0
		case 0xf: // WM_PAINT
		default:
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
	const topmost, bare, show = 0x8, 0x80000000, 5 // WS_EX_TOPMOST; WS_POPUP; SW_SHOW
	w := call(user32, "CreateWindowExW", topmost, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), bare, 100, 80, square*across, square*down, 0, 0, self, 0)
	if w == 0 {
		return errors.New("Windows shows no window")
	}
	there(w)
	call(user32, "ShowWindow", w, show)
	call(user32, "UpdateWindow", w)
	if how == "own" {
		const asItIs = 4 // SW_SHOWNOACTIVATE
		small := call(user32, "CreateWindowExW", smallStyle, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), bare, 100, 80+2*square, square*across, square, 0, 0, self, 0)
		call(user32, "ShowWindow", small, asItIs)
		call(user32, "UpdateWindow", small)
		go func() {
			time.Sleep(900 * time.Millisecond)          // the pattern has been clicked then, which brings it to the top
			const topmost, onlyThat = ^uintptr(0), 0x13 // HWND_TOPMOST; SWP_NOSIZE | SWP_NOMOVE | SWP_NOACTIVATE
			call(user32, "SetWindowPos", small, topmost, 0, 0, 0, 0, onlyThat)
			fmt.Println(itsOwn(w, func() {}))
		}()
	}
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

// An app that hangs does not take this one with it. Once it goes on, there is a picture again.
func TestCameraWithAnAppThatHangs(t *testing.T) {
	if os.Getenv("PAIR_STUDIO_CAMERA") == "" {
		t.Skip("PAIR_STUDIO_CAMERA is not set")
	}
	getReady()
	w := shown(t, "window")
	take := patient(func(w aim) (*document.Picture, error) { return winPrint(w, winBounds(w.id)) })
	before, err := take(w)
	if err != nil {
		t.Fatal(err)
	}
	size := image.Pt(before.W, before.H)
	_, can := winCapture(w.id, size)
	handles := func() uintptr { return call(user32, "GetGuiResources", ^uintptr(0), 0) } // of this process, for drawing
	had, start := handles(), time.Now()
	const long = 5 * time.Second
	call(user32, "PostMessageW", w.id, hang, uintptr(long.Milliseconds()), 0)
	time.Sleep(200 * time.Millisecond)
	for range 2 {
		at := time.Now()
		_, err := take(w)
		if took := time.Since(at); !errors.Is(err, errHangs) || took > hangsAfter+time.Second {
			t.Fatalf("after %v: %v", took, err)
		}
	}
	if can == nil { // that does not need the app
		at := time.Now()
		p, err := winCapture(w.id, size)
		if took := time.Since(at); err != nil || took > time.Second || !p.Equal(before) {
			t.Fatalf("after %v the picture that Windows hands over is another one, or none (%v)", took, err)
		}
	}
	time.Sleep(time.Until(start.Add(long + time.Second)))
	for range 200 {
		after, err := take(w)
		if err != nil || !after.Equal(before) {
			t.Fatalf("it goes on, but its picture is another one (%v)", err)
		}
	}
	if has := handles(); has > had+5 {
		t.Errorf("%d handles for drawing became %d", had, has)
	}
}
