package main

import (
	"math"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/animations"
)

// notice is a line that comes up over the stage, says what happened, and goes.
type notice struct {
	s         *studio
	on, hasDo *ui.Property[bool]
	text      *ui.Property[string]
	icon      string
	button    string
	press     func()
	turn      int
	until     *document.State // it goes once the document is not this any more
}

func newNotice(s *studio) notice {
	return notice{s: s, on: ui.NewProperty(false), hasDo: ui.NewProperty(false), text: ui.NewProperty("")}
}

// show says something. With a button, it also offers something to do about it.
func (n *notice) show(text, icon, button string, press func()) {
	n.turn++
	turn := n.turn
	n.icon, n.button, n.press, n.until = icon, button, press, nil
	n.text.Set(text)
	n.hasDo.Set(press != nil)
	n.on.Set(true)
	if n.s.view != nil {
		n.s.view.UI.Announce(text)
	}
	stay := 2600*time.Millisecond + time.Duration(len(text))*42*time.Millisecond // as long as it takes to read
	if press != nil {
		stay += 2500 * time.Millisecond
	}
	time.AfterFunc(stay, func() {
		n.s.post(func() {
			if n.turn == turn {
				n.on.Set(false)
			}
		})
	})
}

// stay has it not go by itself. It returns what turn has until something else is said.
func (n *notice) stay() int {
	n.turn++
	return n.turn
}

// offer says what was taken out, with a way to have it back for as long as that is the
// last thing that was done.
func (n *notice) offer(text string) {
	n.show(text, "trash", "Undo", n.s.undo)
	n.until = n.s.now
}

// follow has it go if it is about a document that is not like that any more.
func (n *notice) follow() {
	if n.until != nil && n.until != n.s.now {
		n.until = nil
		n.on.Set(false)
	}
}

func (s *studio) say(text string) { s.noted.show(text, "circle-check", "", nil) }

func (s *studio) tell(err error) {
	if err != nil {
		s.noted.show(sentence(err), "circle-alert", "", nil)
	}
}

func (n *notice) view() ui.Element {
	mark := ui.NewCustom(func(r *ui.Renderer, b ui.Rect) {
		night := darkness(r.Theme)
		ink := tint(night)
		if n.icon == "circle-alert" || n.icon == "triangle-alert" {
			ink = warning(night)
		}
		glow(r, b.X+b.W/2, b.Y+b.H/2, 20, ink, .35)
		_ = r.DrawIcon(b, icon(n.icon), ui.IconOptions{Color: ink, StrokeWidth: 2.2})
	}).Size(18, 18).NoShrink()
	pane := ui.FlexRow(mark,
		ui.Text("").BindText(n.text).ID("notice-text").FontSize(13.5).Weight(560),
		pill("notice-do", 0, 30, func() face { return face{text: n.button, kind: quiet} }, func() {
			n.on.Set(false)
			if n.press != nil {
				n.press()
			}
		}).BindVisible(n.hasDo),
		pill("notice-close", 0, 28, still("", "x", bare), func() { n.on.Set(false) }).AccessibleName("Close"),
	).ID("notice").Gap(12).Align(ui.AlignCenter).Padding(9, 10, 9, 18).MaxWidth(ui.Px(600))
	return overFoot(n.s, 0, glassy("notice-back", pane, 24).BindVisible(n.on).WithMotion(&ui.MotionSpec{
		Initial:        props().WithOpacity(0).WithScale(.92).WithTranslate(0, 26),
		Animate:        props().WithOpacity(1).WithScale(1).WithTranslate(0, 0),
		Exit:           props().WithOpacity(0).WithScale(.97).WithTranslate(0, 12),
		Transition:     animations.SpringTransition(animations.Spring{Stiffness: 360, Damping: 26, Mass: 1}),
		ExitTransition: animations.Transition{Duration: .18, Easing: animations.EaseIn},
	})).ID("notice-row")
}

// busyView shows what is going on, if it takes a while.
func (s *studio) busyView() ui.Element {
	turn := 0.0
	wheel := ui.NewCustom(func(r *ui.Renderer, b ui.Rect) {
		_ = r.WithComposition(b, ui.Composition{Opacity: 1, Transform: ui.Transform{Rotation: turn, OriginX: .5, OriginY: .5}}, func() {
			_ = r.DrawIcon(b, icon("loader-circle"), ui.IconOptions{Color: tint(darkness(r.Theme)), StrokeWidth: 2.4})
		})
	}).ID("busy-wheel").Size(18, 18).NoShrink()
	wheel = stepped(wheel, func(u *ui.UI, dt float64) bool {
		turn = math.Mod(turn+dt*5, 2*math.Pi)
		return s.busy.Get() && !u.ReducedMotion
	})
	pane := ui.FlexRow(wheel, ui.Text("").BindText(s.busyOn).ID("busy-text").FontSize(13.5).Weight(560)).
		ID("busy").Gap(12).Align(ui.AlignCenter).Padding(12, 22, 12, 18)
	return overFoot(s, 54, glassy("busy-back", pane, 22).BindVisible(s.busy).WithMotion(rise(16, 0))).ID("busy-row")
}

// glassRoom is what may be painted around an element, behind it: a shadow, or a hint.
const glassRoom = 44

// behind paints behind an element. b is the element's place.
func behind(id string, e ui.Element, paint func(r *ui.Renderer, b ui.Rect)) ui.Element {
	const room = glassRoom
	back := ui.NewCustom(func(r *ui.Renderer, b ui.Rect) { paint(r, grow(b, -room)) }).ID(id).
		Absolute(ui.Px(-room), ui.Px(-room), ui.Px(-room), ui.Px(-room))
	back.Widget.Inert = true
	e.Children = append([]ui.Element{back}, e.Children...)
	return e
}

