package main

import (
	"fmt"
	"math"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// sizes shows what the file takes: in all, against the same pictures as PNGs, and image
// by image. The figures are those of the file that a save would write.
type sizes struct {
	s            *studio
	packed, pngs spring
	known        spring // 1 once there are figures
	stale        spring // 1 while they are not those of the document as it is
	tall         spring // 1 while there are figures, or will be in a moment
	bars         []spring
	each         int    // how many images a bar is for: more than one when they would not fit
	moves        string // how much of the file does, if there are no PNGs to compare it with
	hover        int
	sheen        float64
	at           ui.Rect
	says         string
}

const (
	sizesHigh = 196.0
	barsTop   = 78.0
	barsHigh  = 62.0
	mostBars  = 66
)

func newSizes(s *studio) *sizes {
	return &sizes{s: s, packed: soft(0), pngs: soft(0), known: soft(0), stale: soft(0), tall: soft(0), each: 1, hover: -1, says: "The size of the file"}
}

// changed takes the newest figures.
func (g *sizes) changed() {
	p := g.s.packer.done
	if g.known.to = 0; p == nil {
		g.bars = g.bars[:0]
		return
	}
	g.known.to = 1
	total := int64(len(p.Bytes))
	g.packed.to, g.pngs.to, g.moves = float64(total), float64(p.PNGs), clips(p.State)
	n := len(p.State.Images)
	g.each = max(1, (n+mostBars-1)/mostBars)
	bars := (n + g.each - 1) / g.each
	for len(g.bars) < bars {
		b := soft(0)
		b.stiff -= float64(len(g.bars)%mostBars) * 1.2 // those further on follow
		g.bars = append(g.bars, b)
	}
	g.bars = g.bars[:bars]
	most := 1.0
	for i := range g.bars {
		sum := 0
		for j := i * g.each; j < min(n, (i+1)*g.each); j++ {
			sum += p.Share(j)
		}
		g.bars[i].to = float64(sum)
		most = max(most, float64(sum))
	}
	for i := range g.bars {
		g.bars[i].to /= most
	}
	g.says = "The file takes " + sizeText(total)
	if p.PNGs > 0 {
		g.says += ". The same pictures as PNGs take " + sizeText(p.PNGs)
	}
}

func (g *sizes) view() ui.Element {
	e := ui.NewCustomElement(g, ui.CustomElementOptions{Accessibility: &ui.AccessibilityOptions{Role: ui.AccessibilityImage, Label: &g.says}}).
		ID("sizes").Width(ui.Percent(100)).Height(ui.Px(sizesHigh)).NoShrink()
	e = e.WithBeforeLayout(func(_ *ui.UI, w *ui.Widget) { w.Flex.Height = ui.Px(lerp(42, sizesHigh, g.tall.at)) })
	return stepped(e, g.step)
}

func (g *sizes) step(u *ui.UI, dt float64) bool {
	g.hover = -1
	if x, y := u.PointerPosition(); u.Hovered() == "sizes" && y > g.at.Y+barsTop-8 && y < g.at.Y+barsTop+barsHigh+8 {
		g.hover = g.which(x)
	}
	if g.stale.to = 0; g.s.packer.busy() || len(g.s.problems) > 0 {
		g.stale.to = 1
	}
	if g.tall.to = 0; g.known.to == 1 || len(g.s.now.Images) > 0 && len(g.s.problems) == 0 {
		g.tall.to = 1
	}
	moved := g.tall.step(dt, u.ReducedMotion)
	if moved {
		g.s.redraw() // what is below it goes along
	}
	for _, p := range []*spring{&g.packed, &g.pngs, &g.known, &g.stale} {
		moved = p.step(dt, u.ReducedMotion) || moved
	}
	for i := range g.bars {
		moved = g.bars[i].step(dt, u.ReducedMotion) || moved
	}
	if g.s.packer.busy() && !u.ReducedMotion {
		g.sheen = math.Mod(g.sheen+dt*.8, 1)
		moved = true
	}
	return moved
}

// column is where a bar goes: 24 wide at most, with 2 between.
func (g *sizes) column(i int) (x, w float64) {
	n := float64(len(g.bars))
	pitch := min(26, (g.at.W+2)/max(1, n))
	return g.at.X + float64(i)*pitch, max(1, pitch-2)
}

func (g *sizes) which(x float64) int {
	for i := range g.bars {
		if left, w := g.column(i); x >= left-1 && x < left+w+1 {
			return i
		}
	}
	return -1
}

// shownBar is the bar of the image on the stage.
func (g *sizes) shownBar() int {
	if p := g.s.packer.done; p != nil {
		if i := p.State.Index(g.s.image); i >= 0 {
			return i / g.each
		}
	}
	return -1
}

func (*sizes) Measure(ui.ElementConstraints) ui.ElementSize { return ui.ElementSize{} }
func (*sizes) Layout(ui.ElementSize)                        {}

func (g *sizes) HandleEvent(c ui.CustomElementContext, e ui.CustomElementEvent) bool {
	if e.Kind != ui.CustomPointer || e.Pointer.Phase != ui.PointerPress || g.hover < 0 || g.s.packer.done == nil {
		return false
	}
	if images := g.s.packer.done.State.Images; g.hover*g.each < len(images) {
		g.s.choose(images[g.hover*g.each].ID)
		c.Invalidate()
	}
	return true
}

func (g *sizes) Paint(r *ui.Renderer, c ui.CustomPaintContext) {
	b := c.Bounds
	g.at = b
	n, known := darkness(r.Theme), clamp01(g.known.at)
	muted := r.Theme.MutedForeground
	if known < .99 {
		text := "Working out the size…"
		if len(g.s.now.Images) == 0 {
			text = "The size shows once there is an image."
		} else if len(g.s.problems) > 0 {
			text = "The size shows once nothing is left to fix."
		} else if g.s.packer.err != nil {
			text = "It can't be packed as it is."
		}
		r.WithOpacity(1-known, func() { line(r, b.X+2, b.Y+18, fit(r, text, b.W-4, 13, 500), 13, 500, muted) })
	}
	if known < .01 {
		return
	}
	hue := tint(n)
	r.WithOpacity(known*(1-.45*clamp01(g.stale.at)), func() {
		size := line(r, b.X+2, b.Y+19, sizeText(int64(g.packed.at+.5)), 29, 720, r.Theme.Foreground)
		if g.pngs.to > g.packed.to {
			text := fmt.Sprintf("%.0f%% smaller than PNGs", 100*(1-g.packed.to/g.pngs.to))
			line(r, b.X+size+12, b.Y+24, fit(r, text, b.W-size-14, 12.5, 560), 12.5, 560, muted)
		}
		// How much of the PNGs' size it is.
		track := ui.Rect{X: b.X, Y: b.Y + 42, W: b.W, H: 8}
		r.Fill(track, 4, alpha(hue, .2))
		if g.pngs.at > 0 {
			fill := track
			fill.W = max(8, track.W*clamp01(g.packed.at/g.pngs.at))
			top, foot, _ := hotColours(n)
			shade(r, fill, 4, 90, foot, top)
		}
		text := sizeText(int64(g.pngs.at+.5)) + " as PNGs"
		if g.pngs.to == 0 { // there would be one for every frame of a clip
			text = g.moves
		}
		w, _ := r.Measure(text, 11.5, 500)
		line(r, b.X+b.W-w, b.Y+61, text, 11.5, 500, muted)

		base := b.Y + barsTop + barsHigh
		shown, lit := g.shownBar(), g.hover
		for i := range g.bars {
			x, w := g.column(i)
			h := max(2, barsHigh*clamp01(g.bars[i].at))
			a := .34
			if i == lit {
				a = .72
			}
			if i == shown {
				a = 1
			}
			round := min(4, w/2, h)
			r.Clip(ui.Rect{X: x, Y: base - h, W: w, H: h}, 0, func() { // round at the top only
				r.Fill(ui.Rect{X: x, Y: base - h, W: w, H: h + round + 1}, round, alpha(hue, a))
			})
		}
		r.Fill(ui.Rect{X: b.X, Y: base, W: b.W, H: 1}, 0, veil(n, .16))
		if lit < 0 {
			lit = shown
		}
		one, two := g.caption(lit)
		line(r, b.X+2, base+16, fitName(r, one, b.W-4, 12.5, 600), 12.5, 600, r.Theme.Foreground)
		line(r, b.X+2, base+34, fit(r, two, b.W-4, 11.5, 470), 11.5, 470, muted)
	})
	if g.s.packer.busy() { // light goes along the bar while the next figures are worked out
		track := ui.Rect{X: b.X, Y: b.Y + 42, W: b.W, H: 8}
		r.Clip(track, 4, func() {
			x := track.X + track.W*(g.sheen*1.5-.25)
			r.Shadow(ui.Rect{X: x - 10, Y: track.Y - 4, W: 20, H: 16}, 8, 26, white(.8))
		})
	}
}

// caption is about one bar: what it is, and what it is made of.
func (g *sizes) caption(i int) (one, two string) {
	p := g.s.packer.done
	if p == nil || i < 0 || i*g.each >= len(p.State.Images) {
		return "", ""
	}
	if g.each > 1 {
		from, to := i*g.each, min(len(p.State.Images), (i+1)*g.each)
		sum := 0
		for j := from; j < to; j++ {
			sum += p.Share(j)
		}
		return fmt.Sprintf("Images %s to %s", thousands(from+1), thousands(to)), sizeText(int64(sum)) + " together"
	}
	im := p.State.Images[i]
	two = sizeText(int64(p.Share(i)))
	mode := max(0, min(g.s.mode, len(p.State.Modes)-1))
	from, ok := p.Base(document.Place{Image: i, Mode: mode})
	switch {
	case im.Clip != nil:
		two += ", " + count(im.Frames(), "frame")
	case !ok:
		two += ", stored whole"
	case from.Image == i:
		two += ", " + p.State.Modes[mode] + " as changes to " + p.State.Modes[from.Mode]
	default:
		two += ", as changes to " + document.Quoted(p.State.Images[from.Image].Name)
	}
	return im.Name, two
}

// clips says how much of a file moves.
func clips(st *document.State) string {
	n, frames := 0, 0
	for _, im := range st.Images {
		if im.Clip != nil {
			n++
			frames += len(im.Clip.Frames)
		}
	}
	return count(n, "clip") + ", " + count(frames, "frame")
}
