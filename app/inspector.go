package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/leaanthony/pair"
	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// inspector is the panel on the right: the image's name and pictures, and the file as a
// save would write it.
type inspector struct {
	s            *studio
	has          *ui.Property[bool] // an image is shown
	name, wrong  *ui.Property[string]
	facts        *ui.Property[string]
	naming       int // the image that the name field is about
	slots        [document.MaxModes]*slot
	more         *ui.Property[bool] // there can be another mode
	depth        *ui.Property[float64]
	depthSays    *ui.Property[string]
	colour       *ui.Property[string]
	colours      *ui.Property[string]
	coloursShown *ui.Property[bool]
	sizes        *sizes
}

func newInspector(s *studio) *inspector {
	g := &inspector{s: s, has: ui.NewProperty(false), name: ui.NewProperty(""), wrong: ui.NewProperty(""), facts: ui.NewProperty(""),
		more: ui.NewProperty(true), depth: ui.NewProperty(4.0), depthSays: ui.NewProperty(""), colour: ui.NewProperty("auto"), colours: ui.NewProperty(""),
		coloursShown: ui.NewProperty(false), sizes: newSizes(s)}
	for m := range g.slots {
		g.slots[m] = &slot{g: g, m: m, shown: ui.NewProperty(false), over: soft(0), on: soft(0), seen: soft(0), shake: lively(0)}
		g.slots[m].over.stiff, g.slots[m].over.damp = 260, 30
	}
	return g
}

var policies = []struct {
	key, name string
	policy    pair.Policy
}{
	{"auto", "Automatic", pair.Auto},
	{"srgb", "Convert to sRGB", pair.ForceSRGB},
	{"keep", "Keep the profile", pair.KeepProfile},
}

// changed has the panel follow the document, and what is chosen in it.
func (g *inspector) changed() {
	s := g.s
	i := s.now.Index(s.image)
	g.has.Set(i >= 0)
	for m, sl := range g.slots {
		sl.shown.Set(i >= 0 && m < len(s.now.Modes))
		sl.describe()
	}
	g.more.Set(i >= 0 && len(s.now.Modes) < document.MaxModes)
	if i >= 0 {
		im := s.now.Images[i]
		g.naming = im.ID
		g.name.Set(im.Name)
		g.wrong.Set("")
		w, h := im.Size()
		facts := []string{fmt.Sprintf("%d × %d", w, h)}
		space := "sRGB"
		for _, p := range im.Pics {
			if p != nil && p.Space != nil {
				space = p.Space.String()
			}
		}
		g.facts.Set(strings.Join(append(facts, space, fmt.Sprintf("%d of %s", i+1, thousands(len(s.now.Images)))), "  ·  "))
	}
	g.depth.Set(float64(s.now.Depth))
	g.sayDepth(s.now.Depth)
	for _, p := range policies {
		if p.policy == s.now.Colour {
			g.colour.Set(p.key)
		}
	}
	g.packed()
}

func (g *inspector) sayDepth(n int) {
	switch n {
	case 0:
		g.depthSays.Set("Every image on its own")
	case 1:
		g.depthSays.Set("Up to 1 other image")
	default:
		g.depthSays.Set(fmt.Sprintf("Up to %d other images", n))
	}
}

// packed has it follow the file, when that has been made.
func (g *inspector) packed() {
	g.sizes.changed()
	text := ""
	if p := g.s.packer.done; p != nil {
		text = p.Colours()
	}
	g.colours.Set(text)
	g.coloursShown.Set(text != "")
}

// nudge shakes the place of a mode, to say that something is missing there.
func (g *inspector) nudge(m int) {
	if m >= 0 && m < len(g.slots) {
		g.slots[m].shake.vel = 26
		g.slots[m].shake.at = .001
	}
}

func (g *inspector) rename(name string) {
	id := g.naming
	if g.s.doc == nil || g.s.now.Index(id) < 0 {
		return
	}
	if err := g.s.doc.Edit("Rename Image", func(st *document.State) error { return st.Rename(id, name) }); err != nil {
		g.wrong.Set(sentence(err))
		return
	}
	g.wrong.Set("")
	if g.s.doc.State() != g.s.now {
		g.s.follow(false)
	}
}

