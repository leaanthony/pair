package main

import (
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// input is how a program presses keys and moves the mouse. macOS may not let it.
var input struct {
	may   func() bool
	mouse func(source objc.ID, kind uint32, at cgPoint, button uint32) objc.ID
	key   func(source objc.ID, code uint16, down bool) objc.ID
	with  func(event objc.ID, modifiers uint64)
	post  func(tap uint32, event objc.ID)
}

func cannotPress() string {
	quartz.once.Do(openQuartz)
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return err.Error()
	}
	for name, fn := range map[string]any{"CGPreflightPostEventAccess": &input.may, "CGEventCreateMouseEvent": &input.mouse,
		"CGEventCreateKeyboardEvent": &input.key, "CGEventSetFlags": &input.with, "CGEventPost": &input.post} {
		purego.RegisterLibFunc(fn, lib, name)
	}
	if !input.may() {
		return "this program may not use the mouse and the keys here"
	}
	return ""
}

const moves, goesDown, goesUp, drags = 5, 1, 2, 6 // kCGEventMouseMoved, kCGEventLeftMouseDown, kCGEventLeftMouseUp, kCGEventLeftMouseDragged

func mouse(kind uint32, at image.Point) {
	e := input.mouse(0, kind, cgPoint{float64(at.X), float64(at.Y)}, 0)
	input.post(0, e)
	quartz.release(e)
}

func hover(at image.Point) {
	mouse(moves, at.Add(image.Pt(3, 3)))
	mouse(moves, at)
}

// dragged is hover with the button down.
func dragged(at image.Point) { mouse(drags, at) }

func button(at image.Point, down bool) {
	if down {
		mouse(goesDown, at)
	} else {
		mouse(goesUp, at)
	}
}

// keys are a key, by its place on the keyboard, and what is held with it.
type realKeys struct {
	code uint16
	with uint64
}

var theHotkey, theEscape = realKeys{19, 0x100000 | 0x20000}, realKeys{53, 0} // Command, Shift

func press(k realKeys) {
	for _, down := range []bool{true, false} {
		e := input.key(0, k.code, down)
		input.with(e, k.with)
		input.post(0, e)
		quartz.release(e)
	}
}

func scale() float64 { return 1 }

// lastRoom is for a second screen, which only Linux can pretend to have.
func lastRoom(aim) (room image.Rectangle) { return room }

func windowsOf(pid uint32) (all []realWindow) {
	for _, s := range listed(onScreen|noDesktop, 0) {
		if s.pid == pid && s.size.W > 100 {
			all = append(all, realWindow{uint64(s.id), image.Rect(int(s.at.X), int(s.at.Y), int(s.at.X+s.size.W), int(s.at.Y+s.size.H)), s.name})
		}
	}
	return all
}

// troubles keeps what an app does that is slow to answer, and later what the system says of it.
func troubles(pid uint32, dir string) (later func()) {
	if dir == "" {
		return func() {}
	}
	_ = exec.Command("/usr/bin/sample", fmt.Sprint(pid), "1", "-file", filepath.Join(dir, "real-sample.txt")).Run()
	return func() {
		log, _ := exec.Command("/usr/bin/log", "show", "--last", "3m", "--style", "compact", "--info", "--debug", "--predicate",
			`process == "replayd" OR process == "tccd" OR subsystem == "com.apple.ScreenCaptureKit" OR processID == `+fmt.Sprint(pid)).Output()
		_ = os.WriteFile(filepath.Join(dir, "real-log.txt"), log, 0o644)
	}
}

func follow(uintptr, uint32, func(string)) (stranger func() string, stop func()) {
	return func() string { return "" }, func() {}
}
