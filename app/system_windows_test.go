package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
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

func TestWinCalled(t *testing.T) {
	if called := winCalled(filepath.Join(os.Getenv("SystemRoot"), "notepad.exe")); called == "" || strings.HasSuffix(called, ".exe") {
		t.Errorf("Notepad is called %q", called)
	}
	if called := winCalled(os.Args[0]) + winCalled("not there"); called != "" {
		t.Errorf("a program that does not say what it is called is %q", called)
	}
}
