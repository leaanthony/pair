package main

import (
	"fmt"
	"math"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// The timeline is under a clip. It plays it, goes to any moment of it, and chooses the part
// to keep or to take out.
type timeline struct {
	s        *studio
	clip     *document.Clip // the one shown, or nil
	shown    *ui.Property[bool]
	picked   *ui.Property[bool] // a part of it is chosen
	partText *ui.Property[string]
	playing  bool
	at       float64 // the moment shown, in milliseconds
	frame    int     // and the frame that is there
	rested   int     // where it was when it last did not play
	rounds   int     // how often it has played to the end
	from, to float64 // the part chosen
	held     hold
	off      float64 // how far from the pointer that is
	hover    float64 // the moment under the pointer, or -1
	lit      [4]spring
	chosen   spring // a part is
	bounds   ui.Rect
}

// hold is what the pointer has hold of.
type hold int

const (
	nothing hold = iota
	head
	start
	end
)

const (
	linesID   = "timeline"
	linesHigh = 64.0
	linesGap  = 12.0
	partHigh  = 44.0
	gripWide  = 12.0
	least     = 40.0 // the shortest part that the handles leave, in milliseconds
)

func newTimeline(s *studio) *timeline {
	return &timeline{s: s, shown: ui.NewProperty(false), picked: ui.NewProperty(false), partText: ui.NewProperty(""), hover: -1,
		lit: [4]spring{soft(0), soft(0), soft(0), soft(0)}, chosen: soft(0)}
}

// changed has it follow the image that is shown. another says that it is not the one that
// was.
func (g *timeline) changed(another bool) {
	was := g.clip
	g.clip = g.s.clip()
	if another {
		g.at, g.playing = 0, false
	}
	if another || g.clip != was {
		g.held = nothing
		g.choose(0, g.length())
	}
	if g.shown.Set(g.clip != nil); g.clip == nil {
		g.at, g.playing, g.frame, g.rested = 0, false, 0, 0
		return
	}
	g.at = min(g.at, g.length())
	g.frame = g.clip.Frame(int(g.at))
	g.rested = g.frame
}

func (g *timeline) length() float64 {
	if g.clip == nil {
		return 0
	}
	return float64(g.clip.End)
}

// seek goes to a moment, and shows the frame that is there.
func (g *timeline) seek(at float64) {
	if g.clip != nil {
		g.at = max(0, min(at, g.length()))
		g.showFrame(g.clip.Frame(int(g.at)))
	}
}

// finish goes to the end of the part chosen, and shows the last frame that is in it.
func (g *timeline) finish() {
	g.at = g.to
	g.showFrame(g.clip.Frame(int(g.to) - 1))
}

func (g *timeline) showFrame(f int) {
	if f != g.frame {
		g.frame = f
		g.s.stage.film()
	}
	if !g.playing && g.rested != f {
		g.rest()
	}
	g.ahead()
	g.s.redraw()
}

// rest has what is said about a frame be about the one shown. While the clip plays, that
// would only flicker.
func (g *timeline) rest() {
	g.playing, g.rested = false, g.frame
	g.s.inspect.framed()
}

// goBy goes to the start of the frame that is by places further on.
func (g *timeline) goBy(by int) {
	if g.clip != nil {
		g.playing = false
		g.seek(float64(g.clip.Frames[max(0, min(g.frame+by, len(g.clip.Frames)-1))].At))
	}
}

// play starts it, or has it rest.
func (g *timeline) play() {
	if g.clip == nil {
		return
	}
	if g.playing = !g.playing; g.playing {
		if g.rounds = 0; g.at < g.from || g.at >= g.to {
			g.seek(g.from)
		}
	} else {
		g.rest()
	}
	g.s.redraw()
}

// forward is what a while of playing does.
func (g *timeline) forward(ms float64) {
	at := g.at + ms
	if at >= g.to {
		if g.rounds++; g.clip.Plays > 0 && g.rounds >= g.clip.Plays {
			g.playing = false
			g.finish()
			g.rest()
			return
		}
		at = g.from + math.Mod(at-g.to, max(1, g.to-g.from))
	}
	g.seek(at)
}

// ahead has the pictures of the next few frames made before they are wanted, but no more
// than are kept.
func (g *timeline) ahead() {
	w, h := g.clip.Dims()
	n := 2
	if g.playing {
		n = max(1, min(int(float64(g.s.pictures.limit)/(5.4*float64(max(1, w*h)))), 6))
	}
	for f := g.frame; n > 0; n-- {
		if f++; f >= len(g.clip.Frames) || float64(g.clip.Frames[f].At) >= g.to {
			if !g.playing {
				return
			}
			f = g.clip.Frame(int(g.from))
		}
		g.s.pictures.full(g.clip.Frames[f].Pics[g.s.mode])
		g.s.pictures.full(g.clip.Frames[f].Pics[g.s.mirror])
	}
}

// choose has a part of the clip be the one to do something with.
func (g *timeline) choose(from, to float64) {
	g.from, g.to = max(0, from), min(to, g.length())
	part := g.clip != nil && (g.from > 0 || g.to < g.length())
	g.picked.Set(part)
	if part {
		g.partText.Set(clock(g.to-g.from) + " chosen")
	}
	g.s.redraw()
}

// chooseFrom and chooseTo have the part start, or end, with the frame shown.
func (g *timeline) chooseFrom() {
	if g.clip != nil {
		from, to := float64(g.clip.Frames[g.frame].At), g.to
		if from >= to {
			to = g.length()
		}
		g.choose(from, to)
	}
}

func (g *timeline) chooseTo() {
	if g.clip != nil {
		from, to := g.from, float64(g.clip.Until(g.frame))
		if to <= from {
			from = 0
		}
		g.choose(from, to)
	}
}

func (g *timeline) chooseAll() { g.choose(0, g.length()) }

// film changes the clip that is shown, in one step.
func (g *timeline) film(label string, change func(*document.Clip) (*document.Clip, error)) bool {
	if g.clip == nil {
		return false
	}
	was, id := g.clip, g.s.image
	return g.s.edit(label, func(st *document.State) error {
		c, err := change(was)
		if err != nil {
			return err
		}
		return st.Film(id, c)
	}) == nil
}

// trim keeps the part that is chosen, and cutOut takes it out.
func (g *timeline) trim() {
	from, to, at, all := g.from, g.to, g.at, g.length()
	if g.picked.Get() && g.film("Trim Clip", func(c *document.Clip) (*document.Clip, error) { return c.Keep(int(from), int(to)) }) {
		g.seek(at - from)
		g.s.noted.offer(clock(all-(to-from)) + " trimmed off")
	}
}

func (g *timeline) cutOut() {
	from, to := g.from, g.to
	if g.picked.Get() && g.film("Cut Out", func(c *document.Clip) (*document.Clip, error) { return c.Cut(int(from), int(to)) }) {
		g.seek(from)
		g.s.noted.offer(clock(to-from) + " cut out")
	}
}

// pause is how long a frame lasts at most once the pauses are shortened.
const pause = 1000

func (g *timeline) pauses() bool {
	if g.clip == nil {
		return false
	}
	for i, f := range g.clip.Frames {
		if g.clip.Until(i)-f.At > pause {
			return true
		}
	}
	return false
}

func (g *timeline) shorten() {
	was, f := g.length(), g.frame
	if g.film("Shorten Pauses", func(c *document.Clip) (*document.Clip, error) { return c.Shorten(pause) }) && g.clip != nil {
		g.seek(float64(g.clip.Frames[min(f, len(g.clip.Frames)-1)].At))
		g.s.noted.offer(clock(was-g.length()) + " shorter")
	}
}

// pointed says that the clip was recorded with a pointer, which is drawn in it and can go.
func (g *timeline) pointed() bool { return g.clip != nil && g.clip.HasPointer() }

func (g *timeline) dropPointer() {
	at := g.at
	if g.film("Remove Pointer", (*document.Clip).Bare) {
		g.seek(at)
		g.s.noted.offer("The pointer is gone")
	}
}

// clock is a time as a player has it.
func clock(ms float64) string {
	hundredths := int(ms/10 + .5)
	return fmt.Sprintf("%d:%02d.%02d", hundredths/6000, hundredths/100%60, hundredths%100)
}

// The view.

// view is the clip itself, and what can be done to a part of it.
func (g *timeline) view() (all, part ui.Element) {
	s := g.s
	label := "Timeline"
	play := pill("clip-play", 38, 38, func() face {
		if g.playing {
			return face{icon: "pause", kind: hot}
		}
		return face{icon: "play", kind: hot}
	}, g.play).AccessibleName("Play or pause")
	line := stepped(ui.NewCustomElement(g, ui.CustomElementOptions{Focusable: true,
		Accessibility: &ui.AccessibilityOptions{Role: ui.AccessibilitySlider, Label: &label}}).ID(linesID).
		Grow(1).Basis(ui.Px(0)).Height(ui.Px(linesHigh-16)), g.step)
	when := ui.NewCustom(g.paintClock).ID("clip-clock").Size(62, 38).NoShrink()
	pane := glassy("clip-back", ui.FlexRow(play, line, when).ID("clip").Align(ui.AlignCenter).Gap(12).Padding(0, 10, 0, 13).Height(ui.Px(linesHigh)), linesHigh/2, s.thicker(linesHigh/2)).
		WithBeforeLayout(func(_ *ui.UI, w *ui.Widget) { w.Flex.Width = ui.Px(max(200, min(s.stage.hand.W-24, 980))) })
	chosen := glassy("part-back", ui.FlexRow(
		ui.Text("").BindText(g.partText).ID("part-text").FontSize(13).Weight(600),
		pill("part-trim", 0, 30, still("Trim", "scissors", hot), g.trim).WithTooltip("Keep only this part"),
		pill("part-cut", 0, 30, still("Cut Out", "scissors-line-dashed", quiet), g.cutOut).WithTooltip("Take this part out"),
		pill("part-none", 28, 28, still("", "x", bare), g.chooseAll).AccessibleName("Choose all of the clip"),
	).ID("part").Align(ui.AlignCenter).Gap(8).Padding(0, 8, 0, 18).Height(ui.Px(partHigh)), partHigh/2, s.thicker(partHigh/2))
	return overStage(s, pane).ID("clip-row").Absolute(ui.Length{}, ui.Length{}, ui.Px(barSpace-linesGap/2), ui.Px(0)).BindVisible(g.shown).WithMotion(rise(26, .04)),
		overStage(s, chosen).ID("part-row").Absolute(ui.Length{}, ui.Length{}, ui.Px(barSpace+linesHigh+linesGap/2), ui.Px(0)).BindVisible(g.picked).WithMotion(rise(14, 0))
}

// foot is how much room there is for what is under the image: the islands, and the
// timeline of a clip.
func (g *stage) foot() float64 {
	if g.s.lines.clip == nil {
		return barSpace
	}
	return barSpace + linesHigh + linesGap/2
}

// overFoot is overStage just above what is at the foot of that.
func overFoot(s *studio, above float64, children ...ui.Element) ui.Element {
	return overStage(s, children...).Absolute(ui.Length{}, ui.Length{}, ui.Px(barSpace+above), ui.Px(0)).WithBeforeLayout(func(_ *ui.UI, w *ui.Widget) {
		more := above
		if s.lines.picked.Get() {
			more += partHigh + linesGap/2
		}
		w.Flex.Bottom = ui.Px(s.stage.foot() + more)
	})
}

func (g *timeline) step(u *ui.UI, dt float64) bool {
	if g.clip == nil {
		return false
	}
	g.hover = -1
	near := g.held
	if x, _ := u.PointerPosition(); u.Hovered() == linesID && near == nothing {
		if near = g.under(x); near == head {
			g.hover = g.when(x)
		}
	}
	moved := false
	for i := range g.lit {
		if g.lit[i].to = 0; hold(i) == near && near != nothing {
			g.lit[i].to = 1
		}
		moved = g.lit[i].step(dt, u.ReducedMotion) || moved
	}
	if g.chosen.to = 0; g.picked.Get() {
		g.chosen.to = 1
	}
	moved = g.chosen.step(dt, u.ReducedMotion) || moved
	if g.playing && !g.s.asking() {
		if !g.s.stage.coming() { // every frame is seen, however long its picture takes
			g.forward(dt * 1000)
		}
		return true
	}
	return moved
}

// track is where the time is, between the handles.
func (g *timeline) track() ui.Rect {
	b := g.bounds
	return ui.Rect{X: b.X + gripWide, Y: b.Y, W: max(1, b.W-2*gripWide), H: b.H}
}

func (g *timeline) x(at float64) float64 {
	t := g.track()
	return t.X + t.W*at/max(1, g.length())
}

func (g *timeline) when(x float64) float64 {
	t := g.track()
	return clamp01((x-t.X)/t.W) * g.length()
}

// under is what a press at x takes hold of.
func (g *timeline) under(x float64) hold {
	const reach = 7
	a, b := g.x(g.from), g.x(g.to)
	switch {
	case x > b-reach && x < b+gripWide+reach && (x >= (a+b)/2 || x > a+reach):
		return end
	case x < a+reach && x > a-gripWide-reach:
		return start
	}
	return head
}

// snap is the start of a frame that is close, or the moment itself.
func (g *timeline) snap(at float64) float64 {
	reach := 5 * g.length() / g.track().W
	f := g.clip.Frame(int(at))
	for _, to := range []int{g.clip.Frames[f].At, g.clip.Until(f)} {
		if math.Abs(float64(to)-at) <= reach {
			return float64(to)
		}
	}
	return math.Round(at)
}

func (*timeline) Measure(ui.ElementConstraints) ui.ElementSize { return ui.ElementSize{} }
func (*timeline) Layout(ui.ElementSize)                        {}

func (g *timeline) HandleEvent(c ui.CustomElementContext, e ui.CustomElementEvent) bool {
	if g.clip == nil {
		return false
	}
	defer c.Invalidate()
	switch e.Kind {
	case ui.CustomPointer:
		x := e.Pointer.X + g.bounds.X
		switch e.Pointer.Phase {
		case ui.PointerPress:
			g.playing = false
			defer g.rest()
			g.held = g.under(x)
			g.off = 0
			switch g.held {
			case start:
				g.off = g.x(g.from) - x
			case end:
				g.off = g.x(g.to) - x
			}
			g.drag(x)
		case ui.PointerMove:
			if g.held != nothing {
				g.drag(x)
			}
		case ui.PointerRelease, ui.PointerCancel:
			g.held = nothing
		}
		return true
	case ui.CustomKeyDown:
		return g.key(e.Key, e.Modifiers)
	}
	return false
}

// drag has what is held follow the pointer. A handle shows the frame that it is at.
func (g *timeline) drag(x float64) {
	at := g.when(x + g.off)
	short := min(least, g.length())
	switch g.held {
	case head:
		g.seek(at)
	case start:
		g.choose(max(0, min(g.snap(at), g.to-short)), g.to)
		g.seek(g.from)
	case end:
		g.choose(g.from, min(g.length(), max(g.snap(at), g.from+short)))
		g.finish()
	}
}

// key is what a key does to a clip, wherever the focus is but in a text.
func (g *timeline) key(k ui.Key, m ui.Modifiers) bool {
	if g.clip == nil || m.Control || m.Meta || m.Alt {
		return false
	}
	by := 1
	if m.Shift {
		by = 10
	}
	switch k {
	case ui.KeySpace:
		g.play()
	case ui.KeyLeft:
		g.goBy(-by)
	case ui.KeyRight:
		g.goBy(by)
	case ui.KeyI:
		g.chooseFrom()
	case ui.KeyO:
		g.chooseTo()
	case ui.KeyHome:
		g.seek(g.from)
	case ui.KeyEnd:
		g.finish()
	case ui.KeyEscape:
		if !g.picked.Get() {
			return false
		}
		g.chooseAll()
	default:
		return false
	}
	return true
}

func (g *timeline) Accessibility() ui.CustomAccessibility {
	if g.clip == nil {
		return ui.CustomAccessibility{}
	}
	return ui.CustomAccessibility{Range: &ui.AccessibilityRange{Max: g.length(), Value: g.at}, Actions: ui.AccessibilityIncrement | ui.AccessibilityDecrement,
		ValueText: fmt.Sprintf("%s of %s, frame %d of %d", clock(g.at), clock(g.length()), g.frame+1, len(g.clip.Frames))}
}

func (g *timeline) PerformAccessibilityAction(_ ui.CustomElementContext, a ui.AccessibilityAction) bool {
	switch a {
	case ui.AccessibilityIncrement:
		g.goBy(1)
	case ui.AccessibilityDecrement:
		g.goBy(-1)
	default:
		return false
	}
	return g.clip != nil
}

// Paint draws the clip as a strip of small pictures, with the part chosen in a frame.
func (g *timeline) Paint(r *ui.Renderer, c ui.CustomPaintContext) {
	g.bounds = c.Bounds
	if g.clip == nil {
		return
	}
	n, t := darkness(r.Theme), g.track()
	const round = 7
	r.Clip(t, round, func() {
		r.Fill(t, 0, mix(ui.RGB(0xe9dcc6), ui.RGB(0x16365a), n))
		g.paintFrames(r, t)
		quiet := alpha(mix(ui.RGB(0xfdf6ea), ui.RGB(0x051427), n), .72)
		a, b := g.x(g.from), g.x(g.to)
		r.Fill(ui.Rect{X: t.X, Y: t.Y, W: a - t.X, H: t.H}, 0, quiet)
		r.Fill(ui.Rect{X: b, Y: t.Y, W: t.X + t.W - b, H: t.H}, 0, quiet)
	})
	g.paintPart(r, t, n)

	at := g.x(g.at)
	tall := 1 + .5*clamp01(g.lit[head].at)
	r.Fill(ui.Rect{X: at - tall - 1, Y: t.Y - 1, W: 2*tall + 2, H: t.H + 2}, tall, black(.45))
	r.Fill(ui.Rect{X: at - tall, Y: t.Y, W: 2 * tall, H: t.H}, tall, white(1))
	switch {
	case g.held != nothing:
		g.tag(r, t, at, clock(g.at))
	case g.hover >= 0:
		x := g.x(g.hover)
		r.Fill(ui.Rect{X: x - .5, Y: t.Y, W: 1, H: t.H}, 0, white(.7))
		g.tag(r, t, x, clock(g.hover))
	}
	if c.State.Focused {
		r.Border(c.Bounds, round+2, 2, r.Theme.Ring)
	}
}

func (g *timeline) paintFrames(r *ui.Renderer, t ui.Rect) {
	w, h := g.clip.Dims()
	if w == 0 || h == 0 {
		return
	}
	wide := max(14, t.H*float64(w)/float64(h))
	cells := max(1, min(int(math.Round(t.W/wide)), 48))
	cell := t.W / float64(cells)
	for i := range cells {
		f := g.clip.Frame(int((float64(i) + .5) / float64(cells) * g.length()))
		p := g.clip.Frames[f].Pics[g.s.mode]
		if p == nil {
			continue
		}
		at := ui.Rect{X: t.X + float64(i)*cell, Y: t.Y, W: cell, H: t.H}
		q := ui.Rect{Y: t.Y, W: max(wide, cell), H: t.H} // it fills its place, and what is over is cut off
		if q.H = q.W * float64(h) / float64(w); q.H < t.H {
			q.W, q.H = t.H*float64(w)/float64(h), t.H
		}
		q.X, q.Y = at.X+(at.W-q.W)/2, t.Y+(t.H-q.H)/2
		m := g.s.thumbs.small([]*document.Picture{p}, int(math.Ceil(q.W*2)), int(math.Ceil(q.H*2)))
		if m != nil {
			r.Clip(at, 0, func() { picture(r, t, q, m, 0) })
		}
	}
	last := t.X
	for _, f := range g.clip.Frames[1:] { // a notch where one ends and the next starts
		x := g.x(float64(f.At))
		if x-last < 3 { // they would run into each other
			continue
		}
		last = x
		r.Fill(ui.Rect{X: x - 1.5, Y: t.Y + t.H - 7, W: 3, H: 8}, 1.5, black(.5))
		r.Fill(ui.Rect{X: x - .5, Y: t.Y + t.H - 6, W: 1, H: 6}, 0, white(.95))
	}
}

// paintPart draws the handles, and what joins them.
func (g *timeline) paintPart(r *ui.Renderer, t ui.Rect, n float64) {
	a, b, on := g.x(g.from), g.x(g.to), clamp01(g.chosen.at)
	c := mix(alpha(veil(n, 1), .5), tint(n), .25+.75*on)
	for _, y := range []float64{t.Y - 1, t.Y + t.H - 1} {
		r.Fill(ui.Rect{X: a - 2, Y: y, W: b - a + 4, H: 2}, 0, alpha(c, .35+.65*on))
	}
	for i, x := range []float64{a - gripWide, b} {
		lit := clamp01(g.lit[start+hold(i)].at)
		h := ui.Rect{X: x, Y: t.Y - 1, W: gripWide, H: t.H + 2}
		cut := h
		if cut.W += 8; i == 1 { // round on its outer side only
			cut.X -= 8
		}
		r.Clip(h, 0, func() { r.Fill(cut, 7, mix(c, white(1), .25*lit)) })
		_, _, ink := hotColours(n)
		for _, dx := range []float64{-1.75, 1.75} {
			r.Fill(ui.Rect{X: h.X + h.W/2 + dx - .6, Y: h.Y + h.H/2 - 7, W: 1.2, H: 14}, .6, alpha(ink, .85))
		}
	}
}

// tag is a time beside a line over the pictures.
func (g *timeline) tag(r *ui.Renderer, t ui.Rect, x float64, text string) {
	w, _ := r.Measure(text, 11, 620)
	p := ui.Rect{X: x + 6, Y: t.Y + t.H - 21, W: w + 12, H: 18}
	if p.X+p.W > t.X+t.W {
		p.X = x - 6 - p.W
	}
	r.Fill(p, 9, alpha(ui.RGB(0x08192c), .82))
	line(r, p.X+6, p.Y+9, text, 11, 620, white(.96))
}

func (g *timeline) paintClock(r *ui.Renderer, b ui.Rect) {
	if g.clip != nil {
		line(r, b.X, b.Y+b.H/2-8, clock(g.at), 13.5, 660, r.Theme.Foreground)
		line(r, b.X, b.Y+b.H/2+9, clock(g.length()), 11.5, 500, r.Theme.MutedForeground)
	}
}
