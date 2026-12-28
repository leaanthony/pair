package main

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/flow"
)

// The stage shows an image. It stands on the horizon, and its other mode is its
// reflection in the water: a press on that turns the window over to it. The image can
// also be split between two modes, or show only what changed from the image that it is
// stored as changes to.

type stageKind int

const (
	kindReflect stageKind = iota
	kindSplit
	kindChanges
)

type stage struct {
	s                *studio
	pad              *ui.PanZoom // the wheel, a pinch and dragging, over hand
	syncing          bool        // the pad is being told, and does not say
	window, hand     ui.Rect     // the window, and the part between the panels
	left, right      spring      // what the panels take of it
	kind             stageKind
	weight           [3]spring // how much of each kind shows
	fit              bool      // all of the image is in view, where the stage puts it
	actual           bool      // and at its own size, if it would be shown larger
	zoom, x, y       spring    // how large one of the image's pixels is, and where the image's corner is
	w, h             float64
	divide           spring // the split's divider, from 0 to 1 across the image
	grip             spring // the divider is held, or under the pointer
	dividing, armed  bool
	glow             spring // the reflection is under the pointer
	main, other      layer
	arrow, hand2, ew ui.Cursor
	cursor           ui.Cursor
	time             float64
	tested, broken   bool              // as in sky
	marks            []image.Rectangle // parts of the image that are ringed for a while
	marking          spring
	markLeft         float64 // seconds
}

// layer is a place for a picture, and the one that it takes the place of.
type layer struct {
	pic, old *document.Picture
	oldW     float64 // the size of the image that the old one was of
	oldH     float64
	turn     spring  // from the old one to the new
	way      float64 // -1 or 1 for another image, from above or below; 0 for another mode of the same
	next     *document.Picture
	nextWay  float64
	nextCut  bool // it takes the place of the other at once
	waiting  bool // for next's bitmap
	w, h     float64
}

const (
	stageID  = "stage"
	gap      = 5.0 // between an image and its reflection
	barSpace = 74.0
)

func newStage(s *studio) *stage {
	g := &stage{s: s, fit: true, zoom: calm(1), x: calm(0), y: calm(0), divide: snappy(.5), grip: soft(0), glow: soft(0), left: calm(0), right: calm(0), marking: soft(0),
		arrow: ui.CursorDefault, hand2: ui.CursorPointer, ew: ui.CursorEWResize}
	g.weight = [3]spring{calm(1), calm(0), calm(0)}
	g.main.turn, g.other.turn = calm(1), calm(1)
	return g
}

// show puts a picture in a layer once there is something to draw of it.
func (l *layer) show(p *document.Picture, w, h, way float64) {
	if p == l.pic && !l.waiting || l.waiting && p == l.next {
		return
	}
	l.next, l.nextWay, l.nextCut, l.waiting = p, way, false, true
	l.w, l.h = w, h
}

// cut is show for the next frame of a clip, which takes the place of the one before as it
// is. That is at once, if there is something to draw of it.
func (l *layer) cut(b *bitmaps, p *document.Picture) {
	if p == l.pic && !l.waiting || l.waiting && p == l.next {
		return
	}
	l.next, l.nextWay, l.nextCut, l.waiting = p, 0, true, true
	l.arrive(b)
}

// arrive has the next picture be the one shown, once that can be drawn.
func (l *layer) arrive(b *bitmaps) {
	if !l.waiting || l.next != nil && b.full(l.next) == nil {
		return
	}
	l.old, l.pic, l.way = l.pic, l.next, l.nextWay
	l.next, l.waiting = nil, false
	if l.turn.set(0); l.nextCut {
		l.turn.set(1)
	}
	l.turn.to = 1
}

func (l *layer) step(b *bitmaps, dt float64, reduced bool) bool {
	l.arrive(b)
	moved := l.turn.step(dt, reduced)
	if l.turn.at == 1 && l.old != nil {
		l.old = nil
	}
	return moved
}

