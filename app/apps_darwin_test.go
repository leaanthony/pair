package main

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

func realApps(own, page, note string) []realApp {
	open := func(name, app string, more ...string) realApp { // as another copy, if it runs already
		return realApp{name, app, append([]string{"/usr/bin/open", "-n", "-a", app}, more...)}
	}
	chrome := []string{"--args", "--no-first-run", "--no-default-browser-check", "--window-position=80,40", "--window-size=1000,680",
		"--user-data-dir=" + filepath.Join(own, "chrome")}
	return []realApp{
		open("safari", "Safari", page),
		open("textedit", "TextEdit", note),
		{"finder", "Finder", []string{"/usr/bin/open", "/usr"}},
		open("settings", "System Settings"),
		open("chrome", "Google Chrome", append(chrome, page)...),                     // last, as macOS can ask whether to open it
		open("chrome-app", "Google Chrome", append(chrome, "--app=file://"+page)...), // with nothing but a title bar
	}
}

func raise(string, aim) {} // macOS does

func placeOf(w aim) (at image.Rectangle) {
	for _, s := range listed(oneWindow, uint32(w.id)) {
		at = image.Rect(int(s.at.X), int(s.at.Y), int(s.at.X+s.size.W), int(s.at.Y+s.size.H))
	}
	return at
}

// screenAt is what the screen shows in a place, or all of it.
func screenAt(at image.Rectangle) *image.NRGBA {
	dir, err := os.MkdirTemp("", "screen")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	path, args := filepath.Join(dir, "screen.png"), []string{"-x"}
	if !at.Empty() {
		args = append(args, fmt.Sprintf("-R%d,%d,%d,%d", at.Min.X, at.Min.Y, at.Dx(), at.Dy()))
	}
	if exec.Command("/usr/sbin/screencapture", append(args, path)...).Run() != nil {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	m, err := png.Decode(f)
	if err != nil {
		return nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, m.Bounds().Dx(), m.Bounds().Dy()))
	draw.Draw(out, out.Rect, m, m.Bounds().Min, draw.Src)
	return out
}

// shut ends the app that a window is of. The Finder is always there.
func shut(w aim) {
	for _, s := range listed(oneWindow, uint32(w.id)) {
		if s.app != "Finder" {
			_ = syscall.Kill(int(s.pid), syscall.SIGTERM)
		}
	}
	time.Sleep(2 * time.Second)
}
