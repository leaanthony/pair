package main

import (
	"fmt"
	"image/color"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// A clip can have a theme that was worked out from the one it was recorded in. Some of the colours in
// that are a guess. The panel has those of the frame that is shown, and what is wrong can be changed
// there. It is so in all of the clip then.

// tints is that part of the panel.
type tints struct {
	s      *studio
	on     *ui.Property[bool] // a theme of the clip was worked out
	hint   *ui.Property[string]
	mode   int             // which one that is
	all    []document.Tint // the colours in the frame, the most common first
	shown  [mostTints]*ui.Property[bool]
	says   [mostTints]string
	chosen document.Tint // the one to change,
	at     int           // which of them that is, or -1
	some   *ui.Property[bool]
	was    *ui.Property[string] // what it was recorded as
	picker *ui.ColorPicker
}

const (
	mostTints = 12
	tintSide  = 36.0
)

func newTints(s *studio) *tints {
	g := &tints{s: s, on: ui.NewProperty(false), hint: ui.NewProperty(""), at: -1, some: ui.NewProperty(false), was: ui.NewProperty("")}
	for i := range g.shown {
		g.shown[i] = ui.NewProperty(false)
	}
	g.picker = ui.NewColorPicker(ui.ColorPickerOptions{Compact: true, OnCommit: func(is color.NRGBA) {
		if g.at >= 0 {
			g.change(s.image, g.chosen, is)
		}
	}})
	return g
}

// framed has it follow the frame that is shown.
func (g *tints) framed() {
	s := g.s
	g.mode, g.all, g.at = -1, nil, -1
	if c := s.lines.clip; c != nil {
		for m, p := range c.Frames[s.lines.frame].Pics {
			if p != nil && p.Guessed() && (g.mode < 0 || m == s.mode) {
				g.mode, g.all = m, p.Tints()
			}
		}
	}
	g.all = g.all[:min(len(g.all), mostTints)]
	for i := range g.shown {
		if g.shown[i].Set(i < len(g.all)); i >= len(g.all) {
			continue
		}
		t := g.all[i]
		if g.says[i] = fmt.Sprintf("%s, recorded as %s", hex(t.Shade.Is), hex(t.Shade.Was)); t.Same(g.chosen) {
			g.at, g.chosen = i, t
			g.was.Set("Was " + hex(t.Shade.Was))
			g.picker.SetColor(solidly(t.Shade.Is))
		}
	}
	g.some.Set(g.at >= 0)
	if g.on.Set(g.mode >= 0); g.mode < 0 {
		return
	}
	says := "Press one that is wrong, and change it."
	if len(g.all) == 0 {
		says = "None of those in this frame is."
	}
	g.hint.Set("The " + s.modeName(g.mode) + " theme was worked out from the recording, so its colours can be a guess. " + says)
}

func hex(c [3]uint8) string { return ui.FormatHexColor(solidly(c), false) }

func solidly(c [3]uint8) color.NRGBA { return color.NRGBA{R: c[0], G: c[1], B: c[2], A: 255} }

// press chooses a colour, and shows the theme that it is in.
func (g *tints) press(i int) {
	if i >= len(g.all) {
		return
	}
	g.chosen = g.all[i]
	g.s.chooseMode(g.mode)
	g.framed()
	g.s.redraw()
}

// change has a colour be another one in all of a clip.
func (g *tints) change(image int, t document.Tint, is color.NRGBA) {
	s, i := g.s, g.s.now.Index(image)
	if i < 0 || s.now.Images[i].Clip == nil {
		return
	}
	doc, was := s.doc, s.now.Images[i].Clip
	s.work("Changing the colour…", func() func() {
		c, err := was.Tinted(t, [3]uint8{is.R, is.G, is.B}, func(done, all int) {
			s.progress(fmt.Sprintf("Changing the colour, %d%%", done*100/all))
		})
		return func() {
			switch i := s.now.Index(image); {
			case err != nil:
				s.tell(err)
			case s.doc != doc || i < 0:
			case s.now.Images[i].Clip != was: // that was cut meanwhile
				g.change(image, t, is)
			default:
				_ = s.edit("Change Colour", func(st *document.State) error { return st.Film(image, c) })
			}
		}
	})
}

func (g *tints) view() ui.Element {
	swatches := make([]ui.Element, mostTints)
	for i := range swatches {
		b := ui.Button("").ID(fmt.Sprintf("tint-%d", i)).Width(ui.Px(tintSide)).Height(ui.Px(tintSide)).NoShrink().OnClick(func() { g.press(i) })
		b.Widget.Accessibility = &ui.AccessibilityOptions{Label: &g.says[i]}
		b.Widget.PaintControl = func(r *ui.Renderer, w *ui.Widget, st ui.ControlState) bool {
			g.paint(r, w.Bounds, i, st)
			return true
		}
		swatches[i] = b.BindVisible(g.shown[i])
	}
	return ui.FlexColumn(
		heading("Guessed colours").ID("tints-heading").Padding(0, 0, 0, 2),
		ui.FlexRow(swatches...).ID("tints-all").Wrap().Gap(8).Padding(0, 2),
		ui.FlexRow(
			ui.Text("").BindText(g.was).ID("tint-was").FontSize(12).Muted().Truncate().Grow(1).Basis(ui.Px(0)),
			g.picker.Element("tint").Width(ui.Px(134)).NoShrink(),
		).ID("tint-row").Gap(8).Align(ui.AlignCenter).Padding(2, 0, 0, 2).BindVisible(g.some),
		ui.Text("").BindText(g.hint).ID("tints-hint").FontSize(11.5).Muted().Padding(0, 2),
	).ID("tints").Gap(8).BindVisible(g.on).NoShrink()
}

// paint shows a colour on what it lies on: something wide as that, and what is thin as letters.
func (g *tints) paint(r *ui.Renderer, b ui.Rect, i int, st ui.ControlState) {
	if i >= len(g.all) {
		return
	}
	const round = 9.0
	t, n := g.all[i], darkness(r.Theme)
	is := solidly(t.Shade.Is)
	r.Fill(b, round, solidly(t.On.Is))
	switch {
	case t.Part == document.Stroke:
		w, _ := r.Measure("Aa", 15, 640)
		line(r, b.X+(b.W-w)/2, b.Y+b.H/2, "Aa", 15, 640, is)
	case t.Part == document.Layer:
		ink := white(.8)
		if is.R > 140 {
			ink = black(.6)
		}
		_ = r.DrawIcon(b.Inset(9), icon("layers"), ui.IconOptions{Color: ink, StrokeWidth: 1.8})
	case t.On != t.Shade:
		r.Fill(b.Inset(8), 5, is)
	}
	r.Border(b, round, 1, veil(n, .22))
	if i == g.at || st.Hovered {
		r.Border(grow(b, 3), round+3, 2, alpha(tint(n), map[bool]float64{true: 1, false: .45}[i == g.at]))
	}
	if st.Focused {
		r.Border(b.Inset(1), round-1, 2, r.Theme.Ring)
	}
}