// paint draws the layer over b.
func (l *layer) paint(r *ui.Renderer, b ui.Rect, draw func(p *document.Picture, b ui.Rect)) {
	t := smooth(l.turn.at)
	if l.old != nil && t < 1 {
		o := b
		if l.way != 0 { // another image, which had a size of its own
			k := b.W / max(1, l.w)
			o = ui.Rect{W: l.oldW * k, H: l.oldH * k}
			o.X, o.Y = b.X+(b.W-o.W)/2, b.Y+b.H-o.H-l.way*54*t
			r.WithOpacity(1-t, func() { draw(l.old, o) })
		} else {
			draw(l.old, o)
		}
	}
	if l.pic != nil && t > 0 {
		b.Y += l.way * 54 * (1 - t)
		if t < 1 {
			r.WithOpacity(t, func() { draw(l.pic, b) })
		} else {
			draw(l.pic, b)
		}
	}
}

func (g *stage) view() (paint, hands ui.Element) {
	paint = ui.NewCustom(g.paint).ID("picture").Absolute(ui.Px(0), ui.Px(0), ui.Px(0), ui.Px(0))
	paint.Widget.Inert = true
	paint = stepped(paint, g.step)
	hands = ui.NewPanZoom(ui.PanZoomOptions{Background: ui.FlowBackgroundNone, MinZoom: .01, MaxZoom: 64, OnViewportChange: g.moved}).
		Into(&g.pad).ID(stageID).Absolute(ui.Px(0), ui.Length{}, ui.Length{}, ui.Px(0))
	pan := hands.Widget.OnPointer
	hands.Widget.OnPointer = func(e ui.PointerEvent) bool { return g.pointer(e, pan) }
	label := "Picture"
	hands.Widget.Accessibility = &ui.AccessibilityOptions{Role: ui.AccessibilityImage, Label: &label}
	return paint, hands.WithBeforeLayout(func(u *ui.UI, w *ui.Widget) {
		g.window = u.Viewport
		g.left.to, g.right.to = g.s.margins()
		if !g.s.isOpen() || g.main.pic == nil && g.main.old == nil { // nothing is there to be seen moving
			g.left.set(g.left.to)
			g.right.set(g.right.to)
		}
		g.hand = ui.Rect{X: g.left.at, Y: 0, W: max(120, g.window.W-g.left.at-g.right.at), H: g.window.H}
		w.Flex.Left, w.Flex.Top, w.Flex.Width, w.Flex.Height = ui.Px(g.hand.X), ui.Px(g.hand.Y), ui.Px(g.hand.W), ui.Px(g.hand.H)
		g.place()
	})
}

// changed has the stage follow what is chosen. way is as in layer.
func (g *stage) changed(way float64) {
	s := g.s
	was := [2]float64{g.w, g.h}
	pic, other := s.picture(s.mode), s.picture(s.mirror)
	if i := s.now.Index(s.image); i >= 0 {
		if w, h := s.now.Images[i].Size(); w > 0 {
			g.w, g.h = float64(w), float64(h)
		}
	}
	if g.w == 0 {
		g.w, g.h = 1200, 750
	}
	for _, l := range []*layer{&g.main, &g.other} {
		l.oldW, l.oldH = was[0], was[1]
		if was[0] == 0 {
			l.oldW, l.oldH = g.w, g.h
		}
	}
	g.main.show(pic, g.w, g.h, way)
	g.other.show(other, g.w, g.h, way)
	if way != 0 {
		g.marks = nil
	}
	if way != 0 && was != [2]float64{g.w, g.h} {
		g.fit, g.actual = true, false
	}
	g.place()
}

// film has the stage show another frame of the same clip.
func (g *stage) film() {
	g.main.cut(g.s.pictures, g.s.picture(g.s.mode))
	g.other.cut(g.s.pictures, g.s.picture(g.s.mirror))
}

// coming says that a picture that should be there is not made yet.
func (g *stage) coming() bool { return g.main.waiting || g.other.waiting }

// fitted is where the image goes when all of it is to be seen.
func (g *stage) fitted() (zoom, x, y float64) {
	const side = 34.0
	top := under() + 4
	w, h := max(1, g.w), max(1, g.h)
	room := g.hand.H - top - g.foot()
	tall := room
	if g.kind == kindReflect {
		tall = room * .74
	} else if g.kind == kindChanges {
		tall = room - 34 // for the line that says how much
	}
	most := max(1, min(8, 260/max(w, h))) // small pictures are shown larger, but not blown up
	zoom = max(.001, min((g.hand.W-2*side)/w, tall/h, most))
	x = g.hand.X + (g.hand.W-w*zoom)/2
	y = top + (tall-h*zoom)/2
	if g.kind == kindReflect {
		// The image and as much of its reflection as shows, in the middle together.
		y = top + max(0, (room-h*zoom*1.35)*.5)
	}
	if one := 1 / g.scale(); g.actual && one < zoom { // it stands where it stood
		y += h * (zoom - one)
		zoom, x = one, g.hand.X+(g.hand.W-w*one)/2
	}
	return zoom, x, y
}