// glassy puts a pane of glass behind an element.
func glassy(id string, e ui.Element, radius float64, more ...func(r *ui.Renderer, b ui.Rect)) ui.Element {
	return behind(id, e, func(r *ui.Renderer, b ui.Rect) {
		surface(r, b, radius)
		for _, paint := range more {
			paint(r, b)
		}
	})
}

// overStage is a row that keeps to the middle of the part of the window that is
// between the panels.
func overStage(s *studio, children ...ui.Element) ui.Element {
	return ui.FlexRow(children...).Justify(ui.JustifyCenter).Align(ui.AlignCenter).WithBeforeLayout(func(_ *ui.UI, w *ui.Widget) {
		w.Flex.Left, w.Flex.Width = ui.Px(s.stage.hand.X), ui.Px(s.stage.hand.W)
	})
}

// prompt asks for a name.
type prompt struct {
	s                         *studio
	open                      *ui.Property[bool]
	title, text, value, wrong *ui.Property[string]
	button                    string
	do                        func(string) error
}

func newPrompt(s *studio) prompt {
	return prompt{s: s, open: ui.NewProperty(false), title: ui.NewProperty("Name"), text: ui.NewProperty(""), value: ui.NewProperty(""), wrong: ui.NewProperty("")}
}

func (p *prompt) show(title, text, value, button string, do func(string) error) {
	p.title.Set(title)
	p.text.Set(text)
	p.value.Set(value)
	p.wrong.Set("")
	p.button, p.do = button, do
	p.open.Set(true)
	p.s.post(p.write) // once it is there
}

// write puts the keys in the text, with all of it selected.
func (p *prompt) write() {
	if v := p.s.view; v != nil {
		_ = v.UI.Focus("prompt-value")
		_ = v.UI.SetSelection("prompt-value", 0, len([]rune(p.value.Get())))
	}
}

func (p *prompt) accept() {
	if p.do == nil {
		return
	}
	if err := p.do(p.value.Get()); err != nil {
		p.wrong.Set(sentence(err))
		p.write()
		return
	}
	p.open.Set(false)
	p.s.follow(false)
}

func (p *prompt) view() ui.Element {
	return ui.Dialog(
		ui.Field(ui.Input().ID("prompt-value").BindValue(p.value).BindError(p.wrong).OnChange(func(string) { p.wrong.Set("") })).ID("prompt-field").Fluid(),
		ui.FlexRow(
			pill("prompt-cancel", 0, 36, still("Cancel", "", quiet), func() { p.open.Set(false) }),
			pill("prompt-ok", 0, 36, func() face { return face{text: p.button, kind: hot} }, p.accept),
		).ID("prompt-buttons").Gap(10).Justify(ui.JustifyEnd),
	).ID("prompt").BindTitle(p.title).BindDescription(p.text).BindOpen(p.open)
}

// unsaved asks what to do with changes that would be lost.
type unsaved struct {
	s       *studio
	open    *ui.Property[bool]
	savable *ui.Property[bool]
	title   *ui.Property[string]
	text    *ui.Property[string]
	then    func()
	about   *document.State // what is lost without saving. A hotkey can add to that
}

func newUnsaved(s *studio) unsaved {
	return unsaved{s: s, open: ui.NewProperty(false), savable: ui.NewProperty(true), title: ui.NewProperty("Save"), text: ui.NewProperty("")}
}

func (q *unsaved) show(then func()) {
	q.s.prompt.open.Set(false) // it could not open over another dialog
	q.s.keys.close()
	q.s.agents.open.Set(false)
	q.then, q.about = then, q.s.now
	name := document.Quoted(q.s.title.Get())
	q.title.Set("Save the changes to " + name + "?")
	q.text.Set("They are lost if you don't.")
	if n := len(q.s.problems); n > 0 {
		q.title.Set("Leave " + name + " without saving?")
		q.text.Set("It can't be saved yet: " + q.s.problems[0].Text + ". Its changes are lost if you leave.")
	}
	q.savable.Set(len(q.s.problems) == 0)
	if v := q.s.view; v != nil { // the focus goes to what a stray press can do no harm with
		if w, ok := v.UI.Lookup("unsaved"); ok {
			if w.AlertDialog.CancelID = "unsaved-save"; !q.savable.Get() {
				w.AlertDialog.CancelID = "unsaved-cancel"
			}
		}
	}
	q.open.Set(true)
}

func (q *unsaved) view() ui.Element {
	leave := func() {
		if q.s.now != q.about {
			q.show(q.then)
			q.text.Set("There are more since you were asked. " + q.text.Get())
			return
		}
		q.open.Set(false)
		q.then()
	}
	return ui.AlertDialog(
		ui.FlexRow(
			pill("unsaved-leave", 0, 36, still("Don't Save", "", quiet), leave),
			pill("unsaved-cancel", 0, 36, still("Keep Editing", "", quiet), func() { q.open.Set(false) }),
			pill("unsaved-save", 0, 36, still("Save", "save", hot), func() {
				q.open.Set(false)
				q.s.save(q.then)
			}).BindVisible(q.savable),
		).ID("unsaved-buttons").Gap(10).Justify(ui.JustifyEnd),
	).ID("unsaved").BindTitle(q.title).BindDescription(q.text).BindOpen(q.open)
}
