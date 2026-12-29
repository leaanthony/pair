package main

import (
	"path/filepath"
	"strings"

	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

const welcomeRecent = 3 // how many recent files the welcome screen offers

// content is all there is in the window, back to front.
func (s *studio) content() ui.Element {
	back := ui.NewCustom(s.sky.paint).ID("sky").Absolute(ui.Px(0), ui.Px(0), ui.Px(0), ui.Px(0))
	back.Widget.Inert, back.Widget.PaintKey = true, s.sky.key
	back = stepped(back, func(u *ui.UI, dt float64) bool {
		moved := s.sky.step(u, dt)
		s.themed()
		return moved
	})
	picture, hands := s.stage.view()
	clip, part := s.lines.view()
	// The window moves by its top. This has to come after hands, which would otherwise
	// take the press, and before the menu and the modes, which do.
	top := ui.FlexRow().ID("top").Absolute(ui.Px(0), ui.Px(0), ui.Length{}, ui.Px(0)).Height(ui.Px(under())).WindowDrag()
	all := []ui.Element{back, picture, hands, top,
		s.bareView(), s.missingView(), s.welcomeView(),
		s.viewsView(), clip, part, s.listView(), s.inspect.view()}
	if drawn {
		all = append(all, s.barView())
	}
	all = append(all, s.modesView(),
		s.busyView(), s.noted.view(), s.dropView(),
		s.prompt.view(), s.unsaved.view(), s.keys.view(), s.agents.view())
	return ui.FlexRow(all...).ID("root").Fill().OnFileDrop(s.dropped(s.take))
}

// welcomeView is over the water while nothing is open.
func (s *studio) welcomeView() ui.Element {
	logo := ui.NewCustom(func(r *ui.Renderer, b ui.Rect) {
		r.Shadow(ui.Rect{X: b.X + 3, Y: b.Y + 5, W: b.W - 6, H: b.H - 4}, b.W/2, 14, black(.28))
		mark(r, b)
	}).ID("logo").Size(46, 46).NoShrink()
	recent := make([]ui.Element, welcomeRecent)
	for i := range recent {
		recent[i] = pill("recent-"+string(rune('0'+i)), 0, 32, func() face {
			if i >= len(s.kept.Recent) {
				return face{}
			}
			name := strings.TrimSuffix(filepath.Base(s.kept.Recent[i]), filepath.Ext(s.kept.Recent[i]))
			if r := []rune(name); len(r) > 24 {
				name = string(r[:12]) + "…" + string(r[len(r)-11:])
			}
			return face{text: name, icon: "clock", kind: bare}
		}, func() {
			if i < len(s.kept.Recent) {
				s.open(s.kept.Recent[i])
			}
		}).BindVisible(s.recentShown[i])
	}
	card := ui.FlexColumn(
		ui.FlexRow(logo, ui.Text("PAIR Studio").ID("welcome-title").FontSize(36).Weight(740)).ID("welcome-head").Gap(14).Align(ui.AlignCenter).WithMotion(rise(16, .34)),
		ui.Text("One small, lossless file for all your screenshots, light and dark.").ID("welcome-line").FontSize(15.5).Weight(480).
			TextAlign(ui.TextAlignCenter).WithMotion(rise(16, .42)),
		ui.FlexRow(
			pill("welcome-new", 0, 46, still("New File", "file-plus", hot), s.newDocument),
			pill("welcome-open", 0, 46, still("Open…", "folder-open", quiet), s.openAny),
		).ID("welcome-buttons").Gap(12).Padding(12, 0, 4, 0).WithMotion(rise(16, .5)),
		ui.FlexRow(recent...).ID("welcome-recent").Gap(4).Justify(ui.JustifyCenter).BindVisible(s.recentShown[0]).WithMotion(rise(12, .58)),
		ui.Text("Or drop PNGs, or a PAIR file, anywhere here.").ID("welcome-hint").FontSize(12.5).Weight(480).WithMotion(rise(12, .64)),
		ui.Text("").BindText(s.keys.hint).ID("welcome-keys").FontSize(12.5).Weight(480).WithMotion(rise(12, .7)).
			BindVisible(ui.Computed(s.keys.hint, func(text string) bool { return text != "" })),
	).ID("welcome").Gap(9).Align(ui.AlignCenter).Padding(28, 44, 24, 44).NoShrink()
	return ui.FlexRow(glassy("welcome-back", card, 30).BindVisible(not(s.opened)).WithMotion(rise(40, .12))).ID("welcome-row").
		Justify(ui.JustifyCenter).Absolute(ui.Length{}, ui.Px(0), ui.Length{}, ui.Px(0)).WithBeforeLayout(func(u *ui.UI, w *ui.Widget) {
		w.Flex.Top = ui.Px(min(u.Viewport.H*.60, u.Viewport.H-330))
	})
}

func not(p ui.Ref[bool]) ui.Ref[bool] { return ui.Computed(p, func(b bool) bool { return !b }) }

// showRecent has the welcome screen offer the recent files.
func (s *studio) showRecent() {
	for i, p := range s.recentShown {
		p.Set(i < len(s.kept.Recent))
	}
}

// listView is the panel on the left: the file's name and its images.
func (s *studio) listView() ui.Element {
	dot := ui.NewCustom(func(r *ui.Renderer, b ui.Rect) {
		if s.doc != nil && s.doc.Dirty() {
			c := tint(darkness(r.Theme))
			b.X, b.W = b.X+b.W-b.H, b.H // clear of the name
			glow(r, b.X+b.W/2, b.Y+b.H/2, 12, c, .5)
			r.Fill(b.Inset(1), b.W/2-1, c)
		}
	}).ID("edited").Size(15, 9).NoShrink()
	head := ui.FlexColumn(
		ui.FlexRow(ui.Text("").BindText(s.title).ID("title").FontSize(17).Weight(700).Truncate(), dot,
			ui.FlexRow().Grow(1),
			panelPill("open", 32, 32, still("", "folder-open", bare), s.openAny).AccessibleName("Open").WithTooltip("Open another file"),
			panelPill("add", 32, 32, still("", "image-plus", bare), s.addImages).AccessibleName("Add images").WithTooltip("Add images"),
		).ID("title-row").Align(ui.AlignCenter).Height(ui.Px(headHigh)),
		ui.Text("").BindText(s.subtitle).ID("subtitle").FontSize(12).Muted(),
	).ID("list-head").Padding(headEdge, headEdge-2, 10, 16).NoShrink()
	return s.panel("list", leftWide, true, head, s.strip.view())
}

// The panels start with a row of buttons each, at the same height.
const (
	headEdge = 10.0
	headHigh = 36.0
)
