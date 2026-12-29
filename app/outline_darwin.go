package main

import (
	"image"

	"github.com/ebitengine/purego/objc"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// outline has a line around a place on the screen until it is told to be gone. It is all beside that
// place, and the mouse goes through it. This app's camera leaves it out, as all of its small windows.
func outline(at image.Rectangle) (gone func()) {
	const bare, buffered, popUp = 0, 2, 101 // NSWindowStyleMaskBorderless, NSBackingStoreBuffered, NSPopUpMenuWindowLevel
	const thick, round = 2.5, 4
	const everywhere = 1 | 1<<4 | 1<<6 | 1<<8 // NSWindowCollectionBehavior: CanJoinAllSpaces, Stationary, IgnoresCycle, FullScreenAuxiliary
	var w objc.ID
	application.InvokeAsync(func() {
		w = objc.ID(objc.GetClass("NSWindow")).Send(objc.RegisterName("alloc")).Send(objc.RegisterName("initWithContentRect:styleMask:backing:defer:"),
			fromBelow(at.Inset(-round)), uint(bare), uint(buffered), false)
		if w == 0 {
			return
		}
		w.Send(objc.RegisterName("setReleasedWhenClosed:"), false)
		w.Send(objc.RegisterName("setOpaque:"), false)
		w.Send(objc.RegisterName("setBackgroundColor:"), objc.ID(objc.GetClass("NSColor")).Send(objc.RegisterName("clearColor")))
		w.Send(objc.RegisterName("setHasShadow:"), false)
		w.Send(objc.RegisterName("setIgnoresMouseEvents:"), true)
		w.Send(objc.RegisterName("setLevel:"), popUp)
		w.Send(objc.RegisterName("setCollectionBehavior:"), uint(everywhere))
		view := w.Send(objc.RegisterName("contentView"))
		view.Send(objc.RegisterName("setWantsLayer:"), true)
		layer := view.Send(objc.RegisterName("layer"))
		ink := objc.ID(objc.GetClass("NSColor")).Send(objc.RegisterName("colorWithSRGBRed:green:blue:alpha:"),
			float64(red.R)/255, float64(red.G)/255, float64(red.B)/255, 1.0)
		layer.Send(objc.RegisterName("setBorderColor:"), ink.Send(objc.RegisterName("CGColor")))
		layer.Send(objc.RegisterName("setBorderWidth:"), float64(thick))
		layer.Send(objc.RegisterName("setCornerRadius:"), float64(round))
		w.Send(objc.RegisterName("orderFrontRegardless"))
	})
	return func() {
		application.InvokeAsync(func() {
			if w != 0 {
				w.Send(objc.RegisterName("orderOut:"), objc.ID(0))
				w.Send(objc.RegisterName("release"))
				w = 0
			}
		})
	}
}