func heading(text string) ui.Element { return ui.Text(text).FontSize(12.5).Weight(640).Muted() }

func (g *inspector) view() ui.Element {
	s := g.s
	header := ui.FlexRow(
		panelPill("undo", 34, 34, func() face {
			undo, _ := s.steps()
			return face{icon: "undo-2", kind: bare, off: undo == ""}
		}, s.undo).AccessibleName("Undo").WithTooltip("Undo"),
		panelPill("redo", 34, 34, func() face {
			_, redo := s.steps()
			return face{icon: "redo-2", kind: bare, off: redo == ""}
		}, s.redo).AccessibleName("Redo").WithTooltip("Redo"),
		panelPill("export", 34, 34, func() face { return face{icon: "image-down", kind: bare, off: len(s.now.Images) == 0} }, s.exportAll).
			AccessibleName("Export PNGs").WithTooltip("Export every picture as a PNG"),
		ui.FlexRow().Grow(1),
		panelPill("save", 0, headHigh, s.saveFace, func() { s.save(nil) }),
	).ID("actions").Align(ui.AlignCenter).Gap(2).Padding(headEdge, headEdge+4, 8, headEdge-2).NoShrink()

	name := ui.Field(ui.Input().ID("name").BindValue(g.name).BindError(g.wrong).OnCommit(g.rename)).ID("name-field").Fluid()
	image := ui.FlexColumn(
		name,
		ui.Text("").BindText(g.facts).ID("facts").FontSize(12).Muted().Truncate().Padding(0, 2),
	).ID("image").Gap(7).BindVisible(g.has).NoShrink()

	slots := []ui.Element{heading("Pictures").ID("pictures-heading").Padding(0, 0, 2, 2)}
	for m := range g.slots {
		slots = append(slots, g.slots[m].view())
	}
	slots = append(slots, panelPill("add-mode", 0, 32, still("Add a mode", "plus", bare), s.addMode).BindVisible(g.more).AlignSelf(ui.AlignStart))
	pictures := ui.FlexColumn(slots...).ID("pictures").Gap(6).BindVisible(g.has).NoShrink()

	choices := make([]ui.SelectOption, len(policies))
	for i, p := range policies {
		choices[i] = ui.SelectOption{Value: p.key, Label: p.name}
	}
	how := ui.FlexColumn(
		heading("The file").ID("file-heading").Padding(0, 0, 0, 2),
		g.sizes.view(),
		ui.FlexRow(ui.Text("Builds on").ID("depth-label").FontSize(13).Weight(560).Grow(1), ui.Text("").BindText(g.depthSays).ID("depth-says").FontSize(12).Muted()).
			ID("depth-row").Align(ui.AlignCenter).Padding(8, 2, 0, 2),
		ui.Slider().ID("depth").Range(0, 16).Step(1).BindNumber(g.depth).AccessibleName("How many other images one image may build on").
			OnChange(func(v float64) { g.sayDepth(int(math.Round(v))) }).
			OnCommit(func(v float64) { s.setDepth(int(math.Round(v))) }).Fluid(),
		ui.Text("More makes a smaller file. Fewer makes one image quicker to show.").ID("depth-hint").FontSize(11.5).Muted().Padding(0, 2),
		ui.FlexRow(ui.Text("Colours").ID("colour-label").FontSize(13).Weight(560).Grow(1),
			ui.Select().ID("colour").Options(choices).BindValue(g.colour).AccessibleName("Colours").OnChange(func(key string) {
				for _, p := range policies {
					if p.key == key {
						s.setColour(p.policy)
					}
				}
			}).Width(ui.Px(164))).
			ID("colour-row").Align(ui.AlignCenter).Padding(8, 0, 0, 2),
		ui.Text("").BindText(g.colours).ID("colours").FontSize(11.5).Muted().Padding(0, 2).BindVisible(g.coloursShown),
	).ID("file").Gap(8).NoShrink()

	body := ui.ScrollArea(ui.FlexColumn(image, pictures, how).ID("inspector-body").Gap(20).Padding(6, 10, 10, 14).Width(ui.Percent(100))).
		ID("inspector-scroll").Grow(1).Basis(ui.Px(0)).MinHeight(ui.Px(0)).Width(ui.Percent(100))
	body.Widget.ScrollArea = &ui.ScrollAreaOptions{FadeWidth: 24, Scrollbars: &ui.ScrollbarStyle{Mode: ui.ScrollbarsOverlay, Thickness: 5, HoverThickness: 8}}
	// The bar keeps clear of the panel's round corner.
	room := ui.FlexColumn(body).ID("inspector-room").Grow(1).Basis(ui.Px(0)).MinHeight(ui.Px(0)).Padding(0, 4, 8, 0)
	return s.panel("inspector", rightWide, false, header, room)
}