// place sends the image where it should be, and the horizon with it.
func (g *stage) place() {
	if g.window.H == 0 {
		return
	}
	zoom, x, y := g.fitted()
	horizon := .82
	if g.kind == kindReflect {
		horizon = (y + g.h*zoom + gap*.5) / g.window.H
	}
	mid := (g.hand.X + g.hand.W/2) / g.window.W
	if g.s.now.Index(g.s.image) >= 0 {
		g.s.sky.stand(max(.3, min(horizon, .93)), mid, true)
	} else {
		g.s.sky.stand(horizonOpen, mid, false)
	}
	if g.fit {
		g.zoom.to, g.x.to, g.y.to = zoom, x, y
		if g.main.pic == nil && g.main.old == nil { // nothing is there to be seen moving
			g.zoom.set(zoom)
			g.x.set(x)
			g.y.set(y)
		}
	}
	g.sync()
}

// sync tells the pad where the image is.
func (g *stage) sync() {
	if g.pad == nil {
		return
	}
	g.syncing = true
	g.pad.SetViewport(flow.Viewport{X: g.x.to - g.hand.X, Y: g.y.to - g.hand.Y, Zoom: max(.01, g.zoom.to)})
	g.syncing = false
}

// moved hears where the wheel, a pinch or a drag put the image.
func (g *stage) moved(v flow.Viewport) {
	if g.syncing || !g.s.isOpen() {
		return
	}
	least, _, _ := g.fitted()
	zoomed := math.Abs(v.Zoom-g.zoom.to) > 1e-9
	if g.fit && !zoomed || v.Zoom <= least*1.002 {
		g.fit = true
		g.place()
		return
	}
	g.goTo(v.Zoom, v.X+g.hand.X, v.Y+g.hand.Y, zoomed)
}

func (g *stage) goTo(zoom, x, y float64, gently bool) {
	// Some of the image stays in view, wherever it is dragged.
	const keep = 90
	w, h := g.w*zoom, g.h*zoom
	x = max(g.hand.X+keep-w, min(x, g.hand.X+g.hand.W-keep))
	y = max(g.hand.Y+keep-h, min(y, g.hand.Y+g.hand.H-keep-g.foot()))
	g.fit, g.actual = false, false
	g.zoom.to, g.x.to, g.y.to = zoom, x, y
	if !gently {
		g.zoom.set(zoom)
		g.x.set(x)
		g.y.set(y)
	}
	g.sync()
}

func (g *stage) setFit() {
	g.fit, g.actual = true, false
	g.place()
}

// zoomTo shows the image so that one of its pixels is as large as zoom of the screen's,
// about the middle of what is in view. It gets no smaller than the window needs, but
// for one that has fewer pixels than that: there is its own size below it.
func (g *stage) zoomTo(zoom float64) {
	k := min(zoom/g.scale(), 64)
	g.actual = false
	if fit, _, _ := g.fitted(); k <= fit*1.002 {
		g.fit, g.actual = true, k < fit*.998
		g.place()
		return
	}
	cx, cy := g.hand.X+g.hand.W/2, g.hand.Y+g.hand.H/2
	g.goTo(k, cx-(cx-g.x.to)*k/g.zoom.to, cy-(cy-g.y.to)*k/g.zoom.to, true)
}

func (g *stage) zoomBy(by float64) {
	zoom := g.shownZoom() * by
	if g.actual && by > 1 { // the next size up is all of the window
		g.actual = false
		fit, _, _ := g.fitted()
		zoom = max(zoom, fit*g.scale())
	}
	g.zoomTo(zoom)
}

// shownZoom is the zoom as people know it: at 1, a pixel of the image is a pixel of
// the screen.
func (g *stage) shownZoom() float64 { return g.zoom.to * g.scale() }

func (g *stage) scale() float64 {
	if g.s.scale > 0 {
		return g.s.scale
	}
	return 2
}

