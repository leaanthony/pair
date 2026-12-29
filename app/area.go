package main

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// To take an area, someone draws it on the screen. The screen is covered for that with a picture
// of itself, which is dim but for the area, and which has the capture bar in it.

// region is a part of a screen, and the hand that draws it. All of it is as the system counts on its
// screens: a Mac in points, and the others in pixels.
type region struct {
	room image.Rectangle // the screen
	at   image.Rectangle // what is drawn
	was  image.Rectangle // that, before the mouse went down,
	base image.Rectangle // what there was to drag then,
	from image.Point     // and where
	held edges
}

// edges of an area are 1 if they go along with the mouse.
type edges struct{ left, top, right, foot int }

var noEdge, allEdges = edges{}, edges{1, 1, 1, 1}

const leastArea = 16

// regionOn is the area to begin with: the last one, if all of that is on this screen.
func regionOn(room, last image.Rectangle) region {
	if last.Dx() < leastArea || last.Dy() < leastArea || !last.In(room) {
		size := room.Size().Mul(3).Div(5)
		last = image.Rectangle{Max: size}.Add(room.Min).Add(room.Size().Sub(size).Div(2))
	}
	return region{room: room, at: last}
}

// holds is what someone takes hold of at a place: a side or a corner that is near, or all of the
// area, or none of it.
func (a *region) holds(p image.Point, near int) (s edges) {
	if a.at.Empty() || !p.In(a.at.Inset(-near)) {
		return noEdge
	}
	x, y := min(near, a.at.Dx()/4), min(near, a.at.Dy()/4) // there always is a middle
	switch {
	case p.X < a.at.Min.X+x:
		s.left = 1
	case p.X >= a.at.Max.X-x:
		s.right = 1
	}
	switch {
	case p.Y < a.at.Min.Y+y:
		s.top = 1
	case p.Y >= a.at.Max.Y-y:
		s.foot = 1
	}
	if s == noEdge {
		return allEdges
	}
	return s
}

// press is the mouse going down. Beside the area, another one begins.
func (a *region) press(p image.Point, near int) {
	a.was, a.base, a.from, a.held = a.at, a.at, p, a.holds(p, near)
	if a.held == noEdge {
		a.draw(p)
	}
}

// draw begins another area at a place.
func (a *region) draw(p image.Point) {
	a.was, a.at, a.from = a.at, image.Rectangle{Min: p, Max: p}, p
	a.base, a.held = a.at, edges{right: 1, foot: 1}
}

// begins says that the hand is drawing another area.
func (a *region) begins() bool { return a.held != noEdge && a.base.Empty() }

func (a *region) drag(p image.Point) {
	if a.held == noEdge {
		return
	}
	d := p.Sub(a.from)
	if a.held == allEdges { // which stays on the screen
		d.X = min(max(d.X, a.room.Min.X-a.base.Min.X), a.room.Max.X-a.base.Max.X)
		d.Y = min(max(d.Y, a.room.Min.Y-a.base.Min.Y), a.room.Max.Y-a.base.Max.Y)
		a.at = a.base.Add(d)
		return
	}
	// At the edge of the screen the mouse can't go on, and the side is to get there.
	goes := func(side, held, p, d, first, last int) int {
		switch {
		case held == 0:
			return side
		case p <= first:
			return first
		case p >= last-1:
			return last
		}
		return min(max(side+d, first), last)
	}
	b, r := a.base, a.room
	a.at = image.Rect( // the right way round
		goes(b.Min.X, a.held.left, p.X, d.X, r.Min.X, r.Max.X), goes(b.Min.Y, a.held.top, p.Y, d.Y, r.Min.Y, r.Max.Y),
		goes(b.Max.X, a.held.right, p.X, d.X, r.Min.X, r.Max.X), goes(b.Max.Y, a.held.foot, p.Y, d.Y, r.Min.Y, r.Max.Y))
}

// lift is the mouse coming up. What is tiny was only a click, and changes nothing.
func (a *region) lift() {
	if a.held != noEdge && (a.at.Dx() < leastArea || a.at.Dy() < leastArea) {
		a.at = a.was
	}
	a.held = noEdge
}

// cover is what lies over a screen while an area of it is chosen.
type cover struct {
	region
	pic    *ui.Bitmap        // the screen, as it was
	pixels float64           // how many there are in that for one that the system counts
	bar    image.Rectangle   // where the bar goes, as the system counts,
	foot   *document.Picture // and what is there. nil if nobody knows
	behind *backdrop         // for its glass
	fresh  bool              // nobody has drawn yet
	shape  ui.Cursor
	drawn  func() // hears that the area is another one now
}

const (
	areaID    = "area"
	nearASide = 8. // points
)

// dim is over all that is not in the area.
var dim = color.NRGBA{6, 10, 20, 128}

// shines tells the glass of the bar how bright it is behind that. What is in the area is not dim.
func (h *cover) shines() {
	if h.behind == nil || h.foot == nil {
		return
	}
	in := h.at.Intersect(h.bar)
	free := float64(in.Dx()*in.Dy()) / float64(h.bar.Dx()*h.bar.Dy())
	h.behind.shines(h.foot.Brightness() * lerp(1-float64(dim.A)/255, 1, free))
}

// element covers the window that it is in.
func (h *cover) element() ui.Element {
	e := ui.NewCustom(h.paint).ID(areaID).Absolute(ui.Px(0), ui.Px(0), ui.Px(0), ui.Px(0)).AccessibleName("The area to take")
	e.Widget.OnPointer = h.pointer
	e.Widget.CursorOverride = &h.shape
	return stepped(e, h.step)
}

