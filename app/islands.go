package main

import (
	"fmt"
	"math"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// The switches over the stage: the modes above it, and how to look at the picture below.

func (s *studio) newModes() *segments {
	g := newSegments("modes", "Modes", modesHigh)
	g.items = func() []segment {
		if s.doc == nil { // there is only the window to turn
			return []segment{{text: "light", icon: "sun"}, {text: "dark", icon: "moon"}}
		}
		out := make([]segment, 0, len(s.now.Modes)+1)
		for m, name := range s.now.Modes {
			out = append(out, segment{text: name, icon: s.modeIcon(m)})
		}
		if len(s.now.Modes) < document.MaxModes {
			out = append(out, segment{icon: "plus", say: "Add a mode", button: true})
		}
		return out
	}
	g.chosen = func() int {
		if s.doc == nil && s.resting() {
			return 1
		}
		return s.mode
	}
	g.choose = func(i int) {
		switch {
		case s.doc == nil:
			s.turn(i == 1)
		case i == len(s.now.Modes):
			s.addMode()
		default:
			s.chooseMode(i)
		}
	}
	g.room = s.barRoom
	g.below = true
	return g
}

func (s *studio) modesView() ui.Element {
	at := 0
	menu := ui.NewContextMenu(ui.ContextMenuProps{OnAction: func(what string) {
		switch what {
		case "rename":
			s.renameMode(at)
		case "left":
			s.moveMode(at, at-1)
		case "right":
			s.moveMode(at, at+1)
		case "remove":
			s.removeMode(at)
		case "add":
			s.addMode()
		default:
			s.picked(what)
		}
	}}, s.modes.element()).ID("modes-menu").NoShrink()
	menu.Widget.OptionsAt = func(x, _ float64) []ui.SelectOption {
		if s.doc == nil {
			return s.looks()
		}
		if at = s.modes.which(x - s.modes.at.X); at < 0 || at >= len(s.now.Modes) {
			return []ui.SelectOption{{Value: "add", Label: "Add a Mode…"}}
		}
		n := len(s.now.Modes)
		return []ui.SelectOption{
			{Value: "rename", Label: "Rename…"},
			{Value: "left", Label: "Move Left", Disabled: at == 0},
			{Value: "right", Label: "Move Right", Disabled: at == n-1},
			{Kind: ui.MenuSeparator},
			{Value: "remove", Label: "Remove " + document.Quoted(s.modeName(at)), Variant: ui.Destructive, Disabled: n == 1},
		}
	}
	on := s.modes.island(s, menu)
	if drawn {
		on = s.modes.groove(menu)
	}
	return overStage(s, on).ID("modes-row").Absolute(ui.Px(level()-modesHigh/2), ui.Length{}, ui.Length{}, ui.Px(0)).
		WithMotion(rise(-14, .16))
}

func (s *studio) newViews() *segments {
	g := newSegments("views", "View", 40)
	g.items = func() []segment {
		return []segment{{text: "Reflection", icon: "sun-moon"}, {text: "Split", icon: "square-split-horizontal"}, {text: "Changes", icon: "diff"}}
	}
	g.chosen = func() int { return int(s.stage.kind) }
	g.choose = func(i int) { s.setKind(stageKind(i)) }
	g.room = func() float64 { return max(140, s.stage.hand.W-24-s.zoom.width-10) }
	return g
}

func (s *studio) newZoom() *segments {
	g := newSegments("zoom", "Zoom", 40)
	g.items = func() []segment {
		alone := segment{icon: "expand", say: "Only the picture", button: true}
		if s.alone {
			alone = segment{icon: "shrink", say: "Bring back the panels", button: true}
		}
		return []segment{
			{icon: "minus", say: "Zoom out", button: true},
			{text: s.zoomText(), button: true, least: 62},
			{icon: "plus", say: "Zoom in", button: true},
			{icon: "maximize", say: "Fit the window", button: true},
			alone,
		}
	}
	g.choose = func(i int) {
		switch i {
		case 0:
			s.stage.zoomBy(1 / 1.5)
		case 1:
			s.stage.zoomTo(1)
		case 2:
			s.stage.zoomBy(1.5)
		case 3:
			s.stage.setFit()
		case 4:
			s.onlyPicture()
		}
		s.redraw()
	}
	return g
}

func (s *studio) zoomText() string {
	z := s.stage.shownZoom() * 100
	if z < 10 {
		return fmt.Sprintf("%.1f%%", z)
	}
	return fmt.Sprintf("%d%%", int(math.Round(z)))
}

func (s *studio) viewsView() ui.Element {
	has := ui.Computed2(s.opened, s.bare, func(open, bare bool) bool { return open && !bare })
	return overStage(s, s.views.island(s, s.views.element()), s.zoom.island(s, s.zoom.element())).ID("views-row").Gap(10).
		Absolute(ui.Length{}, ui.Length{}, ui.Px(18), ui.Px(0)).BindVisible(has).WithMotion(rise(26, .2))
}

// howToFill says how to get what is missing in the mode shown. A clip needs another recording.
func (s *studio) howToFill(film bool) string {
	if !film {
		if canPaste {
			return "Drop a PNG here, paste one, or choose it."
		}
		return "Drop a PNG here, or choose it."
	}
	theme := ""
	switch light, dark := sides(s.now.Modes); s.mode {
	case light:
		theme = "Light"
	case dark:
		theme = "Dark"
	default:
		return "They have to be recorded as well."
	}
	keys := s.keysFor("capture")
	switch {
	case s.camera.setDark == nil || s.camera.front == nil:
		return "Swap the theme, and record the same again."
	case keys == "":
		return "Record the same again: Clip, " + theme + "."
	}
	return "Record the same again: " + human(keys) + ", Clip, " + theme + "."
}

// missingView is over the empty place of a picture that an image does not have yet.
func (s *studio) missingView() ui.Element {
	other := func() int { // a mode that has one
		if i := s.now.Index(s.image); i >= 0 {
			for by := range s.now.Modes {
				if m := (s.mirror + by) % len(s.now.Modes); s.now.Images[i].Pics[m] != nil {
					return m
				}
			}
		}
		return -1
	}
	card := ui.FlexColumn(
		ui.NewCustom(func(r *ui.Renderer, b ui.Rect) {
			c := tint(darkness(r.Theme))
			glow(r, b.X+b.W/2, b.Y+b.H/2, 40, c, .3)
			_ = r.DrawIcon(b.Inset(6), icon("image-plus"), ui.IconOptions{Color: c, StrokeWidth: 1.7})
		}).ID("missing-icon").Size(52, 52).NoShrink(),
		ui.Text("").BindText(s.missingText).ID("missing-text").FontSize(19).Weight(660),
		ui.Text("").BindText(s.getIt).ID("missing-hint").FontSize(13.5).Muted(),
		ui.FlexRow(
			pill("missing-choose", 0, 38, still("Choose a PNG…", "folder-open", hot), func() { s.choosePicture(s.image, s.mode) }).BindVisible(not(s.missingFilm)),
			pill("missing-same", 0, 38, func() face {
				m := other()
				one := " one"
				if s.missingFilm.Get() {
					one = " ones"
				}
				return face{text: "Use the " + s.modeName(m) + one, icon: "copy", kind: quiet, off: m < 0}
			}, func() { s.useMode(s.image, other(), s.mode) }),
		).ID("missing-buttons").Gap(10).Padding(10, 0, 0, 0),
	).ID("missing").Center().Gap(6).OnFileDrop(s.dropped(func(paths []string) { s.fill(s.image, s.mode, paths) }))
	return card.Absolute(ui.Px(0), ui.Length{}, ui.Length{}, ui.Px(0)).WithBeforeLayout(func(_ *ui.UI, w *ui.Widget) {
		g := s.stage
		b := ui.Rect{X: g.x.to, Y: g.y.to, W: g.w * g.zoom.to, H: g.h * g.zoom.to}
		if more := 380 - b.W; more > 0 { // a small picture still has room for the question
			b.X, b.W = b.X-more/2, 380
		}
		if more := 200 - b.H; more > 0 {
			b.Y, b.H = b.Y-more/2, 200
		}
		w.Flex.Left, w.Flex.Top, w.Flex.Width, w.Flex.Height = ui.Px(b.X), ui.Px(b.Y), ui.Px(b.W), ui.Px(b.H)
	}).BindVisible(s.missing).WithMotion(rise(14, .06))
}

// bareView is the place for the first pictures of a new file.
func (s *studio) bareView() ui.Element {
	lit, march := soft(0), 0.0 // while files are over the window
	box := ui.NewCustom(func(r *ui.Renderer, b ui.Rect) {
		n, t := darkness(r.Theme), clamp01(lit.at)
		b = grow(b, -44)
		surface(r, b, 26)
		r.Fill(b, 26, alpha(r.Theme.Card, .55*t))
		r.Border(b, 26, 2, alpha(tint(n), t))
		dashed(r, b.Inset(10), 18, alpha(tint(n), .55+.45*t), march)
	}).ID("bare-back").Absolute(ui.Px(-44), ui.Px(-44), ui.Px(-44), ui.Px(-44))
	box.Widget.Inert = true
	box = stepped(box, func(u *ui.UI, dt float64) bool {
		if lit.to = 0; s.dragging {
			lit.to = 1
		}
		moved := lit.step(dt, u.ReducedMotion)
		if s.dragging && !u.ReducedMotion {
			march -= dt * 34
			moved = true
		}
		return moved
	})
	buttons := []ui.Element{pill("bare-choose", 0, 42, still("Choose PNGs…", "image-plus", hot), s.addImages)}
	if canPaste {
		buttons = append(buttons, pill("bare-paste", 0, 42, still("Paste", "clipboard", quiet), s.paste))
	}
	card := ui.FlexColumn(box,
		ui.NewCustom(func(r *ui.Renderer, b ui.Rect) {
			c := tint(darkness(r.Theme))
			glow(r, b.X+b.W/2, b.Y+b.H/2, 44, c, .3)
			_ = r.DrawIcon(b.Inset(6), icon("images"), ui.IconOptions{Color: c, StrokeWidth: 1.6})
		}).ID("bare-icon").Size(58, 58).NoShrink(),
		ui.Text("Drop your screenshots here").ID("bare-title").FontSize(23).Weight(680),
		ui.Text("Their names sort them out: login.light.png and login.dark.png become one image in two modes.").
			ID("bare-hint").FontSize(14).Muted().MaxWidth(ui.Px(360)).TextAlign(ui.TextAlignCenter),
		ui.FlexRow(buttons...).ID("bare-buttons").Gap(10).Padding(12, 0, 0, 0),
	).ID("bare").Center().Gap(8).Width(ui.Percent(100)).MaxWidth(ui.Px(480)).Height(ui.Px(300))
	return overStage(s, card.BindVisible(s.bare).WithMotion(rise(22, .1))).ID("bare-row").Padding(0, 12, 0, 12).Absolute(ui.Px(0), ui.Length{}, ui.Length{}, ui.Px(0)).WithBeforeLayout(func(u *ui.UI, w *ui.Widget) {
		w.Flex.Top = ui.Px(min(u.Viewport.H*.55, u.Viewport.H-330)) // over the water
		w.Flex.Left, w.Flex.Width = ui.Px(s.stage.hand.X), ui.Px(s.stage.hand.W)
	})
}

// dropView says what a drop would do, while files are over the window. A file with no
// images yet says so itself.
func (s *studio) dropView() ui.Element {
	in, march := soft(0), 0.0
	e := ui.NewCustom(func(r *ui.Renderer, b ui.Rect) {
		t := clamp01(in.at)
		if t < .01 {
			return
		}
		n := darkness(r.Theme)
		r.WithOpacity(t, func() {
			g := s.stage.hand
			box := ui.Rect{X: g.X + 14, Y: under() + 4, W: g.W - 28, H: b.H - under() - 4 - 72}
			if !s.isOpen() {
				box = ui.Rect{X: 18, Y: under() + 8, W: b.W - 36, H: b.H - under() - 8 - 18}
			}
			box = grow(box, 8*(1-t))
			r.Fill(box, 24, alpha(tint(n), .10))
			dashed(r, box, 24, alpha(tint(n), .95), march)
			text := "Drop PNGs to add them"
			if !s.isOpen() {
				text = "Drop a PAIR file to open it, or PNGs to make one"
			}
			w, _ := r.Measure(text, 15, 640)
			p := ui.Rect{X: box.X + (box.W-w)/2 - 24, Y: box.Y + box.H - 76, W: w + 48, H: 46}
			surface(r, p, 23)
			line(r, p.X+24, p.Y+23, text, 15, 640, r.Theme.Foreground)
		})
	}).ID("drop").Absolute(ui.Px(0), ui.Px(0), ui.Px(0), ui.Px(0))
	e.Widget.Inert = true
	return stepped(e, func(u *ui.UI, dt float64) bool {
		on := s.dragging && !s.bare.Get() && !s.asking()
		if in.to = 0; on {
			in.to = 1
		}
		moved := in.step(dt, u.ReducedMotion)
		if on && !u.ReducedMotion {
			march -= dt * 34
			moved = true
		}
		return moved
	})
}
