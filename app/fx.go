package main

import (
	"image/color"
	"math"

	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/animations"
)

// What the studio's own components move and paint with. The toolkit's MotionSpec
// moves whole widgets; these are for one drawing with many moving parts.

// spring is a damped spring: a value on its way to another, which keeps its
// speed when the target changes.
type spring struct{ at, vel, to, stiff, damp float64 }

func snappy(at float64) spring { return spring{at: at, to: at, stiff: 420, damp: 36} } // what follows a finger
func soft(at float64) spring   { return spring{at: at, to: at, stiff: 190, damp: 25} } // a little weight
func lively(at float64) spring { return spring{at: at, to: at, stiff: 420, damp: 24} } // a small overshoot
func slow(at float64) spring   { return spring{at: at, to: at, stiff: 22, damp: 9.6} } // the sky
func calm(at float64) spring   { return spring{at: at, to: at, stiff: 90, damp: 18} }  // the scene

// step moves the spring on by dt seconds and says whether it moved. With reduced
// motion it is there at once.
func (s *spring) step(dt float64, reduced bool) bool {
	if s.at == s.to && s.vel == 0 {
		return false
	}
	if reduced {
		s.at, s.vel = s.to, 0
		return true
	}
	if n := math.Ceil(dt * 240); n > 0 { // short steps keep a stiff spring stable after a slow frame
		h := dt / n
		for range int(n) {
			s.vel += ((s.to-s.at)*s.stiff - s.vel*s.damp) * h
			s.at += s.vel * h
		}
	}
	scale := max(1, math.Abs(s.to))
	if math.Abs(s.to-s.at) < .0006*scale && math.Abs(s.vel) < .012*scale {
		s.at, s.vel = s.to, 0
	}
	return true
}

// set puts the spring somewhere at once.
func (s *spring) set(v float64) { s.at, s.to, s.vel = v, v, 0 }

// stepped gives an element a step for each frame that it is on screen, with the
// seconds since the last. step says whether anything moved: while nothing does,
// the window sleeps. Every input steps it once, so a new target wakes it.
func stepped(e ui.Element, step func(u *ui.UI, dt float64) bool) ui.Element {
	last, moving := 0.0, false
	e.Widget.OnStep = func(u *ui.UI, w *ui.Widget) bool {
		dt := u.AnimationTime - last
		last = u.AnimationTime
		if dt < 0 || dt > .1 {
			dt = 1.0 / 60
		}
		if !u.Visible(w.ID) {
			moving = false
			return false
		}
		moving = step(u, dt)
		return moving
	}
	e.Widget.OnStepPending = func() bool { return moving }
	return e
}

func clamp01(v float64) float64    { return max(0, min(1, v)) }
func lerp(a, b, t float64) float64 { return a + (b-a)*t }

// smooth eases 0 to 1 in and out.
func smooth(t float64) float64 { t = clamp01(t); return t * t * (3 - 2*t) }

func mix(a, b color.NRGBA, t float64) color.NRGBA {
	t = clamp01(t)
	m := func(x, y uint8) uint8 { return uint8(lerp(float64(x), float64(y), t) + .5) }
	return color.NRGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: m(a.A, b.A)}
}

// alpha is a colour at an opacity, 0 to 1.
func alpha(c color.NRGBA, a float64) color.NRGBA {
	c.A = uint8(255*clamp01(a) + .5)
	return c
}

func white(a float64) color.NRGBA { return alpha(color.NRGBA{R: 0xff, G: 0xff, B: 0xff}, a) }
func black(a float64) color.NRGBA { return alpha(color.NRGBA{}, a) }

func grow(b ui.Rect, by float64) ui.Rect { return b.Inset(-by) }

// What follows paints with shadows and surfaces, which the GPU works out for each
// frame. The renderer's FillGradient is drawn on the CPU, and is too slow for what
// moves.