// on is a place in the window, as the system counts on its screens. wide is the window's width.
func (h *cover) on(x, y, wide float64) (p image.Point, near int) {
	k := float64(h.room.Dx()) / wide
	return h.room.Min.Add(image.Pt(int(math.Round(x*k)), int(math.Round(y*k)))), int(math.Ceil(nearASide * k))
}

func (h *cover) pointer(e ui.PointerEvent) bool {
	p, near := h.on(e.X, e.Y, e.Bounds.W)
	switch e.Phase {
	case ui.PointerPress:
		if h.fresh && h.holds(p, near) == allEdges {
			h.draw(p) // this is only where one could be
		} else {
			h.press(p, near)
		}
	case ui.PointerMove:
		h.drag(p)
	case ui.PointerRelease:
		h.drag(p)
		h.end()
	case ui.PointerCancel:
		h.end()
	}
	return true
}

func (h *cover) end() {
	was := h.was
	h.lift()
	h.shines()
	if h.at == was {
		return
	}
	if h.fresh = false; h.drawn != nil {
		h.drawn()
	}
}

// step has the pointer say what can be done where it is.
func (h *cover) step(u *ui.UI, _ float64) bool {
	held := h.held
	if b, ok := u.Bounds(areaID); ok && held == noEdge {
		x, y := u.PointerPosition()
		held = h.holds(h.on(x, y, b.W))
	}
	switch {
	case held == noEdge || h.begins() || h.fresh && held == allEdges:
		h.shape = ui.CursorCrosshair
	case held == allEdges:
		h.shape = ui.CursorGrab
	case held.top+held.foot == 0:
		h.shape = ui.CursorEWResize
	case held.left+held.right == 0:
		h.shape = ui.CursorNSResize
	case held.left == held.top:
		h.shape = ui.CursorNWSEResize
	default:
		h.shape = ui.CursorNESWResize
	}
	return false
}

// size is how large the picture will be, in pixels.
func (h *cover) size() string {
	return fmt.Sprintf("%.0f × %.0f", float64(h.at.Dx())*h.pixels, float64(h.at.Dy())*h.pixels)
}

func (h *cover) paint(r *ui.Renderer, b ui.Rect) {
	k := b.W / float64(h.room.Dx())
	if h.pic != nil { // as it is, even if the window does not have all of the screen yet
		_ = r.DrawBitmap(ui.Rect{X: b.X, Y: b.Y, W: b.W, H: float64(h.room.Dy()) * k}, h.pic, ui.ImageFill, 0)
	}
	from := h.at.Min.Sub(h.room.Min)
	at := ui.Rect{X: b.X + float64(from.X)*k, Y: b.Y + float64(from.Y)*k, W: float64(h.at.Dx()) * k, H: float64(h.at.Dy()) * k}
	right, foot := at.X+at.W, at.Y+at.H
	white, black := color.NRGBA{255, 255, 255, 255}, color.NRGBA{0, 0, 0, 90}
	r.Fill(ui.Rect{X: b.X, Y: b.Y, W: b.W, H: at.Y - b.Y}, 0, dim)
	r.Fill(ui.Rect{X: b.X, Y: foot, W: b.W, H: b.Y + b.H - foot}, 0, dim)
	r.Fill(ui.Rect{X: b.X, Y: at.Y, W: at.X - b.X, H: at.H}, 0, dim)
	r.Fill(ui.Rect{X: right, Y: at.Y, W: b.X + b.W - right, H: at.H}, 0, dim)

	// All of this is around the area, but for the handles: what will be in the picture is to be seen.
	r.Border(at.Inset(-2.5), 0, 1, black)
	r.Border(at.Inset(-1.5), 0, 1.5, white)
	if !h.begins() {
		const size = 9.
		for _, x := range []float64{0, .5, 1} {
			for _, y := range []float64{0, .5, 1} {
				if x == .5 && (y == .5 || at.W < 5*size) || y == .5 && at.H < 5*size {
					continue
				}
				dot := ui.Rect{X: at.X + at.W*x - size/2, Y: at.Y + at.H*y - size/2, W: size, H: size}
				r.Fill(dot.Inset(-1), size/2+1, black)
				r.Fill(dot, size/2, white)
			}
		}
	}
	if h.pixels > 0 && h.at.Dx() > 0 && h.at.Dy() > 0 {
		h.label(r, b, h.size(), func(w, high float64) (x, y float64) {
			if x, y = at.X, at.Y-high-10; y < b.Y+6 { // there is no room above
				x, y = at.X+10, at.Y+10
			}
			return x, y
		})
	}
	if h.fresh && h.held == noEdge {
		h.label(r, b, "Drag to draw another area", func(w, high float64) (x, y float64) { return at.X + (at.W-w)/2, at.Y + (at.H-high)/2 })
	}
}

// label is a line of text on a paper of its own. where says where that goes, for its size.
func (h *cover) label(r *ui.Renderer, b ui.Rect, text string, where func(w, high float64) (x, y float64)) {
	const size, weight, high = 13., 640, 28.
	wide, _ := r.Measure(text, size, weight)
	wide += 22
	x, y := where(wide, high)
	x, y = max(b.X+6, min(x, b.X+b.W-wide-6)), max(b.Y+6, min(y, b.Y+b.H-high-6))
	r.Fill(ui.Rect{X: x, Y: y, W: wide, H: high}, 8, color.NRGBA{12, 18, 32, 225})
	line(r, x+11, y+high/2, text, size, weight, color.NRGBA{255, 255, 255, 255})
}
