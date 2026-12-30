package main

import (
	"image"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Wails does with a window without a frame what this does with all: it has Windows look at the
// frame again before the window is shown, which gives it the keys.
func TestKeepKeys(t *testing.T) {
	runtime.LockOSThread()                                        // the keys are a matter of threads, and this one ends with the test
	const overlapped, frame, show = 0xcf0000, 0x1 | 0x2 | 0x20, 5 // WS_OVERLAPPEDWINDOW; SWP_NOSIZE | SWP_NOMOVE | SWP_FRAMECHANGED; SW_SHOW
	class := struct {
		Size, Style                uint32
		Do                         uintptr
		ClassMore, WindowMore      int32
		Instance, Icon, Cursor, Of uintptr
		Menu, Name                 *uint16
		SmallIcon                  uintptr
	}{Instance: call(kernel32, "GetModuleHandleW", 0)}
	class.Size, class.Do = uint32(unsafe.Sizeof(class)), user32.NewProc("DefWindowProcW").Addr()
	class.Name, _ = syscall.UTF16PtrFromString(windowClass)
	if call(user32, "RegisterClassExW", uintptr(unsafe.Pointer(&class))) == 0 {
		t.Fatal("Windows takes no such window")
	}
	t.Cleanup(func() { call(user32, "UnregisterClassW", uintptr(unsafe.Pointer(class.Name)), class.Instance) })
	made := func(kind string) uintptr {
		name, _ := syscall.UTF16PtrFromString(kind)
		w := call(user32, "CreateWindowExW", 0, uintptr(unsafe.Pointer(name)), 0, overlapped, 40, 40, 300, 200, 0, 0, class.Instance, 0)
		if w == 0 {
			t.Fatal("Windows makes no window")
		}
		t.Cleanup(func() { call(user32, "DestroyWindow", w) })
		call(user32, "SetWindowPos", w, 0, 0, 0, 0, 0, frame)
		return w
	}
	hasKeys := func(w uintptr) bool { return call(user32, "GetActiveWindow") == w }
	if !hasKeys(made(windowClass)) {
		t.Error("Windows does not give the keys to a window like that any more")
	}
	keepKeys(true)
	if !hasKeys(made("STATIC")) {
		t.Error("a dialog does not get the keys before it shows")
	}
	for _, which := range []string{"the first", "another"} {
		w := made(windowClass)
		if hasKeys(w) {
			t.Error(which, "window that nobody can see has the keys")
		}
		if call(user32, "ShowWindow", w, show); !hasKeys(w) {
			t.Error(which, "window that is shown does not get the keys")
		}
		if call(user32, "GetWindowLongW", w, ^uintptr(19))&0x8000000 != 0 { // GWL_EXSTYLE is -20; WS_EX_NOACTIVATE
			t.Error(which, "window that is shown can't be chosen")
		}
	}
}

// After a press on the tray the keys are with a window of this app that nobody can see. They go
// to the one that a picture would be taken of.
func TestCameraHandsBackTheKeys(t *testing.T) {
	if os.Getenv("PAIR_STUDIO_CAMERA") == "" {
		t.Skip("it takes the front")
	}
	runtime.LockOSThread() // windows belong to one
	defer runtime.UnlockOSThread()
	const popup, small, topmost, show = 0x80000000, 0x80, 0x8, 5 // WS_POPUP; WS_EX_TOOLWINDOW, WS_EX_TOPMOST; SW_SHOW
	edit, _ := syscall.UTF16PtrFromString("EDIT")
	own := call(user32, "CreateWindowExW", small|topmost, uintptr(unsafe.Pointer(edit)), 0, popup, 10, 10, 90, 60, 0, 0, 0, 0)
	if own == 0 {
		t.Fatal("Windows makes no window")
	}
	defer call(user32, "DestroyWindow", own)
	call(user32, "ShowWindow", own, show)
	inFront := func() uintptr { return call(user32, "GetForegroundWindow") }
	until := func(what string, ok func() bool, do func()) {
		t.Helper()
		for i := range 60 {
			if i%10 == 0 {
				do()
			}
			var m [8]uintptr // a MSG, with room to spare
			for call(user32, "PeekMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1) != 0 {
				call(user32, "DispatchMessageW", uintptr(unsafe.Pointer(&m)))
			}
			if ok() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s: in front is %#x, and the own window is %#x", what, inFront(), own)
	}
	until("the own window is in front after a click", func() bool { return inFront() == own }, func() { click(image.Pt(50, 40)) })
	of, err := winFront("")
	if err != nil {
		t.Skip("there is no other window")
	}
	until("the window of "+of.app+" has the keys", func() bool { return inFront() == of.id }, handBack)
}

func TestWinCalled(t *testing.T) {
	if called := winCalled(filepath.Join(os.Getenv("SystemRoot"), "notepad.exe")); called == "" || strings.HasSuffix(called, ".exe") {
		t.Errorf("Notepad is called %q", called)
	}
	if called := winCalled(os.Args[0]) + winCalled("not there"); called != "" {
		t.Errorf("a program that does not say what it is called is %q", called)
	}
}
