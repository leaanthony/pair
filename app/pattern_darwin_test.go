package main

import (
	"errors"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// A screen has colours of its own, and the way there and back can round.
const colourTolerance = 2

// patterns are the ways to show it. With "bar", the upper rows are in a window of their own,
// as in an app that fills the screen.
var patterns = []string{"window", "bar"}

// getReady connects to the system's windows, which an app does as it starts.
func getReady() {
	_, _ = purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
}

func systemIsDark() bool { return quartz.isDark != nil && quartz.isDark() }

// showPattern shows the window for as long as the process is there. It has to be on the
// first thread.
func showPattern(how string, there func(window uintptr)) error {
	getReady()
	app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
	objc.Send[bool](app, objc.RegisterName("setActivationPolicy:"), 1) // NSApplicationActivationPolicyAccessory
	at := cgPoint{200, 200}
	if how == "away" {
		at.X = 1 - square*across // macOS takes no picture of one that is on no screen
	}
	var w, bar objc.ID
	if how == "bar" { // it covers a row that is black in the other one
		w = patternWindow(at, 1, down, 1)
		w.Send(objc.RegisterName("setTitle:"), text("Pattern"))
		bar = patternWindow(at, 0, 2, 0)
	} else {
		w = patternWindow(at, 0, down, 0)
	}
	if w == 0 {
		return errors.New("macOS shows no window")
	}
	if how == "away" {
		w.Send(objc.RegisterName("orderBack:"), objc.ID(0))
	} else {
		w.Send(objc.RegisterName("orderFrontRegardless"))
		bar.Send(objc.RegisterName("orderFrontRegardless"))
	}
	there(uintptr(objc.Send[int](w, objc.RegisterName("windowNumber"))))
	app.Send(objc.RegisterName("run"))
	return errors.New("the window has gone")
}

// patternWindow has some rows of the pattern, which starts at a place on the screen. The
// first ones of them can be black.
func patternWindow(at cgPoint, from, to, black int) objc.ID {
	const buffered = 2
	w := objc.ID(objc.GetClass("NSWindow")).Send(objc.RegisterName("alloc")).Send(objc.RegisterName("initWithContentRect:styleMask:backing:defer:"),
		cgRect{cgPoint{at.X, at.Y + float64((down-to)*square)}, cgSize{square * across, float64((to - from) * square)}}, uint(0), uint(buffered), false)
	view := w.Send(objc.RegisterName("contentView"))
	view.Send(objc.RegisterName("setWantsLayer:"), true)
	for i := from * across; i < to*across; i++ {
		v := squareColour(i)
		if i/across < from+black {
			v = [3]byte{}
		}
		part := objc.ID(objc.GetClass("NSView")).Send(objc.RegisterName("alloc")).
			Send(objc.RegisterName("initWithFrame:"), cgRect{cgPoint{float64(i % across * square), float64((to - 1 - i/across) * square)}, cgSize{square, square}})
		part.Send(objc.RegisterName("setWantsLayer:"), true)
		ink := objc.ID(objc.GetClass("NSColor")).Send(objc.RegisterName("colorWithSRGBRed:green:blue:alpha:"), float64(v[0])/255, float64(v[1])/255, float64(v[2])/255, 1.0)
		part.Send(objc.RegisterName("layer")).Send(objc.RegisterName("setBackgroundColor:"), ink.Send(objc.RegisterName("CGColor")))
		view.Send(objc.RegisterName("addSubview:"), part)
	}
	return w
}