// shade fills a shape with a gradient of colours, evenly spaced. The angle is as in
// CSS: 180 runs down, and 90 to the right.
func shade(r *ui.Renderer, b ui.Rect, radius, angle float64, colours ...color.NRGBA) {
	stops := make([]ui.ColorStop, len(colours))
	for i, c := range colours {
		stops[i] = ui.ColorStop{Offset: float64(i) / float64(len(colours)-1), Color: c}
	}
	_ = r.DrawSurface(b, ui.SurfaceStyle{Radius: radius, Fill: ui.Paint{Gradient: &ui.Gradient{Kind: ui.AngledGradient, X0: angle, Stops: stops}}})
}

// slant is shade for two colours, in thin upright strips that each run down. It needs nothing
// but what draws any shape. The shader for surfaces is compiled anew for each window, which takes
// Windows half a second, and someone waits for the small ones.
func slant(r *ui.Renderer, b ui.Rect, radius, angle float64, from, to color.NRGBA) {
	sin, cos := math.Sincos(angle * math.Pi / 180)
	long := math.Abs(b.W*sin) + math.Abs(b.H*cos)
	at := func(x, y float64) color.NRGBA {
		return mix(from, to, .5+((x-b.X-b.W/2)*sin-(y-b.Y-b.H/2)*cos)/long)
	}
	k := r.Scale() // they meet between two pixels of the screen
	strip, top, foot := math.Ceil(3*k)/k, math.Floor(b.Y*k-1)/k, math.Ceil((b.Y+b.H)*k+1)/k
	r.Clip(b, radius, func() {
		for x := math.Floor(b.X*k) / k; x < b.X+b.W; x += strip {
			r.FillVerticalGradient(ui.Rect{X: x, Y: top, W: strip, H: foot - top}, 0, at(x+strip/2, top), at(x+strip/2, foot))
		}
	})
}

// picture draws one over all of b, as far as that is in view. The renderer's DrawBitmap
// keeps what it has drawn on the GPU until the window closes, and here there can be
// thousands: the pictures of a surface have a budget.
func picture(r *ui.Renderer, view, b ui.Rect, m *sheet, radius float64) {
	if m == nil || b.W <= 0 || b.H <= 0 {
		return
	}
	k := r.Scale()
	size := m.near(b.W*k, b.H*k)
	draw := func(b ui.Rect, m *ui.Bitmap, radius float64) {
		_ = r.DrawSurface(b, ui.SurfaceStyle{Radius: radius, Fill: ui.BitmapFill(m).Fit(ui.ImageFill)})
	}
	if len(size.tiles) == 1 {
		draw(b, size.tiles[0].bitmap, radius)
		return
	}
	x := func(at int) float64 { return b.X + b.W*float64(at)/float64(size.w) }
	y := func(at int) float64 { return b.Y + b.H*float64(at)/float64(size.h) }
	// The tiles meet between two pixels of the screen, or the seam would show. Their outer
	// edges are cut by the whole.
	meet := func(v float64, outer bool, out float64) float64 {
		if outer {
			return v + out
		}
		return math.Round(v*k) / k
	}
	r.Clip(b, radius, func() {
		for _, t := range size.tiles {
			x0, x1 := meet(x(t.shows.Min.X), t.shows.Min.X == 0, -1), meet(x(t.shows.Max.X), t.shows.Max.X == size.w, 1)
			y0, y1 := meet(y(t.shows.Min.Y), t.shows.Min.Y == 0, -1), meet(y(t.shows.Max.Y), t.shows.Max.Y == size.h, 1)
			if x1 <= view.X || y1 <= view.Y || x0 >= view.X+view.W || y0 >= view.Y+view.H || x1 <= x0 || y1 <= y0 {
				continue
			}
			r.Clip(ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, 0, func() {
				draw(ui.Rect{X: x(t.holds.Min.X), Y: y(t.holds.Min.Y), W: x(t.holds.Max.X) - x(t.holds.Min.X), H: y(t.holds.Max.Y) - y(t.holds.Min.Y)}, t.bitmap, 0)
			})
		}
	})
}

