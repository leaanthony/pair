//go:build !darwin

package main

import (
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
)

// canPaste is whether a picture can come from the clipboard. Wails reads only text there.
const canPaste = false

func clipboardPNG() ([]byte, error) {
	return nil, errors.New("pasting pictures works on a Mac only, so far: drop the PNG, or choose it")
}

func clipboardFiles() []string { return nil }

// listen would say when files are over the window. FluidUI doesn't, nor can it be asked
// here.
func listen(func(over bool)) {}

// Only a Mac has a Dock to leave, and says in its own way that it starts the app at login.
func leaveDock()     {}
func enterDock()     {}
func atLogin(func()) {}

// reveal shows a file in the system's file manager.
func reveal(path string) {
	if runtime.GOOS == "windows" {
		_ = exec.Command("explorer", "/select,", path).Start()
		return
	}
	_ = exec.Command("xdg-open", filepath.Dir(path)).Start()
}
