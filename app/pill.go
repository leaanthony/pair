package main

import (
	"image/color"

	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/animations"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"
)

// The buttons: pills that light up under the pointer. The hot one is what the window
// is for: a gradient, with a gleam that crosses it as the pointer arrives.

type pillKind uint8

const (
	quiet pillKind = iota // glass
	hot
	bare    // an icon or a word with nothing behind it until the pointer is over it
	closing // bare, and red under the pointer
	halt    // red, with the sign for the end of a recording
)

// face is what a pill shows now. Some change with the document.
type face struct {
	text, icon string
	kind       pillKind
	round      float64 // its corners, if they are not as round as can be
	off        bool    // it can't be pressed
	says       bool    // it is not to be pressed: it says how things are
	spin       bool    // its icon turns, for work going on
}

func icon(name string) lucide.Icon { i, _ := lucide.Lookup(name); return i }

const pillWeight = 620

func pillSize(h float64) float64 {
	if h >= 42 {
		return 15
	}
	return 13
}

// pill is a button h high, and as wide as its text needs if w is 0. A press of the
// pointer does not leave the focus on it, so the keys stay with the list of images.
func pill(id string, w, h float64, look func() face, press func()) ui.Element {
	first, size := look(), pillSize(h)
	var host *ui.UI
	e := ui.Button(first.text).ID(id).Height(ui.Px(h)).NoShrink().FontSize(size).Weight(pillWeight).OnClick(func() {
		if now := look(); !now.off && !now.says {
			if host != nil && host.Hovered() == id {
				host.Blur()
			}
			press()
		}
	})
	wide := 0.0
	e = e.WithBeforeLayout(func(u *ui.UI, b *ui.Widget) {
		now := look()
		host = u
		b.Text, b.Disabled = now.text, now.off || now.says
		if wide = w; w == 0 {
			if wide = h; now.text != "" {
				wide = textWidth(u, now.text, size, pillWeight) + h*.92
				if now.icon != "" {
					wide += size + 10
				}
			}
		}
		b.Flex.Width = ui.Px(wide)
	})
	return dress(e, id, size, look)
}

// panelPill is a pill for the panels, with corners like those of what else is in them.
func panelPill(id string, w, h float64, look func() face, press func()) ui.Element {
	return pill(id, w, h, func() face {
		now := look()
		now.round = inner
		return now
	}, press)
}

// dress has a button look like a pill. It stays lit while a menu of its own is open.
func dress(e ui.Element, id string, size float64, look func() face) ui.Element {
	over, turn := soft(0), 0.0
	over.stiff, over.damp = 260, 30
	e.Widget.PaintControl = func(r *ui.Renderer, b *ui.Widget, s ui.ControlState) bool {
		at := b.Bounds
		if s.Pressed && b.Motion == nil {
			at = at.Inset(1)
		}
		paintPill(r, at, look(), size, over.at, turn, s.Focused)
		return true
	}
	e = stepped(e, func(u *ui.UI, dt float64) bool {
		now := look()
		if over.to = 0; (u.Hovered() == id || u.SelectOpen(id)) && !now.off && !now.says {
			over.to = 1
		}
		moved := over.step(dt, u.ReducedMotion)
		if now.spin && !u.ReducedMotion {
			turn += dt * 5
			moved = true
		}
		return moved
	})
	return e.WithMotion(&ui.MotionSpec{Animate: props().WithScale(1), WhileTap: props().WithScale(.95), Transition: animations.SpringTransition(springPop)})
}

// flat is a pill for a small window. The others give way when they are pressed, which needs a
// shader of its own, and Windows would compile it just then.
func flat(e ui.Element) ui.Element { return e.WithMotion(nil) }

// still is a pill that always looks the same.
func still(text, icon string, kind pillKind) func() face {
	return func() face { return face{text: text, icon: icon, kind: kind} }
}

