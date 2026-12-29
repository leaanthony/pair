package main

import (
	"image"

	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
)

// outline has a line around a place on the screen until it is told to be gone. It is all beside that
// place, and the mouse goes through it.
func outline(at image.Rectangle) (gone func()) {
	x := &xcamera{}
	if x.connect() != nil || shape.Init(x.c) != nil {
		return func() {}
	}
	w, err := xproto.NewWindowId(x.c)
	if err != nil {
		x.c.Close()
		return func() {}
	}
	const thick = 2
	b := at.Inset(-thick - 1)
	wide, high := uint16(b.Dx()), uint16(b.Dy())
	screen := xproto.Setup(x.c).DefaultScreen(x.c)
	ink := uint32(red.R)<<16 | uint32(red.G)<<8 | uint32(red.B)
	const free = xproto.CwBackPixel | xproto.CwOverrideRedirect // no window manager has to do with it
	xproto.CreateWindow(x.c, xproto.WindowClassCopyFromParent, w, x.root, int16(b.Min.X), int16(b.Min.Y), wide, high, 0,
		xproto.WindowClassInputOutput, screen.RootVisual, free, []uint32{ink, 1})
	ring := []xproto.Rectangle{{Width: wide, Height: thick}, {Y: int16(high - thick), Width: wide, Height: thick},
		{Width: thick, Height: high}, {X: int16(wide - thick), Width: thick, Height: high}}
	shape.Rectangles(x.c, shape.SoSet, shape.SkBounding, xproto.ClipOrderingUnsorted, w, 0, 0, ring)
	shape.Rectangles(x.c, shape.SoSet, shape.SkInput, xproto.ClipOrderingUnsorted, w, 0, 0, nil)
	xproto.MapWindow(x.c, w)
	x.c.Sync()
	return x.c.Close // and the window goes with the connection
}
