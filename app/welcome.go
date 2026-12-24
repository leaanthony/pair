package main

import (
	"path/filepath"
	"runtime"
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
	// The window moves by its top. This has to come after hands, which would otherwise
	// take the press, and before the islands and the panels, which do.
	top := ui.FlexRow().ID("top").Absolute(ui.Px(0), ui.Px(0), ui.Length{}, ui.Px(0)).Height(ui.Px(60)).WindowDrag()
	return ui.FlexRow(back, picture, hands, top,
		s.bareView(), s.missingView(), s.welcomeView(),
		s.viewsView(), s.modesView(), s.listView(), s.inspect.view(),
		s.busyView(), s.noted.view(), s.dropView(),
		s.prompt.view(), s.unsaved.view(),
	).ID("root").Fill().OnFileDrop(s.dropped(s.take))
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
	).ID("welcome").Gap(9).Align(ui.AlignCenter).Padding(28, 44, 24, 44).NoShrink()
	return ui.FlexRow(glassy("welcome-back", card, 30).BindVisible(not(s.opened)).WithMotion(rise(40, .12))).ID("welcome-row").
		Justify(ui.JustifyCenter).Absolute(ui.Length{}, ui.Px(0), ui.Length{}, ui.Px(0)).WithBeforeLayout(func(u *ui.UI, w *ui.Widget) {
		w.Flex.Top = ui.Px(min(u.Viewport.H*.60, u.Viewport.H-300))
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
	lights := 0.0 // the room that a Mac's window buttons take
	if runtime.GOOS == "darwin" {
		lights = 70
	}
	head := ui.FlexRow(
		ui.FlexRow().Width(ui.Px(lights)).NoShrink(),
		ui.FlexRow().Grow(1),
		pill("open", 32, 28, still("", "folder-open", bare), s.openAny).AccessibleName("Open").WithTooltip("Open another file"),
		pill("add", 32, 28, still("", "image-plus", bare), s.addImages).AccessibleName("Add images").WithTooltip("Add images"),
	).ID("list-head").Align(ui.AlignCenter).Height(ui.Px(32)).Padding(0, 8).NoShrink().WindowDrag() // level with the lights
	dot := ui.NewCustom(func(r *ui.Renderer, b ui.Rect) {
		if s.doc != nil && s.doc.Dirty() {
			c := tint(darkness(r.Theme))
			glow(r, b.X+b.W/2, b.Y+b.H/2, 12, c, .5)
			r.Fill(b.Inset(1), b.W/2-1, c)
		}
	}).ID("edited").Size(9, 9).NoShrink()
	names := ui.FlexColumn(
		ui.FlexRow(ui.Text("").BindText(s.title).ID("title").FontSize(18).Weight(700).Truncate(), dot).ID("title-row").Gap(8).Align(ui.AlignCenter),
		ui.Text("").BindText(s.subtitle).ID("subtitle").FontSize(12).Muted(),
	).ID("names").Gap(1).Padding(15, 16, 10, 18).NoShrink().WindowDrag()
	return s.panel("list", leftWide, true, head, names, s.strip.view())
}
