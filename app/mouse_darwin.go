package main

import (
	"sync"

	"github.com/ebitengine/purego/objc"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// hands are for the views over the small windows that are open. Only the main thread has to do
// with them.
var hands = map[objc.ID]hand{}

// glass is the kind of a clear view that covers a small window and takes the mouse.
var glass = sync.OnceValue(func() objc.Class {
	on := func(name string, do func(h hand, x, y float64)) objc.MethodDef {
		return objc.MethodDef{Cmd: objc.RegisterName(name), Fn: func(view objc.ID, _ objc.SEL, event objc.ID) {
			if h, ok := hands[view]; ok {
				at := objc.Send[cgPoint](event, objc.RegisterName("locationInWindow")) // from the lower edge
				do(h, at.X, objc.Send[cgRect](view, objc.RegisterName("bounds")).Size.H-at.Y)
			}
		}}
	}
	class, _ := objc.RegisterClass("PAIRStudioGlass", objc.GetClass("NSView"), nil, nil, []objc.MethodDef{
		{Cmd: objc.RegisterName("acceptsFirstMouse:"), Fn: func(objc.ID, objc.SEL, objc.ID) bool { return true }},
		{Cmd: objc.RegisterName("mouseDownCanMoveWindow"), Fn: func(objc.ID, objc.SEL) bool { return false }},
		on("mouseEntered:", hand.moves), on("mouseMoved:", hand.moves), on("mouseDragged:", hand.moves),
		on("mouseExited:", func(h hand, _, _ float64) { h.leaves() }),
		on("mouseDown:", hand.presses), on("mouseUp:", hand.lifts),
	})
	return class
})

func passMouse(w *application.WebviewWindow, h hand) (stop func()) {
	const follows = 2 | 16                  // NSViewWidthSizable | NSViewHeightSizable
	const always = 0x1 | 0x2 | 0x80 | 0x200 // it enters, leaves and moves; also in an app that isn't in front; the whole view
	var view objc.ID
	application.InvokeAsync(func() {
		below := objc.ID(uintptr(w.NativeWindow())).Send(objc.RegisterName("contentView"))
		if below == 0 || glass() == 0 {
			return
		}
		view = objc.Send[objc.ID](objc.ID(glass()).Send(objc.RegisterName("alloc")), objc.RegisterName("initWithFrame:"),
			objc.Send[cgRect](below, objc.RegisterName("bounds")))
		view.Send(objc.RegisterName("setAutoresizingMask:"), uintptr(follows))
		area := objc.Send[objc.ID](objc.ID(objc.GetClass("NSTrackingArea")).Send(objc.RegisterName("alloc")),
			objc.RegisterName("initWithRect:options:owner:userInfo:"), cgRect{}, uintptr(always), view, objc.ID(0))
		view.Send(objc.RegisterName("addTrackingArea:"), area)
		area.Send(objc.RegisterName("release"))
		below.Send(objc.RegisterName("addSubview:"), view)
		view.Send(objc.RegisterName("release"))
		hands[view] = h
	})
	return func() { application.InvokeAsync(func() { delete(hands, view) }) }
}