// steps names what undo and redo would do.
func (s *studio) steps() (undo, redo string) {
	if s.doc == nil {
		return "", ""
	}
	return s.doc.Steps()
}

// saveFace is what the button to save says: that, or what is in the way of it.
func (s *studio) saveFace() face {
	switch n := len(s.problems); {
	case s.doc == nil || len(s.now.Images) == 0:
		return face{text: "Save", icon: "save", kind: hot, off: true}
	case n > 0:
		return face{text: fmt.Sprintf("%s to fix", thousands(n)), icon: "triangle-alert", kind: quiet}
	case !s.doc.Dirty() && s.doc.Path() != "":
		return face{text: "Saved", icon: "check", kind: quiet, says: true}
	}
	return face{text: "Save", icon: "save", kind: hot}
}

// slot is an image's place for a mode's picture. A press shows the mode, or chooses a
// picture if there is none.
type slot struct {
	g     *inspector
	m     int
	shown *ui.Property[bool]
	over  spring // the pointer is over it
	on    spring // its mode is the one shown
	seen  spring // its small picture
	shake spring
	march float64
	says  string
}

const slotHigh = 70.0

func (sl *slot) id() string { return "slot-" + strconv.Itoa(sl.m) }

func (sl *slot) picture() *document.Picture { return sl.g.s.now.Picture(sl.g.s.image, sl.m) }

// describe is what the slot is called to those who can't see it.
func (sl *slot) describe() {
	s := sl.g.s
	name, p := s.modeName(sl.m), sl.picture()
	switch {
	case p == nil:
		sl.says = "Add the " + name + " picture"
	case s.mode == sl.m:
		sl.says = fmt.Sprintf("%s picture, %d by %d, shown", name, p.W, p.H)
	default:
		sl.says = fmt.Sprintf("Show the %s picture, %d by %d", name, p.W, p.H)
	}
}

func (sl *slot) press() {
	if s := sl.g.s; sl.picture() == nil {
		s.choosePicture(s.image, sl.m)
	} else {
		s.chooseMode(sl.m)
	}
}

func (sl *slot) view() ui.Element {
	s, m := sl.g.s, sl.m
	button := ui.Button("").ID(sl.id()).Width(ui.Percent(100)).Height(ui.Px(slotHigh)).OnClick(sl.press)
	button.Widget.Accessibility = &ui.AccessibilityOptions{Label: &sl.says}
	button.Widget.PaintControl = func(r *ui.Renderer, w *ui.Widget, st ui.ControlState) bool {
		sl.paint(r, w.Bounds, st.Focused)
		return true
	}
	menu := sl.id() + "-menu"
	more := panelPill(sl.id()+"-more", 28, 28, still("", "ellipsis", bare), func() {
		if u := s.view.UI; u != nil {
			b, _ := u.Bounds(sl.id() + "-more")
			_ = u.OpenContextMenu(menu, b.X+b.W/2, b.Y+b.H-2)
		}
	}).AccessibleName("More for this picture").Absolute(ui.Px((slotHigh-28)/2), ui.Px(8), ui.Length{}, ui.Length{})
	e := ui.NewContextMenu(ui.ContextMenuProps{OnAction: sl.act}, stepped(button, sl.step), more).ID(menu).Width(ui.Percent(100)).NoShrink()
	e.Widget.OptionsAt = func(float64, float64) []ui.SelectOption { return sl.options() }
	return e.BindVisible(sl.shown).OnFileDrop(s.dropped(func(paths []string) { s.fill(s.image, m, paths) }))
}

