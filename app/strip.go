package main

import (
	"fmt"
	"math"
	"strconv"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// strip is the list of the file's images. Dragging one up or down moves it in the
// order, and the others make room. Only the rows in view are painted, so a file of
// thousands costs what a screenful does.
type strip struct {
	s        *studio
	rows     map[int]*row // by image ID: those in view, or on their way
	gone     []*row       // taken out, and fading
	scroll   spring
	top, end spring // the light behind the image shown
	lit      spring
	none     spring // the list is empty
	drag     dragging
	over     int // the image under the pointer, or 0
	at       ui.Rect
	seen     float64 // how much the scroll bar shows
	quiet    float64 // seconds since the last scroll
}

// row is how an image's place in the list looks now.
type row struct {
	image  document.Image
	y      spring // from the top of the list
	in     spring // 0 before it is there, 1 once it is
	wait   float64
	over   spring
	lift   spring // raised, in the hand
	shown  spring // its small picture, over the one before
	small  *sheet
	before *sheet
	target bool // it has a place
}

type dragging struct {
	id     int     // 0 for none
	on     bool    // it has moved enough to be a drag
	grab   float64 // where in the row it was taken
	startY float64
	y      float64 // of the pointer, from the top of the list's pane
}

const (
	rowHeight = 62.0
	thumbW    = 66.0
	thumbH    = 44.0
	stripID   = "images"
)

func newStrip(s *studio) *strip {
	return &strip{s: s, rows: map[int]*row{}, scroll: snappy(0), top: snappy(0), end: snappy(0), lit: soft(0), none: soft(0)}
}

func (g *strip) view() ui.Element {
	label := "Images"
	list := ui.NewCustomElement(g, ui.CustomElementOptions{Focusable: true,
		Accessibility: &ui.AccessibilityOptions{Role: ui.AccessibilityList, Label: &label, Children: g}}).ID(stripID).
		Grow(1).Basis(ui.Px(0)).Width(ui.Percent(100))
	// The column is there because a menu gives a custom element no room of its own.
	menu := ui.NewContextMenu(ui.ContextMenuProps{OnAction: g.act},
		ui.FlexColumn(stepped(list, g.step)).ID("images-room").Grow(1).Height(ui.Percent(100))).ID("image-menu").
		Grow(1).Basis(ui.Px(0)).MinHeight(ui.Px(0))
	menu.Widget.OptionsAt = func(x, y float64) []ui.SelectOption {
		im, ok := g.under(y - g.at.Y)
		if !ok {
			return []ui.SelectOption{{Value: "add", Label: "Add Images…"}}
		}
		g.s.choose(im.ID)
		i, n := g.s.now.Index(im.ID), len(g.s.now.Images)
		return []ui.SelectOption{
			{Value: "rename", Label: "Rename…"},
			{Value: "export", Label: "Export PNGs…"},
			{Kind: ui.MenuSeparator},
			{Value: "up", Label: "Move Up", Disabled: i == 0},
			{Value: "down", Label: "Move Down", Disabled: i == n-1},
			{Value: "first", Label: "Move to the Top", Disabled: i == 0},
			{Kind: ui.MenuSeparator},
			{Value: "remove", Label: "Remove", Variant: ui.Destructive},
		}
	}
	return menu
}

func (g *strip) act(what string) {
	s, id := g.s, g.s.image
	i := s.now.Index(id)
	switch what {
	case "add":
		s.addImages()
	case "rename":
		s.rename()
	case "export":
		s.exportImage(id)
	case "up":
		s.move(id, i-1)
	case "down":
		s.move(id, i+1)
	case "first":
		s.move(id, 0)
	case "remove":
		s.remove(id)
	}
}

// changed has the rows follow a change of the document. In a file that has just been
// opened, they all come in.
func (g *strip) changed(was *document.State, opened bool) {
	now := g.s.now
	index := make(map[int]int, len(now.Images))
	for i, im := range now.Images {
		index[im.ID] = i
	}
	if opened {
		g.rows, g.gone = map[int]*row{}, nil
		g.scroll.set(0)
		g.lit.set(0)
	}
	for id, w := range g.rows {
		if _, ok := index[id]; !ok {
			w.in.to = 0
			g.gone = append(g.gone, w)
			delete(g.rows, id)
		}
	}
	for i, im := range now.Images {
		isNew := opened || was.Index(im.ID) < 0
		if w := g.rows[im.ID]; w != nil {
			w.image = im
		} else if isNew && len(g.rows) < 60 {
			w := g.newRow(im, i)
			w.in.set(0)
			w.in.to = 1
			w.wait = .035 * float64(len(g.rows)%16)
			if opened {
				w.wait += .22
			}
			g.rows[im.ID] = w
		}
		if i > 200 && !isNew {
			break // far out of view, and nothing to do for it
		}
	}
	g.arrange()
	g.reveal(g.s.image)
}

func (g *strip) newRow(im document.Image, i int) *row {
	w := &row{image: im, y: soft(float64(i) * rowHeight), in: soft(1), over: soft(0), lift: lively(0), shown: soft(0), target: true}
	w.over.stiff, w.over.damp = 260, 30
	return w
}

// arrange sets where each row is going.
func (g *strip) arrange() {
	images := g.s.now.Images
	from, to := -1, -1
	if g.drag.on {
		from = g.s.now.Index(g.drag.id)
		to = g.landing()
	}
	for i, im := range images {
		w := g.rows[im.ID]
		if w == nil {
			continue
		}
		at := i
		switch {
		case from < 0:
		case i == from:
			at = to
		case from < i && i <= to:
			at--
		case to <= i && i < from:
			at++
		}
		w.y.to = float64(at) * rowHeight
	}
	i := g.s.now.Index(g.s.image)
	if i == from && from >= 0 {
		i = to
	}
	if g.lit.to = 0; i >= 0 {
		g.top.to, g.end.to = float64(i)*rowHeight, float64(i+1)*rowHeight
		if g.lit.at == 0 {
			g.top.set(g.top.to)
			g.end.set(g.end.to)
		}
		g.lit.to = 1
	}
	g.scroll.to = g.within(g.scroll.to)
}

// landing is the place in the order where the row in the hand would go.
func (g *strip) landing() int {
	y := g.drag.y - g.drag.grab + g.scroll.at
	return max(0, min(int(math.Round(y/rowHeight)), len(g.s.now.Images)-1))
}

func (g *strip) within(y float64) float64 {
	return max(0, min(y, float64(len(g.s.now.Images))*rowHeight+10-g.at.H))
}

// reveal scrolls to an image.
func (g *strip) reveal(id int) {
	i := g.s.now.Index(id)
	if i < 0 || g.at.H == 0 {
		return
	}
	y := float64(i) * rowHeight
	g.scroll.to = g.within(max(min(g.scroll.to, y-8), y+rowHeight+8-g.at.H))
}

func (g *strip) step(u *ui.UI, dt float64) bool {
	reduced := u.ReducedMotion
	g.over = 0
	if u.Hovered() == stripID && !g.drag.on {
		_, y := u.PointerPosition()
		if im, ok := g.under(y - g.at.Y); ok {
			g.over = im.ID
		}
	}
	return g.advance(dt, reduced)
}

func (g *strip) advance(dt float64, reduced bool) bool {
	moved := false
	if g.drag.on {
		// Held near an end, the list goes that way.
		const edge = 40
		if by := g.drag.y - edge; by < 0 {
			g.scroll.to = g.within(g.scroll.to + by*12*dt)
			moved = true
		} else if by := g.drag.y - (g.at.H - edge); by > 0 {
			g.scroll.to = g.within(g.scroll.to + by*12*dt)
			moved = true
		}
		g.arrange()
	}
	moved = g.scroll.step(dt, reduced) || moved
	quick, slow := 480.0, 230.0
	if g.top.to > g.top.at {
		g.top.stiff, g.end.stiff = slow, quick
	} else {
		g.top.stiff, g.end.stiff = quick, slow
	}
	g.top.damp, g.end.damp = 32, 32
	moved = g.top.step(dt, reduced) || moved
	moved = g.end.step(dt, reduced) || moved
	moved = g.lit.step(dt, reduced) || moved
	if g.none.to = 0; len(g.s.now.Images) == 0 && g.s.doc != nil {
		g.none.to = 1
	}
	moved = g.none.step(dt, reduced) || moved
	for id, w := range g.rows {
		w.over.to, w.lift.to = 0, 0
		if id == g.over {
			w.over.to = 1
		}
		if g.drag.on && id == g.drag.id {
			w.lift.to = 1
			w.y.set(g.drag.y - g.drag.grab + g.scroll.at)
		}
		still := !w.step(dt, reduced)
		moved = moved || !still
		if y := w.y.at - g.scroll.at; still && (y < -4*rowHeight || y > g.at.H+4*rowHeight) {
			delete(g.rows, id)
		}
	}
	left := g.gone[:0]
	for _, w := range g.gone {
		if w.step(dt, reduced); w.in.at > .01 {
			left = append(left, w)
			moved = true
		}
	}
	clear(g.gone[len(left):])
	g.gone = left
	if g.scroll.vel != 0 || g.scroll.at != g.scroll.to {
		g.quiet = 0
	}
	g.quiet += dt
	want := 0.0
	if g.quiet < 1 {
		want = 1
	}
	if g.seen != want {
		g.seen += max(-dt*3, min(dt*8, want-g.seen))
		if math.Abs(g.seen-want) < .01 {
			g.seen = want
		}
		moved = true
	}
	return moved || g.quiet < 1
}

func (w *row) step(dt float64, reduced bool) bool {
	if w.wait > 0 && !reduced {
		w.wait -= dt
		return true
	}
	w.wait = 0
	moved := false
	for _, p := range []*spring{&w.y, &w.in, &w.over, &w.lift, &w.shown} {
		moved = p.step(dt, reduced) || moved
	}
	return moved
}

// under is the image at y from the top of the list's pane.
func (g *strip) under(y float64) (document.Image, bool) {
	i := int(math.Floor((y + g.scroll.at) / rowHeight))
	if y < 0 || y > g.at.H || i < 0 || i >= len(g.s.now.Images) {
		return document.Image{}, false
	}
	return g.s.now.Images[i], true
}

func (*strip) Measure(ui.ElementConstraints) ui.ElementSize { return ui.ElementSize{} }
func (*strip) Layout(ui.ElementSize)                        {}

func (g *strip) Paint(r *ui.Renderer, c ui.CustomPaintContext) {
	b := c.Bounds
	first := g.at.H == 0
	if g.at = b; first {
		g.reveal(g.s.image)
	}
	images := g.s.now.Images
	n := darkness(r.Theme)
	from := max(0, int(g.scroll.at/rowHeight)-1)
	to := min(len(images), int((g.scroll.at+b.H)/rowHeight)+2)
	light := ui.Rect{X: b.X + 8, Y: b.Y + g.top.at - g.scroll.at + 2, W: b.W - 16, H: g.end.at - g.top.at - 4}
	_ = r.WithComposition(b, ui.Composition{Opacity: 1, Fade: ui.FadeEdges{Top: min(14, g.scroll.at), Bottom: 18}}, func() {
		if t := clamp01(g.lit.at); t > 0 {
			c := tint(n)
			shade(r, light, inner, 100, alpha(c, lerp(.30, .24, n)*t), alpha(c, lerp(.12, .07, n)*t))
			rim(r, light, inner, lerp(.7, .22, n)*t, lerp(.2, .05, n)*t)
			r.Border(light, inner, 1, alpha(c, .28*t))
		}
		g.paintNone(r, b, n)
		for _, w := range g.gone {
			g.paintRow(r, b, w, n)
		}
		for i := from; i < to; i++ {
			w := g.rows[images[i].ID]
			if w == nil {
				w = g.newRow(images[i], i)
				w.shown.set(0)
				g.rows[images[i].ID] = w
				g.arrange()
				w.y.set(w.y.to)
			}
			if !(g.drag.on && images[i].ID == g.drag.id) {
				g.paintRow(r, b, w, n)
			}
		}
		if w := g.rows[g.drag.id]; g.drag.on && w != nil {
			g.paintRow(r, b, w, n)
		}
	})
	if tall := float64(len(images))*rowHeight + 10; tall > b.H && g.seen > 0 {
		h := max(30, b.H*b.H/tall)
		y := b.Y + (b.H-h)*g.scroll.at/(tall-b.H)
		r.Fill(ui.Rect{X: b.X + b.W - 6, Y: y + 3, W: 3.5, H: h - 6}, 1.75, veil(n, .32*g.seen))
	}
	if c.State.Focused { // the keys move the light, so it shows where they are
		if light.H < 1 || len(images) == 0 {
			light = b.Inset(8)
		}
		r.Border(light, inner, 2, r.Theme.Ring)
	}
}

// paintNone draws, faintly, where the first images will be.
func (g *strip) paintNone(r *ui.Renderer, b ui.Rect, n float64) {
	t := clamp01(g.none.at)
	if t < .01 {
		return
	}
	for i := range 5 {
		a := t * (1 - float64(i)*.2)
		y := b.Y + float64(i)*rowHeight + 2 + (rowHeight-4)/2
		x := b.X + 16
		r.Fill(ui.Rect{X: x, Y: y - thumbH/2, W: thumbW, H: thumbH}, 6, veil(n, .075*a))
		x += thumbW + 12
		r.Fill(ui.Rect{X: x, Y: y - 13, W: []float64{84, 62, 96, 54, 78}[i], H: 9}, 4.5, veil(n, .085*a))
		r.Fill(ui.Rect{X: x, Y: y + 5, W: []float64{58, 72, 50, 66, 44}[i], H: 7}, 3.5, veil(n, .055*a))
	}
}

func (g *strip) paintRow(r *ui.Renderer, b ui.Rect, w *row, n float64) {
	in := clamp01(w.in.at)
	if in <= 0 {
		return
	}
	at := ui.Rect{X: b.X + 8 - 14*(1-in), Y: b.Y + w.y.at - g.scroll.at + 2, W: b.W - 16, H: rowHeight - 4}
	paint := func() {
		if t := clamp01(w.lift.at); t > .01 {
			r.Shadow(ui.Rect{X: at.X + 4, Y: at.Y + 6, W: at.W - 8, H: at.H}, inner, 24, black(.3*t))
			r.Fill(at, inner, alpha(r.Theme.Popover, .94*t))
			rim(r, at, inner, lerp(.9, .3, n)*t, lerp(.4, .08, n)*t)
		}
		if t := w.over.at; t > .01 {
			r.Fill(at, inner, veil(n, .05*t))
		}
		im := w.image
		box := ui.Rect{X: at.X + 8, Y: at.Y + (at.H-thumbH)/2, W: thumbW, H: thumbH}
		if iw, ih := im.Size(); iw > 0 && ih > 0 {
			k := min(thumbW/float64(iw), thumbH/float64(ih))
			t := ui.Rect{W: max(6, float64(iw)*k), H: max(6, float64(ih)*k)}
			t.X, t.Y = box.X+(box.W-t.W)/2, box.Y+(box.H-t.H)/2
			m := g.s.thumbs.small(im.Pics, int(math.Ceil(t.W*2)), int(math.Ceil(t.H*2)))
			if m != nil && m != w.small {
				w.before, w.small = w.small, m
				w.shown.set(0)
				w.shown.to = 1
				g.s.redraw()
			}
			r.Shadow(ui.Rect{X: t.X + 1, Y: t.Y + 2, W: t.W - 2, H: t.H}, 5, 7, black(lerp(.16, .4, n)))
			r.Fill(t, 5, mix(ui.RGB(0xe9dcc6), ui.RGB(0x16365a), n))
			s := clamp01(w.shown.at)
			if w.before != nil && s < 1 {
				r.WithOpacity(1-s, func() { picture(r, b, t, w.before, 5) })
			} else {
				w.before = nil
			}
			if w.small != nil && s > 0 {
				r.WithOpacity(s, func() { picture(r, b, t, w.small, 5) })
			}
			r.Border(t, 5, 1, mix(black(.12), white(.16), n))
		}
		x, room := box.X+box.W+12, at.W-box.W-30
		notes, wrong := g.s.note(im)
		if wrong {
			room -= 22
			_ = r.DrawIcon(ui.Rect{X: at.X + at.W - 26, Y: at.Y + at.H/2 - 8, W: 16, H: 16}, icon("triangle-alert"), ui.IconOptions{Color: warning(n), StrokeWidth: 2.2})
		}
		line(r, x, at.Y+at.H/2-9, fitName(r, im.Name, room, 13.5, 620), 13.5, 620, r.Theme.Foreground)
		note := ""
		for _, note = range notes { // the longest that there is room for
			if w, _ := r.Measure(note, 11.5, 450); w <= room {
				break
			}
		}
		line(r, x, at.Y+at.H/2+10, fit(r, note, room, 11.5, 450), 11.5, 450, r.Theme.MutedForeground)
	}
	if t := w.lift.at; t > .001 {
		_ = r.WithComposition(grow(at, 20), ui.Composition{Opacity: 1, Transform: ui.Transform{ScaleX: 1 + .025*t, ScaleY: 1 + .025*t, OriginX: .5, OriginY: .5}}, paint)
	} else if in < 1 {
		r.WithOpacity(in, paint)
	} else {
		paint()
	}
}

func (g *strip) HandleEvent(c ui.CustomElementContext, e ui.CustomElementEvent) bool {
	defer c.Invalidate()
	switch e.Kind {
	case ui.CustomWheel:
		y := g.within(g.scroll.to + e.DeltaY)
		if g.scroll.to = y; e.Precise {
			g.scroll.set(y)
		}
		g.quiet = 0
		return true
	case ui.CustomPointer:
		switch p := e.Pointer; p.Phase {
		case ui.PointerPress:
			if im, ok := g.under(p.Y); ok { // the press gives the list the focus too
				g.s.choose(im.ID)
				i := float64(g.s.now.Index(im.ID))
				g.drag = dragging{id: im.ID, grab: p.Y + g.scroll.at - i*rowHeight, startY: p.Y, y: p.Y}
			}
		case ui.PointerMove:
			if g.drag.id != 0 {
				if g.drag.y = p.Y; math.Abs(p.Y-g.drag.startY) > 5 && len(g.s.now.Images) > 1 {
					g.drag.on = true
				}
			}
		case ui.PointerRelease:
			d, to := g.drag, 0
			if d.on {
				to = g.landing()
			}
			if g.drag = (dragging{}); d.on {
				g.s.move(d.id, to)
				g.arrange()
			}
		case ui.PointerCancel:
			g.drag = dragging{}
			g.arrange()
		}
		return true
	case ui.CustomKeyDown:
		return g.key(e.Key, e.Modifiers)
	}
	return false
}

func (g *strip) key(k ui.Key, m ui.Modifiers) bool {
	s := g.s
	i, n := s.now.Index(s.image), len(s.now.Images)
	if n == 0 || (m.Control || m.Meta) && k != ui.KeyBackspace { // the Finder removes with Command
		return false
	}
	to := i
	switch k {
	case ui.KeyUp:
		to = i - 1
	case ui.KeyDown:
		to = i + 1
	case ui.KeyPageUp:
		to = i - max(1, int(g.at.H/rowHeight)-1)
	case ui.KeyPageDown:
		to = i + max(1, int(g.at.H/rowHeight)-1)
	case ui.KeyHome:
		to = 0
	case ui.KeyEnd:
		to = n - 1
	case ui.KeyDelete, ui.KeyBackspace:
		s.remove(s.image)
		return true
	case ui.KeyEnter, ui.KeyF2:
		s.rename()
		return true
	default:
		return false
	}
	to = max(0, min(to, n-1))
	if m.Alt {
		s.move(s.image, to)
	} else {
		s.choose(s.now.Images[to].ID)
	}
	return true
}

func (g *strip) AccessibilityChildren() []ui.AccessibilityChild {
	images := g.s.now.Images
	first := max(0, int(g.scroll.at/rowHeight)-20)
	last := min(len(images), int((g.scroll.at+g.at.H)/rowHeight)+20)
	var out []ui.AccessibilityChild
	for i := first; i < last; i++ {
		im := images[i]
		notes, _ := g.s.note(im)
		n := ui.AccessibilityNode{Role: ui.AccessibilityListItem, Name: im.Name, Description: notes[0], PositionInSet: i + 1, SetSize: len(images),
			Bounds:   ui.Rect{X: g.at.X, Y: g.at.Y + float64(i)*rowHeight - g.scroll.at, W: g.at.W, H: rowHeight},
			Selected: ui.AccessibilityFalse, Actions: ui.AccessibilityActivate | ui.AccessibilitySelect | ui.AccessibilityScrollIntoView}
		if im.ID == g.s.image {
			n.Selected = ui.AccessibilityTrue
		}
		out = append(out, ui.AccessibilityChild{Key: strconv.Itoa(im.ID), Node: n})
	}
	return out
}

func (g *strip) PerformAccessibilityChildRequest(key string, q ui.AccessibilityRequest) bool {
	id, err := strconv.Atoi(key)
	if err != nil || g.s.now.Index(id) < 0 {
		return false
	}
	if q.Action != ui.AccessibilityScrollIntoView {
		g.s.choose(id)
	}
	g.reveal(id)
	return true
}

// note is the line under an image's name, from the longest way to put it to the
// shortest, and whether something is wrong with it.
func (s *studio) note(im document.Image) ([]string, bool) {
	if t := s.trouble[im.ID]; t != "" {
		return []string{t}, true
	}
	w, h := im.Size()
	if c := im.Clip; c != nil {
		long, frames := clock(float64(c.End)), count(len(c.Frames), "frame")
		if n, ok := s.share(im.ID); ok {
			size := sizeText(int64(n))
			return []string{fmt.Sprintf("%s  ·  %s  ·  %s", long, frames, size), fmt.Sprintf("%s · %s", long, size), size}, false
		}
		return []string{fmt.Sprintf("%s  ·  %s", long, frames), long}, false
	}
	if n, ok := s.share(im.ID); ok {
		size := sizeText(int64(n))
		return []string{fmt.Sprintf("%d × %d  ·  %s", w, h, size), fmt.Sprintf("%d×%d · %s", w, h, size), size}, false
	}
	return []string{fmt.Sprintf("%d × %d", w, h)}, false
}