func (g *stage) setKind(k stageKind) {
	if g.kind == k {
		return
	}
	g.kind = k
	for i := range g.weight {
		if g.weight[i].to = 0; stageKind(i) == k {
			g.weight[i].to = 1
		}
	}
	if k == kindSplit {
		g.divide.set(.5)
	}
	g.place()
}

// rect is where the image is now.
func (g *stage) rect() ui.Rect {
	return ui.Rect{X: g.x.at, Y: g.y.at, W: g.w * g.zoom.at, H: g.h * g.zoom.at}
}

// mirrored is the part of the reflection that shows.
func (g *stage) mirrored() ui.Rect {
	b := g.rect()
	return ui.Rect{X: b.X, Y: b.Y + b.H + gap, W: b.W, H: max(0, min(b.H*.62, g.window.H-b.Y-b.H-gap))}
}

// mark rings some parts of the image for a while, which are in its own pixels.
func (g *stage) mark(parts []image.Rectangle) {
	if g.marks = parts; len(parts) == 0 {
		return
	}
	g.markLeft, g.marking.to = 7, 1
	g.s.redraw()
}

func (g *stage) paintMarks(r *ui.Renderer, b ui.Rect, n float64) {
	a, k := clamp01(g.marking.at), g.zoom.at
	if a < .01 {
		return
	}
	c := tint(n)
	for _, p := range g.marks {
		q := grow(ui.Rect{X: b.X + float64(p.Min.X)*k, Y: b.Y + float64(p.Min.Y)*k, W: float64(p.Dx()) * k, H: float64(p.Dy()) * k}, 5+10*(1-a))
		r.Shadow(q, 7, 18, alpha(c, .5*a))
		r.Border(q, 7, 2.5, alpha(c, a))
	}
}

func (g *stage) pointer(e ui.PointerEvent, pan func(ui.PointerEvent) bool) bool {
	x, y := e.X+g.hand.X, e.Y+g.hand.Y
	b := g.rect()
	switch e.Phase {
	case ui.PointerPress:
		g.dividing, g.armed = false, false
		if g.kind == kindSplit && b.Contains(x, y) && (g.fit || g.near(x)) {
			g.dividing = true
			g.divide.to = g.across(x)
			return true
		}
		if g.kind == kindReflect && g.mirrored().Contains(x, y) && g.turnable() {
			g.armed = true
			return true
		}
		if g.fit {
			return true
		}
	case ui.PointerMove:
		if g.dividing {
			to := g.across(x)
			g.divide.at = clamp01(g.divide.at + to - g.divide.to) // it keeps up with the pointer
			g.divide.to = to
			return true
		}
		if g.armed || g.fit {
			return true
		}
	case ui.PointerRelease:
		dividing, armed := g.dividing, g.armed
		if g.dividing, g.armed = false, false; armed && g.mirrored().Contains(x, y) {
			g.s.turnOver()
		}
		if dividing || armed {
			return true
		}
	case ui.PointerCancel:
		g.dividing, g.armed = false, false
	}
	return pan(e)
}

func (g *stage) near(x float64) bool {
	b := g.rect()
	return math.Abs(x-(b.X+b.W*g.divide.to)) < 18
}

// across is how far across the image x is, from 0 to 1.
func (g *stage) across(x float64) float64 {
	b := g.rect()
	return clamp01((x - b.X) / max(1, b.W))
}

// turnable says that there is another mode in the reflection.
func (g *stage) turnable() bool { return g.s.mirror != g.s.mode && g.s.now.Index(g.s.image) >= 0 }

func (g *stage) step(u *ui.UI, dt float64) bool {
	x, y := u.PointerPosition()
	inside := y >= under() && (u.Hovered() == stageID || u.Hovered() == stageID+"::board")
	g.cursor = g.arrow
	b := g.rect()
	g.glow.to, g.grip.to = 0, 0
	switch {
	case g.kind == kindReflect && inside && g.mirrored().Contains(x, y) && g.turnable():
		g.cursor, g.glow.to = g.hand2, 1
	case g.kind == kindSplit && (g.dividing || inside && b.Contains(x, y) && (g.fit || g.near(x))):
		g.cursor = g.ew
		if g.grip.to = 0; g.dividing || g.near(x) {
			g.grip.to = 1
		}
	case !g.fit && inside:
		g.cursor = ui.CursorGrab
	}
	if w, ok := u.Lookup(stageID); ok {
		w.CursorOverride = &g.cursor
	}
	return g.advance(dt, u.ReducedMotion)
}

