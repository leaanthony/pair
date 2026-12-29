package main

import (
	"os"
	"path/filepath"
	"time"
)

func realApps(own, page, note string) []realApp {
	root := os.Getenv("SystemRoot")
	edge := filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\Edge\Application\msedge.exe`)
	chrome := filepath.Join(os.Getenv("ProgramFiles"), `Google\Chrome\Application\chrome.exe`)
	browser := func(path, name string, more ...string) realApp {
		return realApp{name, append([]string{path, "--no-first-run", "--no-default-browser-check", "--window-position=80,40", "--window-size=1000,680",
			"--user-data-dir=" + filepath.Join(own, name)}, more...)}
	}
	return []realApp{
		browser(edge, "edge", page),
		browser(edge, "edge-app", "--app=file:///"+filepath.ToSlash(page)), // with nothing but a title bar
		browser(chrome, "chrome", page),
		{"explorer", []string{filepath.Join(root, "explorer.exe"), root}},
		{"notepad", []string{filepath.Join(root, "notepad.exe"), note}},
		{"settings", []string{filepath.Join(root, "explorer.exe"), "ms-settings:about"}},
	}
}

// raise brings the window that came last to the front, if there still is the one from before.
// Windows does not do that for a program which something in the background started.
func raise(was aim) {
	if w := call(user32, "GetForegroundWindow"); w != 0 && w != was.id {
		return
	}
	var last uintptr
	eachWindow(func(w uintptr) bool {
		if _, ok := winApp(w); ok && w != was.id {
			last = w
		}
		return last == 0
	})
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
