package main

import (
	"image"
	"os"
	"path/filepath"
	"time"
	"unsafe"
)

func realApps(own, page, note string) []realApp {
	root := os.Getenv("SystemRoot")
	edge := filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\Edge\Application\msedge.exe`)
	chrome := filepath.Join(os.Getenv("ProgramFiles"), `Google\Chrome\Application\chrome.exe`)
	browser := func(path, name, app string, more ...string) realApp {
		return realApp{name, app, append([]string{path, "--no-first-run", "--no-default-browser-check", "--window-position=80,40", "--window-size=1000,680",
			"--user-data-dir=" + filepath.Join(own, name)}, more...)}
	}
	return []realApp{
		browser(edge, "edge", "Microsoft Edge", page),
		browser(edge, "edge-app", "Microsoft Edge", "--app=file:///"+filepath.ToSlash(page)), // with nothing but a title bar
		browser(chrome, "chrome", "Google Chrome", page),
		{"explorer", "Windows Explorer", []string{filepath.Join(root, "explorer.exe"), root}},
		{"notepad", "Notepad", []string{filepath.Join(root, "notepad.exe"), note}},
		{"settings", "Settings", []string{filepath.Join(root, "explorer.exe"), "ms-settings:about"}},
	}
}

func placeOf(w aim) image.Rectangle {
	r := winBounds(w.id)
	at := image.Pt(int(r.left), int(r.top))
	return image.Rectangle{Min: at, Max: at.Add(r.seen.Size())}
}

// screenAt is what the screen shows in a place, or all of it.
func screenAt(at image.Rectangle) *image.NRGBA {
	if at.Empty() {
		at.Max = image.Pt(int(call(user32, "GetSystemMetrics", 0)), int(call(user32, "GetSystemMetrics", 1)))
	}
	screen := call(user32, "GetDC", 0)
	defer call(user32, "ReleaseDC", 0, screen)
	ctx := call(gdi32, "CreateCompatibleDC", screen)
	defer call(gdi32, "DeleteDC", ctx)
	head := bitmapHeader{Size: 40, Width: int32(at.Dx()), Height: -int32(at.Dy()), Planes: 1, Bits: 32}
	var bits unsafe.Pointer
	bitmap := call(gdi32, "CreateDIBSection", ctx, uintptr(unsafe.Pointer(&head)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 {
		return nil
	}
	defer call(gdi32, "DeleteObject", bitmap)
	was := call(gdi32, "SelectObject", ctx, bitmap)
	defer call(gdi32, "SelectObject", ctx, was)
	const copied = 0x40cc0020 // SRCCOPY | CAPTUREBLT
	call(gdi32, "BitBlt", ctx, 0, 0, uintptr(at.Dx()), uintptr(at.Dy()), screen, uintptr(at.Min.X), uintptr(at.Min.Y), copied)
	call(gdi32, "GdiFlush")
	m := image.NewNRGBA(image.Rect(0, 0, at.Dx(), at.Dy()))
	copy(m.Pix, unsafe.Slice((*byte)(bits), len(m.Pix)))
	straight(m.Pix, false)
	return m
}

// raise brings the window of an app that came last to the front. Windows does not do that for a
// program which something in the background started.
func raise(app string, was aim) {
	var last uintptr
	eachWindow(func(w uintptr) bool {
		if name, ok := winApp(w); ok && name == app && w != was.id {
			last = w
		}
		return last == 0
	})
	if last == 0 || last == call(user32, "GetForegroundWindow") {
		return
	}
	const alt, up = 0x12, 2 // someone who presses a key may have another window
	call(user32, "keybd_event", alt, 0, 0, 0)
	call(user32, "keybd_event", alt, 0, up, 0)
	call(user32, "SetForegroundWindow", last)
	time.Sleep(time.Second)
}

func shut(w aim) {
	const quit = 0x10 // WM_CLOSE
	call(user32, "PostMessageW", w.id, quit, 0, 0)
	time.Sleep(2 * time.Second)
}
