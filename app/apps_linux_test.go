package main

import (
	"image"

	"github.com/jezek/xgb/xproto"
)

func realApps(_, _, _ string) []realApp { return nil } // there are none on GitHub's

func raise(string, aim) {}

func shut(aim) {}

func placeOf(w aim) (at image.Rectangle) {
	if screen11.connect() != nil {
		return at
	}
	return screen11.place(xproto.Window(w.id))
}

func screenAt(at image.Rectangle) *image.NRGBA {
	x := screen11
	if x.connect() != nil {
		return nil
	}
	all := x.place(x.root)
	if at.Empty() {
		at = all
	}
	at = at.Intersect(all)
	r, err := xproto.GetImage(x.c, xproto.ImageFormatZPixmap, xproto.Drawable(x.root), int16(at.Min.X), int16(at.Min.Y), uint16(at.Dx()), uint16(at.Dy()), ^uint32(0)).Reply()
	if err != nil || len(r.Data) < at.Dx()*at.Dy()*4 {
		return nil
	}
	m := image.NewNRGBA(image.Rect(0, 0, at.Dx(), at.Dy()))
	copy(m.Pix, r.Data)
	straight(m.Pix, false)
	return m
}