func (g *stage) advance(dt float64, reduced bool) bool {
	g.time = g.s.sky.time
	if l, r := g.left.step(dt, reduced), g.right.step(dt, reduced); l || r {
		g.s.redraw() // the islands and the picture go along
	}
	if g.marking.to > 0 {
		if g.markLeft -= dt; g.markLeft <= 0 || len(g.marks) == 0 {
			g.marking.to = 0
		}
		g.s.redraw() // it has its time, moving or not
	}
	g.marking.step(dt, reduced)
	moved := g.main.step(g.s.pictures, dt, reduced)
	moved = g.other.step(g.s.pictures, dt, reduced) || moved
	for _, p := range []*spring{&g.zoom, &g.x, &g.y, &g.divide, &g.grip, &g.glow, &g.weight[0], &g.weight[1], &g.weight[2]} {
		moved = p.step(dt, reduced) || moved
	}
	return moved
}

// rippleShader draws a picture as water shows it. The picture is upside down here:
// its foot is what is nearest the horizon. params is the time, the size of the group
// in pixels, and how far the water moves things. progress is how far into the night it
// is, from .1 to .9.
const rippleShader = `
func Transition(uv vec2, progress float, params vec4, clr vec4) vec4 {
	deep := 1-uv.y
	wave := sin(deep*46/(0.22+deep)+params.x*0.9)+0.6*sin(deep*83/(0.3+deep)-params.x*1.4+uv.x*4)
	at := uv*params.yz+vec2(wave*params.w*(0.12+deep), 0)-vec2(0.5)
	base, f := floor(at)+vec2(0.5)+imageSrc0Origin(), fract(at)
	a := mix(imageSrc0At(base), imageSrc0At(base+vec2(1,0)), f.x)
	b := mix(imageSrc0At(base+vec2(0,1)), imageSrc0At(base+vec2(1,1)), f.x)
	c := mix(a, b, f.y)*(1-0.06*(1+wave)*deep)
	water := mix(vec3(0.0, 0.40, 0.46), vec3(0.05, 0.26, 0.38), clamp((progress-0.1)/0.8, 0, 1))
	c.rgb = mix(c.rgb, c.rgb*0.55+water*0.5*c.a, 0.62+0.28*deep)
	return c
}
`

func (g *stage) paint(r *ui.Renderer, win ui.Rect) {
	g.s.scale = r.Scale()
	if !g.s.isOpen() || g.s.now.Index(g.s.image) < 0 && g.main.pic == nil && g.main.old == nil {
		return
	}
	n := darkness(r.Theme)
	b := g.rect()
	near := g.whole()
	round := 9 * near
	reflect, split, changes := clamp01(g.weight[0].at), clamp01(g.weight[1].at), clamp01(g.weight[2].at)
	plain := func(p *document.Picture, b ui.Rect) { g.paintPicture(r, p, b, round, n) }

	if a := reflect * near; a > .01 && g.w > 0 {
		g.paintReflection(r, b, a, n)
	}
	r.Shadow(ui.Rect{X: b.X + 10, Y: b.Y + 14, W: b.W - 20, H: b.H - 10}, round, 40, black(lerp(.22, .5, n)*g.presence()))
	if changes > .01 {
		g.paintChanges(r, b, round, changes, n)
	}
	if changes < .99 {
		r.WithOpacity(1-changes, func() { g.main.paint(r, b, plain) })
	}
	if split > .01 {
		g.paintSplit(r, b, round, split, n)
	}
	g.paintMarks(r, b, n)
	if g.main.pic == nil && g.s.now.Index(g.s.image) >= 0 {
		g.paintMissing(r, b, n)
	}
}

// whole is 1 while all of the image shows, and 0 when it is looked at closely.
func (g *stage) whole() float64 {
	if g.fit && g.zoom.at == g.zoom.to || g.window.H == 0 {
		return 1
	}
	fit, _, _ := g.fitted()
	return clamp01(1 - (g.zoom.at/fit-1)*2.5)
}

