package main

import (
	"fmt"
	"slices"

	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// segments is a row of choices, to go on a pane of glass. The light behind the chosen one
// stretches as it goes to another: the end in front leads.
type segments struct {
	id, label string
	height    float64
	items     func() []segment
	chosen    func() int
	choose    func(int)
	room      func() float64 // the most width there is
	shown     []segment      // as arranged
	spans     []ui.Rect      // of each, from the pane's corner
	over      []spring
	left      spring
	right     spring
	width     float64
	hover     int
	pressed   int
	settled   bool // the light has a place to move from
	at        ui.Rect
	u         *ui.UI
	compact   int         // 1: those not chosen are only icons, 2: all of them are
	tall      bool        // the icons are over the words
	terse     func() int  // how compact it is at the least. nil if it can have all words
	glass     func() bool // it is on glass. nil if it never is

	below    bool   // the hints go under the switch, not over it
	hint     spring // what an icon under the pointer is called
	hintText string
	hintX    float64
	hintIn   float64 // seconds until it comes
}

const hintDelay = .45

type segment struct {
	text, icon string
	say        string  // what it is called, if it shows no text
	button     bool    // it does something, and is never the chosen one
	least      float64 // the narrowest it may be, for text that changes,
	most       float64 // and the widest, for text of any length. 0 is as wide as it needs
}

const segmentText, tallText, segmentWeight = 13.0, 11.5, 600

const wordless = 44 // how wide one is that has its icon over a word, without that

func newSegments(id, label string, height float64) *segments {
	return &segments{id: id, label: label, height: height, left: snappy(0), right: snappy(0), hint: soft(0), hover: -1, pressed: -1, chosen: func() int { return -1 }}
}

// island is the switch on a pane of its own over the stage. e is the switch, or what it
// is in.
func (g *segments) island(s *studio, e ui.Element) ui.Element {
	return glassy(g.id+"-back", ui.FlexRow(e).ID(g.id+"-island").NoShrink(), g.height/2, s.thicker(g.height/2), g.paintHint)
}

// groove is the switch let into the bar.
func (g *segments) groove(e ui.Element) ui.Element {
	return behind(g.id+"-back", ui.FlexRow(e).ID(g.id+"-island").NoShrink(), func(r *ui.Renderer, b ui.Rect) {
		n := darkness(r.Theme)
		r.Fill(b, b.H/2, veil(n, .07))
		r.Border(b, b.H/2, 1, veil(n, .06))
		g.paintHint(r, b)
	})
}

func (g *segments) element() ui.Element {
	e := ui.NewCustomElement(g, ui.CustomElementOptions{Focusable: true,
		Accessibility: &ui.AccessibilityOptions{Role: ui.AccessibilityTabList, Label: &g.label, Children: g}}).ID(g.id).
		Height(ui.Px(g.height)).NoShrink()
	e = e.WithBeforeLayout(func(u *ui.UI, w *ui.Widget) {
		g.u = u
		g.arrange(u)
		w.Flex.Width = ui.Px(g.width)
	})
	return stepped(e, g.step)
}

// onlyIcon says that an item shows no text.
func (g *segments) onlyIcon(i int) bool {
	it := g.shown[i]
	return it.text == "" || it.icon != "" && (g.compact == 2 || g.compact == 1 && i != g.chosen())
}

// arrange works out how wide each one is. If there is not enough room, those not
// chosen are only icons, and then all of them.
func (g *segments) arrange(u *ui.UI) {
	g.shown = g.items()
	chosen, limit := g.chosen(), 1e6
	if g.room != nil {
		limit = g.room()
	}
	const pad = 4
	inner := g.height - 2*pad
	wide := func(i int) float64 {
		it := g.shown[i]
		switch {
		case g.tall && g.onlyIcon(i):
			return wordless
		case g.tall:
			w := max(it.least, textWidth(u, it.text, tallText, segmentWeight)+16)
			if it.most > 0 {
				w = min(w, it.most)
			}
			return w
		case g.onlyIcon(i):
			return max(it.least, inner+4)
		}
		w := textWidth(u, it.text, segmentText, segmentWeight) + inner*.86
		if it.icon != "" {
			w += 22
		}
		return max(it.least, w)
	}
	least := 0
	if g.terse != nil {
		least = g.terse()
	}
	for g.compact = least; g.compact < 3; g.compact++ {
		x := float64(pad)
		g.spans = g.spans[:0]
		for i := range g.shown {
			w := wide(i)
			g.spans = append(g.spans, ui.Rect{X: x, Y: pad, W: w, H: inner})
			x += w
		}
		if g.width = x + pad; g.width <= limit || g.compact == 2 {
			break
		}
	}
	if g.width > limit && limit > 2*pad { // still too wide: all narrower
		k := (limit - 2*pad) / (g.width - 2*pad)
		x := float64(pad)
		for i := range g.spans {
			g.spans[i].X, g.spans[i].W = x, g.spans[i].W*k
			x += g.spans[i].W
		}
		g.width = limit
	}
	for len(g.over) < len(g.shown) {
		g.over = append(g.over, soft(0))
	}
	if chosen >= 0 && chosen < len(g.spans) {
		s := g.spans[chosen]
		g.left.to, g.right.to = s.X, s.X+s.W
		if !g.settled {
			g.left.set(s.X)
			g.right.set(s.X + s.W)
			g.settled = true
		}
	}
}

func (g *segments) step(u *ui.UI, dt float64) bool {
	was := g.hover
	g.hover = -1
	if b, ok := u.Bounds(g.id); ok && u.Hovered() == g.id {
		x, _ := u.PointerPosition()
		g.hover = g.which(x - b.X)
	}
	moved := g.stepHint(dt, g.hover != was, u.ReducedMotion)
	for i := range g.over {
		if g.over[i].to = 0; i == g.hover {
			g.over[i].to = 1
		}
		moved = g.over[i].step(dt, u.ReducedMotion) || moved
	}
	// The end in front is quicker.
	quick, slow := 460.0, 210.0
	if g.left.to > g.left.at {
		g.left.stiff, g.right.stiff = slow, quick
	} else {
		g.left.stiff, g.right.stiff = quick, slow
	}
	g.left.damp, g.right.damp = 30, 30
	moved = g.left.step(dt, u.ReducedMotion) || moved
	return g.right.step(dt, u.ReducedMotion) || moved
}

func (g *segments) stepHint(dt float64, another, reduced bool) bool {
	if another && g.hint.to == 0 {
		g.hintIn = hintDelay
	}
	waiting := false
	if i := g.hover; i < 0 || i >= len(g.shown) || !g.onlyIcon(i) {
		g.hint.to = 0
	} else if g.hintIn > 0 {
		g.hintIn -= dt
		waiting = true
	} else {
		it := g.shown[i]
		if g.hintText = it.say; it.say == "" {
			g.hintText = it.text
		}
		g.hintX = g.spans[i].X + g.spans[i].W/2
		g.hint.to = 1
	}
	return g.hint.step(dt, reduced) || waiting
}

// which is the item at x from the pane's left, or -1.
func (g *segments) which(x float64) int {
	return slices.IndexFunc(g.spans, func(s ui.Rect) bool { return x >= s.X && x < s.X+s.W })
}

func (*segments) Measure(ui.ElementConstraints) ui.ElementSize { return ui.ElementSize{} }
func (*segments) Layout(ui.ElementSize)                        {}

func (g *segments) Paint(r *ui.Renderer, c ui.CustomPaintContext) {
	b := c.Bounds
	g.at = b
	if g.tall {
		g.paintTall(r, b, c.State.Focused)
		return
	}
	n := darkness(r.Theme)
	round := b.H / 2
	chosen := g.chosen()
	inkOn := r.Theme.Foreground
	if chosen >= 0 && chosen < len(g.spans) {
		top, foot, on := hotColours(n)
		inkOn = on
		s := g.spans[chosen]
		light := ui.Rect{X: b.X + g.left.at, Y: b.Y + s.Y, W: g.right.at - g.left.at, H: s.H}
		r.Clip(b, round, func() { // or it would end at the corners around the pane
			r.Shadow(ui.Rect{X: light.X + 3, Y: light.Y + 4, W: light.W - 6, H: light.H - 4}, light.H/2, 12, alpha(foot, .4))
		})
		shade(r, light, light.H/2, 165, top, foot)
		rim(r, light, light.H/2, .55, .08)
	}
	for i, it := range g.shown {
		if i >= len(g.spans) {
			break
		}
		s := g.spans[i]
		at := ui.Rect{X: b.X + s.X, Y: b.Y + s.Y, W: s.W, H: s.H}
		mid := at.X + at.W/2
		// The ink changes as the light goes under it, not when it is chosen.
		lit := 0.0
		if chosen >= 0 {
			lit = clamp01((min(mid+8, b.X+g.right.at) - max(mid-8, b.X+g.left.at)) / 16)
		}
		if over := g.over[i].at * (1 - lit); over > .01 {
			r.Fill(at, at.H/2, veil(n, .08*over))
		}
		ink := mix(mix(r.Theme.MutedForeground, r.Theme.Foreground, .4+.6*g.over[i].at), inkOn, lit)
		text, wide := it.text, 0.0
		if g.onlyIcon(i) {
			text = ""
		}
		if text != "" {
			wide, _ = r.Measure(text, segmentText, segmentWeight)
			if room := at.W - at.H*.5; it.icon == "" && wide > room {
				text = fitName(r, text, room, segmentText, segmentWeight)
				wide, _ = r.Measure(text, segmentText, segmentWeight)
			}
		}
		total := wide
		if it.icon != "" {
			if total += 15; text != "" {
				total += 7
			}
		}
		x := mid - total/2
		if it.icon != "" {
			_ = r.DrawIcon(ui.Rect{X: x, Y: at.Y + at.H/2 - 7.5, W: 15, H: 15}, icon(it.icon), ui.IconOptions{Color: ink, StrokeWidth: 2.2})
			x += 22
		}
		if text != "" {
			line(r, x, at.Y+at.H/2, text, segmentText, segmentWeight, ink)
		}
	}
	if c.State.Focused {
		r.Border(b.Inset(1), round-1, 2, r.Theme.Ring)
	}
}

// paintTall has the icons over the words. There are several of these in a row, so the light is
// a quiet one.
func (g *segments) paintTall(r *ui.Renderer, b ui.Rect, focused bool) {
	n, chosen := darkness(r.Theme), g.chosen()
	const round = 14
	glass := g.glass != nil && g.glass()
	if chosen >= 0 && chosen < len(g.spans) {
		s := g.spans[chosen]
		if at := (ui.Rect{X: b.X + g.left.at, Y: b.Y + s.Y, W: g.right.at - g.left.at, H: s.H}); glass {
			bubble(r, at, round)
		} else {
			r.Fill(at, round, alpha(tint(n), .15))
			r.Border(at, round, 1, alpha(tint(n), .4))
		}
	}
	for i, it := range g.shown {
		if i >= len(g.spans) {
			break
		}
		s := g.spans[i]
		at := ui.Rect{X: b.X + s.X, Y: b.Y + s.Y, W: s.W, H: s.H}
		mid, lit := at.X+at.W/2, 0.0
		if chosen >= 0 {
			lit = clamp01((min(mid+8, b.X+g.right.at) - max(mid-8, b.X+g.left.at)) / 16)
		}
		over := g.over[i].at * (1 - lit)
		if over > .01 {
			r.Fill(at, round, veil(n, .06*over))
		}
		sign := mix(mix(r.Theme.MutedForeground, r.Theme.Foreground, .5+.5*over), r.Theme.Primary, lit)
		ink := mix(r.Theme.MutedForeground, r.Theme.Foreground, max(lit, .15+.6*over))
		if glass {
			ink = mix(r.Theme.MutedForeground, r.Theme.Foreground, max(lit, .65+.35*over))
		}
		if g.onlyIcon(i) {
			_ = r.DrawIcon(ui.Rect{X: mid - 11, Y: at.Y + at.H/2 - 11, W: 22, H: 22}, icon(it.icon), ui.IconOptions{Color: sign, StrokeWidth: 1.9})
			continue
		}
		_ = r.DrawIcon(ui.Rect{X: mid - 11, Y: at.Y + 7, W: 22, H: 22}, icon(it.icon), ui.IconOptions{Color: sign, StrokeWidth: 1.9})
		text := it.text
		if it.most > 0 {
			text = fitName(r, text, at.W-14, tallText, segmentWeight)
		}
		wide, _ := r.Measure(text, tallText, segmentWeight)
		line(r, mid-wide/2, at.Y+at.H-13, text, tallText, segmentWeight, ink)
	}
	if focused {
		r.Border(b.Inset(1), round+3, 2, r.Theme.Ring)
	}
}

// paintHint is on the pane behind, since nothing paints outside its own bounds.
func (g *segments) paintHint(r *ui.Renderer, b ui.Rect) {
	t, n := clamp01(g.hint.at), darkness(r.Theme)
	if t < .01 {
		return
	}
	const size, weight = 12.5, 560
	wide, _ := r.Measure(g.hintText, size, weight)
	at := ui.Rect{W: wide + 22, H: 28, Y: b.Y - 40 + 5*(1-t)}
	if g.below {
		at.Y = b.Y + b.H + 14 - 5*(1-t)
	}
	at.X = max(b.X-glassRoom+6, min(b.X+g.hintX-at.W/2, b.X+b.W+glassRoom-6-at.W))
	r.WithOpacity(t, func() {
		r.Shadow(ui.Rect{X: at.X + 4, Y: at.Y + 5, W: at.W - 8, H: at.H - 4}, 9, 16, black(lerp(.26, .55, n)))
		r.Fill(at, 9, r.Theme.Popover)
		rim(r, at, 9, lerp(.95, .3, n), lerp(.45, .08, n))
		line(r, at.X+11, at.Y+at.H/2, g.hintText, size, weight, r.Theme.PopoverForeground)
	})
}

func (g *segments) press(i int) bool {
	if i < 0 || i >= len(g.shown) {
		return false
	}
	g.hint.to, g.hintIn = 0, 1e9 // it has been found; the next one has a hint again
	g.choose(i)
	return true
}

func (g *segments) HandleEvent(c ui.CustomElementContext, e ui.CustomElementEvent) bool {
	switch e.Kind {
	case ui.CustomPointer:
		i := g.which(e.Pointer.X)
		switch e.Pointer.Phase {
		case ui.PointerPress:
			g.pressed = i
			if i >= 0 && !g.shown[i].button {
				g.press(i)
			}
		case ui.PointerRelease:
			if i >= 0 && i == g.pressed && g.shown[i].button && e.Pointer.Y >= 0 && e.Pointer.Y < g.height {
				g.press(i)
			}
			g.pressed = -1
			g.u.Blur() // as with pill
		case ui.PointerCancel:
			g.pressed = -1
		}
		c.Invalidate()
		return true
	case ui.CustomKeyDown:
		by := map[ui.Key]int{ui.KeyLeft: -1, ui.KeyRight: 1}[e.Key]
		if by == 0 || e.Modifiers != (ui.Modifiers{}) {
			return false
		}
		for i := g.chosen() + by; i >= 0 && i < len(g.shown); i += by {
			if !g.shown[i].button {
				return g.press(i)
			}
		}
		return true
	}
	return false
}

func (g *segments) AccessibilityChildren() []ui.AccessibilityChild {
	var out []ui.AccessibilityChild
	for i, it := range g.shown {
		if i >= len(g.spans) {
			break
		}
		s := g.spans[i]
		n := ui.AccessibilityNode{Role: ui.AccessibilityTab, Name: it.text + it.say, Bounds: ui.Rect{X: g.at.X + s.X, Y: g.at.Y + s.Y, W: s.W, H: s.H},
			PositionInSet: i + 1, SetSize: len(g.shown), Selected: ui.AccessibilityFalse, Actions: ui.AccessibilityActivate | ui.AccessibilitySelect}
		if it.button {
			n.Role, n.Selected = ui.AccessibilityButton, ""
		} else if i == g.chosen() {
			n.Selected = ui.AccessibilityTrue
		}
		out = append(out, ui.AccessibilityChild{Key: fmt.Sprint(i), Node: n})
	}
	return out
}

func (g *segments) PerformAccessibilityChildRequest(key string, _ ui.AccessibilityRequest) bool {
	var i int
	if _, err := fmt.Sscan(key, &i); err != nil {
		return false
	}
	return g.press(i)
}