func (sl *slot) options() []ui.SelectOption {
	s := sl.g.s
	p := sl.picture()
	word := "Choose a PNG…"
	if p != nil {
		word = "Replace…"
	}
	out := []ui.SelectOption{{Value: "choose", Label: word}}
	if canPaste {
		out = append(out, ui.SelectOption{Value: "paste", Label: "Paste"})
	}
	for m := range s.now.Modes {
		if o := s.now.Picture(s.image, m); o != nil && o != p && len(out) < 8 {
			out = append(out, ui.SelectOption{Value: "use:" + strconv.Itoa(m), Label: "Use the " + s.modeName(m) + " Picture"})
		}
	}
	out = append(out, ui.SelectOption{Value: "export", Label: "Export as PNG…", Disabled: p == nil},
		ui.SelectOption{Kind: ui.MenuSeparator},
		ui.SelectOption{Value: "rename", Label: "Rename the Mode…"},
		ui.SelectOption{Value: "remove", Label: "Remove Picture", Variant: ui.Destructive, Disabled: p == nil})
	return out
}

func (sl *slot) act(what string) {
	s := sl.g.s
	switch what {
	case "choose":
		s.choosePicture(s.image, sl.m)
	case "paste":
		s.pasteInto(s.image, sl.m)
	case "export":
		s.exportPicture(s.image, sl.m)
	case "rename":
		s.renameMode(sl.m)
	case "remove":
		s.removePicture(s.image, sl.m)
	default:
		if from, ok := strings.CutPrefix(what, "use:"); ok {
			if m, err := strconv.Atoi(from); err == nil {
				s.useMode(s.image, m, sl.m)
			}
		}
	}
}

func (sl *slot) step(u *ui.UI, dt float64) bool {
	s := sl.g.s
	sl.over.to, sl.on.to = 0, 0
	if h := u.Hovered(); h == sl.id() || h == sl.id()+"-more" {
		sl.over.to = 1
	}
	if s.mode == sl.m {
		sl.on.to = 1
	}
	moved := sl.over.step(dt, u.ReducedMotion)
	moved = sl.on.step(dt, u.ReducedMotion) || moved
	moved = sl.seen.step(dt, u.ReducedMotion) || moved
	moved = sl.shake.step(dt, u.ReducedMotion) || moved
	if s.dragging && sl.picture() == nil && !u.ReducedMotion {
		sl.march -= dt * 34
		moved = true
	}
	return moved
}

