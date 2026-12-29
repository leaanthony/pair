package main

import (
	"path/filepath"
	"syscall"
	"time"
)

func realApps(own, page, note string) []realApp {
	open := func(name, app string, more ...string) realApp { // as another copy, if it runs already
		return realApp{name, append([]string{"/usr/bin/open", "-n", "-a", app}, more...)}
	}
	chrome := []string{"--args", "--no-first-run", "--no-default-browser-check", "--window-position=80,40", "--window-size=1000,680",
		"--user-data-dir=" + filepath.Join(own, "chrome")}
	return []realApp{
		open("safari", "Safari", page),
		open("chrome", "Google Chrome", append(chrome, page)...),
		open("chrome-app", "Google Chrome", append(chrome, "--app=file://"+page)...), // with nothing but a title bar
		open("textedit", "TextEdit", note),
		{"finder", []string{"/usr/bin/open", "/usr"}},
		open("settings", "System Settings"),
	}
}

func raise(aim) {} // macOS does

// shut ends the app that a window is of. The Finder is always there.
func shut(w aim) {
	for _, s := range listed(oneWindow, uint32(w.id)) {
		if s.app != "Finder" {
			_ = syscall.Kill(int(s.pid), syscall.SIGTERM)
		}
	}
	time.Sleep(2 * time.Second)
}