// glow is light of a colour around a point, fading to nothing at radius.
func glow(r *ui.Renderer, x, y, radius float64, c color.NRGBA, strength float64) {
	if strength <= 0 || radius <= 0 {
		return
	}
	core := radius * .22
	r.Shadow(ui.Rect{X: x - core, Y: y - core, W: 2 * core, H: 2 * core}, core, radius*.8, alpha(c, strength))
}

// rim is the light that catches the edge of a surface from above.
func rim(r *ui.Renderer, b ui.Rect, radius, top, foot float64) {
	r.Border(b, radius, 1, white(foot))
	more := (top - foot) / 3
	for _, down := range [3]float64{.62, .32, .1} {
		h := max(b.H*down, min(radius*down*1.4, b.H))
		r.Clip(ui.Rect{X: b.X - 1, Y: b.Y - 1, W: b.W + 2, H: h + 1}, 0, func() { r.Border(b, radius, 1, white(more)) })
	}
}

// line is text on one line, from x, centred on y. It returns its width.
func line(r *ui.Renderer, x, y float64, s string, size float64, weight int, c color.Color) float64 {
	w, _ := r.Measure(s, size, weight)
	r.Text(ui.Rect{X: x, Y: y - size*.75, W: w + 2, H: size * 1.5}, s, size, weight, c, false)
	return w
}

// fit is s, cut short with an ellipsis if it is wider than w.
func fit(r *ui.Renderer, s string, w, size float64, weight int) string {
	return cut(r, s, w, size, weight, 1)
}

// fitName is fit for a name, which loses its middle: high-contrast-light and
// high-contrast-dark are only told apart at the end.
func fitName(r *ui.Renderer, s string, w, size float64, weight int) string {
	return cut(r, s, w, size, weight, .5)
}

// cut keeps what there is room for, front of it from the start and the rest from the end.
func cut(r *ui.Renderer, s string, w, size float64, weight int, front float64) string {
	if got, _ := r.Measure(s, size, weight); got <= w {
		return s
	}
	runes := []rune(s)
	of := func(n int) string {
		head := int(math.Ceil(float64(n) * front))
		return string(runes[:head]) + "…" + string(runes[len(runes)-(n-head):])
	}
	lo, hi := 0, len(runes)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if got, _ := r.Measure(of(mid), size, weight); got <= w {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return of(lo)
}

// Declarative motion, for whole widgets.

func props() animations.Props { return animations.NewProps() }

var (
	outExpo   = animations.CubicBezier(.16, 1, .3, 1)
	springPop = animations.Spring{Stiffness: 520, Damping: 24, Mass: .8}
)

// rise is an entrance from dy below, fading in after delay seconds, and a quicker
// way out.
func rise(dy, delay float64) *ui.MotionSpec {
	return &ui.MotionSpec{
		Initial:        props().WithOpacity(0).WithY(dy),
		Animate:        props().WithOpacity(1).WithY(0),
		Exit:           props().WithOpacity(0).WithY(dy * .5),
		Transition:     animations.Transition{Duration: .62, Easing: outExpo},
		ExitTransition: animations.Transition{Duration: .2, Easing: animations.EaseIn},
		Delay:          delay,
	}
}

// slide is a panel that comes in from dx to the side, and leaves the way it came.
func slide(dx, delay float64) *ui.MotionSpec {
	return &ui.MotionSpec{
		Initial:        props().WithOpacity(0).WithTranslate(dx, 0),
		Animate:        props().WithOpacity(1).WithTranslate(0, 0),
		Exit:           props().WithOpacity(0).WithTranslate(dx, 0),
		Transition:     animations.SpringTransition(animations.Spring{Stiffness: 210, Damping: 27, Mass: 1}),
		ExitTransition: animations.Transition{Duration: .24, Easing: animations.EaseIn},
		Delay:          delay,
	}
}
