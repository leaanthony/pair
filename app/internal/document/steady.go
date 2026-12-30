package document

import (
	"bytes"
	"image"
	"slices"
)

const (
	thin  = 2 * cell // the most that a scroll bar is wide
	tall  = 5        // and how many times as high as wide it is, and a cursor. A 1 is up to 4
	slim  = 6        // the most that a cursor is wide
	short = 120      // and high. A line through all of a timeline is higher
	seen  = 2        // the most, of 255, that nobody sees: the last trace of what fades
)

// Steady says that two pictures of a window in one theme are the same in every pixel, but for
// a cursor that blinks or is elsewhere, and a scroll bar that goes, and but for what is within
// some places.
func Steady(a, b *Picture, but ...image.Rectangle) bool {
	if a.W != b.W || a.H != b.H {
		return false
	}
	p, q := a.Pix(), b.Pix()
	cols, rows := (a.W+cell-1)/cell, (a.H+cell-1)/cell
	on, at := make([]bool, cols*rows), make([]image.Rectangle, cols*rows)
	most := 6 * rows
	for _, r := range but {
		most += (r.Dx()/cell + 4) * (r.Dy()/cell + 4)
	}
	for y := range a.H {
		row := y * a.W * 4
		if bytes.Equal(p[row:row+a.W*4], q[row:row+a.W*4]) {
			continue
		}
		for x := range a.W {
			i := row + x*4
			if [4]byte(p[i:]) == [4]byte(q[i:]) || level(p[i:i+4], q[i:i+4]) {
				continue
			}
			n := y/cell*cols + x/cell
			if !on[n] {
				if on[n], most = true, most-1; most < 0 { // another page
					return false
				}
			}
			at[n] = at[n].Union(image.Rect(x, y, x+1, y+1))
		}
	}
	cursors, bars := 2, 1 // one that is elsewhere now was in another place
	for _, squares := range groups(on, cols, 1) {
		var r image.Rectangle
		for _, i := range squares {
			r = r.Union(at[i])
		}
		if slices.ContainsFunc(but, func(place image.Rectangle) bool { return r.In(place.Inset(-cell)) }) {
			continue
		}
		switch {
		case r.Dx() > thin || r.Dy() < tall*r.Dx():
			return false
		case r.Dx() <= slim && r.Dy() <= short && cursors > 0:
			cursors--
		case bars > 0:
			bars--
		default:
			return false
		}
	}
	return true
}

// level says that nobody can tell two pixels from each other.
func level(p, q []byte) bool {
	for i := range p {
		if d := int(p[i]) - int(q[i]); d < -seen || d > seen {
			return false
		}
	}
	return true
}