func (sl *slot) paint(r *ui.Renderer, b ui.Rect, focused bool) {
	s := sl.g.s
	if sl.m >= len(s.now.Modes) {
		return
	}
	n, p := darkness(r.Theme), sl.picture()
	on, over := clamp01(sl.on.at), clamp01(sl.over.at)
	b = ui.Rect{X: b.X + 9*sl.shake.at, Y: b.Y, W: b.W, H: b.H}
	c := tint(n)
	const round = inner
	if p != nil {
		r.Fill(b, round, mix(white(.38+.2*over), white(.045+.045*over), n))
		if on > .01 {
			shade(r, b, round, 100, alpha(c, lerp(.30, .24, n)*on), alpha(c, lerp(.12, .07, n)*on))
			r.Border(b, round, 1, alpha(c, .3*on))
		}
		rim(r, b, round, lerp(.75, .16+.1*on, n), lerp(.3, .04, n))
	} else {
		lit := max(over, on*.35)
		if s.dragging {
			lit = 1
		}
		r.Fill(b, round, alpha(c, .06+.09*lit))
		dashed(r, b, round, alpha(c, .5+.4*lit), sl.march)
	}
	box := ui.Rect{X: b.X + 8, Y: b.Y + 8, W: 82, H: b.H - 16}
	name := s.modeName(sl.m)
	x, room := box.X+box.W+12, b.W-box.W-20-44
	if p == nil {
		_ = r.DrawIcon(ui.Rect{X: box.X + box.W/2 - 12, Y: box.Y + box.H/2 - 12, W: 24, H: 24}, icon("image-plus"), ui.IconOptions{Color: c, StrokeWidth: 1.8})
	} else {
		k := min(box.W/float64(p.W), box.H/float64(p.H))
		t := ui.Rect{W: max(6, float64(p.W)*k), H: max(6, float64(p.H)*k)}
		t.X, t.Y = box.X+(box.W-t.W)/2, box.Y+(box.H-t.H)/2
		m := s.thumbs.small([]*document.Picture{p}, int(math.Ceil(t.W*2)), int(math.Ceil(t.H*2)))
		if sl.seen.to = 0; m != nil {
			sl.seen.to = 1
		}
		r.Shadow(ui.Rect{X: t.X + 1, Y: t.Y + 2, W: t.W - 2, H: t.H}, 5, 8, black(lerp(.18, .42, n)))
		if a := clamp01(sl.seen.at); m != nil {
			r.WithOpacity(max(a, .001), func() { picture(r, b, t, m, 5) })
		}
		r.Border(t, 5, 1, mix(black(.12), white(.16), n))
	}
	_ = r.DrawIcon(ui.Rect{X: x, Y: b.Y + b.H/2 - 18, W: 14, H: 14}, icon(s.modeIcon(sl.m)), ui.IconOptions{Color: mix(r.Theme.MutedForeground, r.Theme.Foreground, on), StrokeWidth: 2.3})
	line(r, x+20, b.Y+b.H/2-11, fitName(r, name, room-20, 13.5, 620), 13.5, 620, r.Theme.Foreground)
	under, wrong := sl.under(p)
	ink := r.Theme.MutedForeground
	if wrong {
		ink = warning(n)
	}
	line(r, x, b.Y+b.H/2+10, fit(r, under, room, 11.5, 470), 11.5, 470, ink)
	if focused {
		r.Border(b.Inset(1), round-1, 2, r.Theme.Ring)
	}
}

// under is the line under a slot's name, and whether it is about something wrong.
func (sl *slot) under(p *document.Picture) (string, bool) {
	if p == nil && canPaste {
		return "Drop, paste or choose", false
	}
	if p == nil {
		return "Drop or choose", false
	}
	i := sl.g.s.now.Index(sl.g.s.image)
	if w, h := sl.g.s.now.Images[i].Size(); p.W != w || p.H != h {
		return fmt.Sprintf("Must be %d × %d", w, h), true
	}
	if n := p.KnownPNGSize(); n > 0 {
		return sizeText(n) + " as a PNG", false
	}
	return fmt.Sprintf("%d × %d", p.W, p.H), false
}

// thicker makes a pane harder to see through while an image is behind it, looked at
// closely.
func (s *studio) thicker(radius float64) func(*ui.Renderer, ui.Rect) {
	return func(r *ui.Renderer, b ui.Rect) {
		if t := 1 - s.stage.whole(); t > .01 {
			r.Fill(b, radius, alpha(r.Theme.Popover, .55*t))
		}
	}
}

// panel is a pane of glass down one side of the window, under the bar.
func (s *studio) panel(id string, wide float64, left bool, children ...ui.Element) ui.Element {
	e := glassy(id+"-back", ui.FlexColumn(children...).ID(id), corner, s.thicker(corner)).Width(ui.Px(wide)).BindVisible(s.panels)
	if left {
		return e.Absolute(ui.Px(under()), ui.Length{}, ui.Px(edge), ui.Px(edge)).WithMotion(slide(-70, .02))
	}
	return e.Absolute(ui.Px(under()), ui.Px(edge), ui.Px(edge), ui.Length{}).WithMotion(slide(70, .08))
}