// presence is how much of a picture is on the stage.
func (g *stage) presence() float64 {
	t := smooth(g.main.turn.at)
	switch {
	case g.main.pic != nil && g.main.old != nil:
		return 1
	case g.main.pic != nil:
		return t
	case g.main.old != nil:
		return 1 - t
	}
	return 0
}

func (g *stage) paintPicture(r *ui.Renderer, p *document.Picture, b ui.Rect, round, n float64) {
	m := g.s.pictures.full(p)
	if m == nil {
		return
	}
	if !p.Opaque() {
		g.checker(r, b, round, n)
	}
	picture(r, g.window, b, m, round)
	r.Border(b, round, 1, mix(black(.10), white(.12), n))
}

// checker is what shows through a picture that is not opaque.
func (g *stage) checker(r *ui.Renderer, b ui.Rect, round, n float64) {
	m := g.s.thumbs.get("checker", func() image.Image {
		im := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		for i := range 256 {
			a := byte(22)
			if (i%16/8+i/16/8)%2 == 0 {
				a = 0
			}
			copy(im.Pix[i*4:], []byte{128, 128, 128, a * 2})
		}
		return im
	})
	fill := ui.Paint{Color: mix(ui.RGB(0xfffdf9), ui.RGB(0x0d2136), n)}
	if m != nil {
		fill = ui.TileFill(m.sizes[0].tiles[0].bitmap).Over(fill)
	}
	_ = r.DrawSurface(b, ui.SurfaceStyle{Radius: round, Fill: fill})
}

func (g *stage) paintReflection(r *ui.Renderer, b ui.Rect, a, n float64) {
	q := g.mirrored()
	if q.H < 4 || q.W < 4 {
		return
	}
	k := r.Scale()
	snap := func(v float64) float64 { return math.Round(v*k) / k }
	q = ui.Rect{X: snap(q.X), Y: snap(q.Y), W: snap(q.W), H: snap(q.H)}
	if r.GPU() && !g.tested {
		g.tested = true
		g.broken = r.ValidateTransitionShader(&ui.TransitionShader{Name: "ripple", Source: rippleShader}) != nil
	}
	c := ui.Composition{Opacity: a * (.64 + .26*clamp01(g.glow.at)), Fade: ui.FadeEdges{Top: q.H * .96, Left: 9, Right: 9},
		Transform: ui.Transform{ScaleY: -1, OriginX: .5, OriginY: .5}}
	if r.GPU() && !g.broken {
		c.Shader = &ui.TransitionShaderEffect{Effect: ui.TransitionCustom, Progress: .1 + .8*n, Shader: &ui.TransitionShader{Name: "ripple", Source: rippleShader,
			Parameters: [4]float32{float32(g.time), float32(q.W * k), float32(q.H * k), float32(2.6 * k)}}}
	}
	// The picture hangs from the horizon, and only its foot is in the water that shows.
	_ = r.WithComposition(q, c, func() {
		foot := ui.Rect{X: q.X, Y: q.Y + q.H - b.H, W: q.W, H: b.H}
		g.other.paint(r, foot, func(p *document.Picture, b ui.Rect) { g.paintPicture(r, p, b, 9, n) })
	})
	if t := clamp01(g.glow.at) * a; t > .01 {
		name := "Turn to " + g.s.modeName(g.s.mirror)
		w, _ := r.Measure(name, 13, 620)
		p := ui.Rect{W: w + 52, H: 34}
		p.X, p.Y = b.X+b.W/2-p.W/2, q.Y+max(12, min(q.H*.3, 60))+6*(1-t)
		r.WithOpacity(t, func() {
			r.LiquidGlass(p, pane(17, n))
			rim(r, p, 17, lerp(.9, .3, n), lerp(.4, .08, n))
			_ = r.DrawIcon(ui.Rect{X: p.X + 13, Y: p.Y + 9, W: 16, H: 16}, icon(g.s.modeIcon(g.s.mirror)), ui.IconOptions{Color: r.Theme.Foreground, StrokeWidth: 2.2})
			line(r, p.X+37, p.Y+17, name, 13, 620, r.Theme.Foreground)
		})
	}
}