func paintPill(r *ui.Renderer, b ui.Rect, now face, size, over, turn float64, focused bool) {
	n, t, round := darkness(r.Theme), clamp01(over), b.H/2
	if now.round > 0 {
		round = now.round
	}
	ink := r.Theme.Foreground
	paint := func() {
		switch now.kind {
		case hot:
			top, foot, on := hotColours(n)
			ink = on
			r.Shadow(ui.Rect{X: b.X + 4, Y: b.Y + 5, W: b.W - 8, H: b.H - 4}, round, 16+12*t, alpha(foot, .34+.26*t))
			slant(r, b, round, 165, mix(top, white(1), .16*t), mix(foot, top, .3*t))
			if over > .01 && over < .99 { // the gleam, on its way across
				r.Clip(b, round, func() {
					x := b.X + b.W*(-.25+1.5*over)
					r.Shadow(ui.Rect{X: x - 5, Y: b.Y - 12, W: 10, H: b.H + 24}, 5, 24, white(.6*(1-t*.5)))
				})
			}
			rim(r, b, round, .6, .08)
		case quiet:
			r.Fill(b, round, mix(white(.46+.3*t), white(.075+.08*t), n))
			rim(r, b, round, lerp(.9, .24+.14*t, n), lerp(.5, .06, n))
			if n < .5 {
				r.Border(b, round, 1, veil(n, .07*(1-2*n)))
			}
		case bare:
			r.Fill(b, round, veil(n, .09*t))
			ink = mix(r.Theme.MutedForeground, ink, .35+.65*t)
		case closing:
			r.Fill(b, round, alpha(red, t))
			ink = mix(mix(r.Theme.MutedForeground, ink, .35), white(1), t)
		case halt:
			r.Fill(b, round, mix(red, white(1), .14*t))
			sign := b.Inset(b.H * .32)
			r.Fill(sign, 3, white(1))
		}
		sign := ink
		if now.says {
			sign = tint(n)
		}
		mark, wide := size+3, 0.0
		if now.text != "" {
			wide, _ = r.Measure(now.text, size, pillWeight)
		}
		total := wide
		if now.icon != "" {
			if total += mark; now.text != "" {
				total += 7
			}
		}
		x := b.X + (b.W-total)/2
		if now.icon != "" {
			at := ui.Rect{X: x, Y: b.Y + b.H/2 - mark/2, W: mark, H: mark}
			draw := func() { _ = r.DrawIcon(at, icon(now.icon), ui.IconOptions{Color: sign, StrokeWidth: 2.1}) }
			if now.spin {
				_ = r.WithComposition(at, ui.Composition{Opacity: 1, Transform: ui.Transform{Rotation: turn, OriginX: .5, OriginY: .5}}, draw)
			} else {
				draw()
			}
			x += mark + 7
		}
		if now.text != "" {
			line(r, x, b.Y+b.H/2, now.text, size, pillWeight, ink)
		}
	}
	if now.off {
		r.WithOpacity(.42, paint)
	} else {
		paint()
	}
	if focused {
		r.Border(grow(b, 3), round+3, 2, r.Theme.Ring)
	}
}

var red = ui.RGB(0xe03a34)

func hotColours(n float64) (top, foot, ink color.NRGBA) {
	return turning(ui.RGB(0xee8420), ui.RGB(0xff9a4a), ui.RGB(0xffe16a), n), turning(ui.RGB(0xbb5302), ui.RGB(0xe0602a), ui.RGB(0xfbb905), n),
		mix(ui.RGB(0xffffff), ui.RGB(0x10233a), n)
}

// textWidth is how wide text is on one line.
func textWidth(u *ui.UI, s string, size float64, weight int) float64 {
	if u != nil && u.MeasureWidget != nil {
		w, _ := u.MeasureWidget(&ui.Widget{Kind: ui.TextKind, Text: s, Size: size, Weight: weight})
		return w
	}
	return float64(len([]rune(s))) * size * .56 // no window: in a test
}
