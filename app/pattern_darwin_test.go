package main

import (
	"errors"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// A screen has colours of its own, and the way there and back can round.
const colourTolerance = 2

// getReady connects to the system's windows, which an app does as it starts.
func getReady() {
	_, _ = purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
}

func systemIsDark() bool { return quartz.isDark != nil && quartz.isDark() }

// showPattern shows the window for as long as the process is there. It has to be on the
// first thread.
func showPattern(away bool, there func(window uintptr)) error {
	getReady()
	app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
	objc.Send[bool](app, objc.RegisterName("setActivationPolicy:"), 1) // NSApplicationActivationPolicyAccessory
	at := cgPoint{200, 200}
	if away {
		at = cgPoint{-9000, -9000}
	}
	const buffered = 2
	w := objc.ID(objc.GetClass("NSWindow")).Send(objc.RegisterName("alloc")).
		Send(objc.RegisterName("initWithContentRect:styleMask:backing:defer:"), cgRect{at, cgSize{square * across, square * down}}, uint(0), uint(buffered), false)
	if w == 0 {
		return errors.New("macOS shows no window")
	}
	view := w.Send(objc.RegisterName("contentView"))
	view.Send(objc.RegisterName("setWantsLayer:"), true)
	for i := range across * down {
		v := squareColour(i)
		part := objc.ID(objc.GetClass("NSView")).Send(objc.RegisterName("alloc")).
			Send(objc.RegisterName("initWithFrame:"), cgRect{cgPoint{float64(i % across * square), float64((down - 1 - i/across) * square)}, cgSize{square, square}})
		part.Send(objc.RegisterName("setWantsLayer:"), true)
		ink := objc.ID(objc.GetClass("NSColor")).Send(objc.RegisterName("colorWithSRGBRed:green:blue:alpha:"), float64(v[0])/255, float64(v[1])/255, float64(v[2])/255, 1.0)
		part.Send(objc.RegisterName("layer")).Send(objc.RegisterName("setBackgroundColor:"), ink.Send(objc.RegisterName("CGColor")))
		view.Send(objc.RegisterName("addSubview:"), part)
	}
	if away {
		w.Send(objc.RegisterName("orderBack:"), objc.ID(0))
	} else {
		w.Send(objc.RegisterName("orderFrontRegardless"))
	}
	there(uintptr(objc.Send[int](w, objc.RegisterName("windowNumber"))))
	app.Send(objc.RegisterName("run"))
	return errors.New("the window has gone")
}