func (g *stage) paintSplit(r *ui.Renderer, b ui.Rect, round, a, n float64) {
	x := b.X + b.W*lerp(1, g.divide.at, a)
	right := ui.Rect{X: x, Y: b.Y - 1, W: max(0, b.X+b.W-x) + 1, H: b.H + 2}
	r.Clip(right, 0, func() {
		if g.other.pic == nil && g.turnable() {
			r.Fill(b, round, alpha(r.Theme.Muted, .94))
			s := "No " + g.s.modeName(g.s.mirror) + " picture"
			w, _ := r.Measure(s, 14, 560)
			line(r, right.X+(right.W-w)/2, b.Y+b.H/2, s, 14, 560, r.Theme.MutedForeground)
		}
		g.other.paint(r, b, func(p *document.Picture, b ui.Rect) { g.paintPicture(r, p, b, round, n) })
	})
	t := .5 + .5*clamp01(g.grip.at)
	r.Shadow(ui.Rect{X: x - 1, Y: b.Y, W: 2, H: b.H}, 1, 10, black(.5*a))
	r.Fill(ui.Rect{X: x - 1, Y: b.Y, W: 2, H: b.H}, 1, white(.95*a))
	knob := 15 + 3*clamp01(g.grip.at)
	y := min(max(b.Y+b.H/2, under()+34), g.window.H-g.foot()-66)
	k := ui.Rect{X: x - knob, Y: y - knob, W: 2 * knob, H: 2 * knob}
	top, foot, ink := hotColours(n)
	r.WithOpacity(a, func() {
		r.Shadow(ui.Rect{X: k.X + 2, Y: k.Y + 4, W: k.W - 4, H: k.H - 2}, knob, 14, black(.35+.2*t))
		shade(r, k, knob, 165, top, foot)
		rim(r, k, knob, .7, .15)
		_ = r.DrawIcon(k.Inset(knob-8), icon("move-horizontal"), ui.IconOptions{Color: ink, StrokeWidth: 2.4})
	})
	g.badge(r, b.X+12, b.Y+12, false, g.s.mode, x-b.X, a)
	g.badge(r, b.X+b.W-12, b.Y+12, true, g.s.mirror, b.X+b.W-x, a)
}

// badge names a mode in a corner of the picture, if there is room for it.
func (g *stage) badge(r *ui.Renderer, x, y float64, fromRight bool, mode int, room, a float64) {
	name := fitName(r, g.s.modeName(mode), 140, 12, 620)
	w, _ := r.Measure(name, 12, 620)
	p := ui.Rect{X: x, Y: max(y, under()+6), W: w + 40, H: 26}
	if a *= clamp01((room - p.W - 20) / 24); a < .01 {
		return
	}
	if fromRight {
		p.X -= p.W
	}
	r.WithOpacity(a, func() {
		r.Fill(p, 13, alpha(ui.RGB(0x08192c), .74))
		r.Border(p, 13, 1, white(.14))
		_ = r.DrawIcon(ui.Rect{X: p.X + 10, Y: p.Y + 6.5, W: 13, H: 13}, icon(g.s.modeIcon(mode)), ui.IconOptions{Color: white(.95), StrokeWidth: 2.3})
		line(r, p.X+29, p.Y+13, name, 12, 620, white(.95))
	})
}

// changeKey is what a picture of the changes is made from.
type changeKey struct{ pic, base *document.Picture }

// base is what the picture shown is stored as changes to, and what to call that.
func (g *stage) base() (pics []*document.Picture, first *document.Picture, name string, known bool) {
	s := g.s
	p := s.packer.done
	if p == nil || p.State != s.now {
		return nil, nil, "", false
	}
	i := s.now.Index(s.image)
	if i < 0 {
		return nil, nil, "", false
	}
	at := document.Place{Image: i, Frame: s.lines.frame, Mode: s.mode}
	from, ok := p.Base(at)
	if !ok {
		return nil, nil, "", true
	}
	if pics = s.now.Images[from.Image].At(from.Frame); p.Info.Direct {
		pics = pics[from.Mode : from.Mode+1]
	}
	return pics, pics[0], s.called(at, from), true
}

// called is what a picture is in a sentence about another one.
func (s *studio) called(at, from document.Place) string {
	im := s.now.Images[from.Image]
	switch {
	case at.Image != from.Image && im.Clip != nil:
		return fmt.Sprintf("%s, frame %d", document.Quoted(im.Name), from.Frame+1)
	case at.Image != from.Image:
		return document.Quoted(im.Name)
	case at.Frame == from.Frame:
		return "its " + s.modeName(from.Mode) + " picture"
	case at.Frame == from.Frame+1:
		return "the frame before"
	}
	return fmt.Sprintf("frame %d", from.Frame+1)
}

func (g *stage) paintChanges(r *ui.Renderer, b ui.Rect, round, a, n float64) {
	s := g.s
	pic := g.main.pic
	if pic == nil {
		return
	}
	base, first, name, known := g.base()
	if s.lines.playing && base != nil { // it would take longer than a frame lasts
		known = false
	}
	r.WithOpacity(a, func() {
		r.Fill(b, round, mix(ui.RGB(0xfffcf6), ui.RGB(0x0a1c31), n))
		dim := ui.Composition{Opacity: lerp(.3, .26, n), Filter: ui.Filter{}.WithGrayscale(1)}
		say := "Working out what changed…"
		switch {
		case !known:
			if len(s.problems) > 0 {
				say = "This shows once every image has all its pictures"
			} else if s.lines.playing {
				say = "This shows once the clip rests"
			}
		case base == nil:
			dim = ui.Composition{Opacity: 1}
			say = "Stored whole. No other image is close enough to build on"
		default:
			pics := s.now.Images[s.now.Index(s.image)].At(s.lines.frame)
			if s.packer.done.Info.Direct {
				pics = pics[s.mode : s.mode+1]
			}
			key := changeKey{pic, first}
			m := s.pictures.get(key, func() image.Image {
				changed, count := document.Changed(pics, base)
				out := pic.Show()
				if &out.Pix[0] == &pic.Pix()[0] { // it is the picture itself
					out = &image.NRGBA{Pix: append([]byte(nil), out.Pix...), Stride: out.Stride, Rect: out.Rect}
				}
				for i := range out.Pix[:len(out.Pix)/4] {
					if i >= len(changed) || !changed[i] {
						copy(out.Pix[i*4:i*4+4], "\x00\x00\x00\x00")
					}
				}
				s.post(func() { s.counts[key] = count })
				return out
			})
			if m != nil {
				defer picture(r, g.window, b, m, round)
				say = fmt.Sprintf("Only this differs from %s: %s of its pixels", name, percent(s.counts[key], pic.W*pic.H))
			}
		}
		_ = r.WithComposition(b, dim, func() { g.paintPicture(r, pic, b, round, n) })
		r.Border(b, round, 1, mix(black(.10), white(.12), n))
		say = fit(r, say, g.hand.W-40, 13, 560)
		w, _ := r.Measure(say, 13, 560)
		y := min(b.Y+b.H+24, g.window.H-g.foot()-14)
		p := ui.Rect{X: g.hand.X + (g.hand.W-w)/2 - 14, Y: y - 14, W: w + 28, H: 28}
		r.Fill(p, 14, alpha(r.Theme.Background, .72))
		line(r, p.X+14, y, say, 13, 560, r.Theme.Foreground)
	})
}

// paintMissing draws the place of a picture that an image does not have yet.
func (g *stage) paintMissing(r *ui.Renderer, b ui.Rect, n float64) {
	a := smooth(g.main.turn.at)
	r.Fill(b, 12, alpha(mix(ui.RGB(0xfffaf1), ui.RGB(0x0a1f38), n), .82*a))
	dashed(r, b, 12, alpha(tint(n), .8*a), 0)
}

// dashed is a dashed outline, which marches as offset changes.
func dashed(r *ui.Renderer, b ui.Rect, radius float64, c color.NRGBA, offset float64) {
	const on, off = 9, 8
	b = b.Inset(1)
	var p [][2]float64
	corner := func(x, y, from float64) {
		for i := range 7 {
			s, c := math.Sincos(from + float64(i)/6*math.Pi/2)
			p = append(p, [2]float64{x + radius*c, y + radius*s})
		}
	}
	corner(b.X+b.W-radius, b.Y+radius, -math.Pi/2)
	corner(b.X+b.W-radius, b.Y+b.H-radius, 0)
	corner(b.X+radius, b.Y+b.H-radius, math.Pi/2)
	corner(b.X+radius, b.Y+radius, math.Pi)
	p = append(p, p[0])
	seen := float64(c.A) / 255
	c.A = 255
	r.WithOpacity(seen, func() { // as one, or its pieces would show where they meet
		r.StrokeDashed(p, 2, c, []float64{on, off}, offset)
	})
}
