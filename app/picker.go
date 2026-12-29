package main

import (
	"fmt"
	"image"
	"image/draw"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// The capture bar is a small window near the foot of the screen. One hotkey opens it, and there
// someone chooses what to take, how, and in which themes. The same keys then take it. What was
// chosen is there again the next time. While a clip is being made, the bar has what that needs.

// choice is what was chosen last. The first one is a screenshot of the window in front, in light
// and dark.
type choice struct {
	What  string `json:"what,omitempty"`  // "" for the window in front, area or screen
	How   string `json:"how,omitempty"`   // "", clip or steps
	Theme string `json:"theme,omitempty"` // "" for both, light or dark
}

// What the bar is there for.
const (
	pickNothing = iota // it is away
	pickSoon           // to say that a film begins which it can't be there for
	pickWhat           // to choose what to take
	pickFilm           // to end a recording
	pickStep           // to take the next step of a clip
	pickAgain          // to record the same in the other theme
)

// How large it is for choosing, and with a clip.
const (
	pickHigh  = 78
	pickWide  = 874
	pickRoom  = 62 // of that is for the screen, and as much for an area
	pickSmall = 64
	barRound  = 22. // its corners
	pickClip  = 480
)

// pickWords are its widths to choose, with fewer and fewer words. Of that is for the screen, and as
// much for an area, and for the themes.
var pickWords = [...]struct{ all, each, themes int }{{pickWide, pickRoom, 195}, {774, wordless, 167}, {636, wordless, 153}}

// picker belongs to the UI thread, but for what says otherwise.
type picker struct {
	s             *studio
	is            int
	asking        atomic.Bool // it is there to choose. On any goroutine
	of            aim         // the window in front, or what is being recorded,
	none          error       // or why there is none
	title         *ui.Property[string]
	line          *ui.Property[string] // what is said below that,
	usual         string               // and what that is, unless
	over          string               // the pointer is over a button without a word on it,
	told          string               // or this was said
	until         time.Time            // and is to be read first
	clock         *ui.Property[string]
	what, how, in *segments
	watch         chan struct{}                  // closed when nobody needs to know the window in front any more
	escapes       bool                           // Escape closes it
	hidden        bool                           // it is away for a step, which it would be in
	turning       bool                           // the theme is swapped between two films, and there is nothing to end
	terse         int                            // on a small screen it has fewer words: 1 has those of what is chosen, 2 none
	across        func(near image.Rectangle) int // how wide the screen is. nil if nobody knows
	open          func(content func() ui.Element, wide, high int, near image.Rectangle) (shut func())
	shut          func()
	foot          func(near image.Rectangle, wide, high int) image.Rectangle // where open puts it, as the system counts on its screens
	outline       func(at image.Rectangle) (gone func())                     // has a line around a place
	marked        aim                                                        // what has it,
	unmark        func()                                                     // and takes it away
	behind        *backdrop
	clear         bool   // it was painted as glass
	cover         *cover // what it is in, while an area is chosen. openCover is nil where that can't be
	openCover     func(content func(bar ui.Rect) ui.Element, wide, high int, near image.Rectangle) (shut func())
}

func newPicker(s *studio) *picker {
	p := &picker{s: s, title: ui.NewProperty(""), line: ui.NewProperty(""), clock: ui.NewProperty("")}
	group := func(id, label string, items []segment, values []string, at func(*choice) *string) *segments {
		g := newSegments(id, label, pickHigh-14)
		g.tall, g.glass, g.terse = true, func() bool { return p.clear }, func() int { return p.terse }
		g.items = func() []segment { return items }
		g.chosen = func() int {
			if i := slices.Index(values, *at(&s.kept.Capture)); i >= 0 {
				return i
			}
			return slices.Index(values, "") // what the bar begins with
		}
		g.choose = func(i int) {
			*at(&s.kept.Capture) = values[i]
			s.keep()
		}
		return g
	}
	p.what = group("bar-what", "Of what", nil, nil, nil)
	p.what.items = func() (all []segment) {
		for _, what := range p.whats() {
			it := segment{text: "Screen", icon: "monitor", least: pickRoom}
			switch what {
			case "":
				if it = (segment{text: "No window", icon: "app-window", least: 124, most: 124}); !p.of.none() {
					it.text = p.of.app
				}
			case "area":
				it = segment{text: "Area", icon: "square-dashed", least: pickRoom}
			}
			all = append(all, it)
		}
		return all
	}
	p.what.chosen = func() int { return max(0, slices.Index(p.whats(), s.kept.Capture.What)) }
	p.what.choose = func(i int) {
		s.kept.Capture.What = p.whats()[i]
		s.keep()
		p.seat()
	}
	p.how = group("bar-how", "What to take", []segment{{text: "Screenshot", icon: "camera", least: 88}, {text: "Clip", icon: "video", least: 62}, {text: "Steps", icon: "footprints", least: 62}},
		[]string{"", "clip", "steps"}, func(c *choice) *string { return &c.How })
	p.in = group("bar-in", "Themes", []segment{{text: "Light", icon: "sun", least: 58}, {text: "Dark", icon: "moon", least: 58}, {text: "Both", icon: "sun-moon", least: 58}},
		[]string{"light", "dark", ""}, func(c *choice) *string { return &c.Theme })
	return p
}

// whats is what can be chosen here: the window in front, an area, or the whole screen.
func (p *picker) whats() []string {
	switch {
	case p.s.camera.room == nil:
		return []string{""}
	case p.openCover == nil:
		return []string{"", "screen"}
	}
	return []string{"", "area", "screen"}
}

// capture is what the one hotkey does. It opens the bar, and then takes what that says. It ends a
// recording, takes the next step, and records the same again.
func (s *studio) capture() {
	switch s.recorder.doing.Load() {
	case filming:
		s.endRecording()
		return
	case stepping:
		s.step()
		return
	case turned:
		s.recordAgain()
		return
	}
	if s.camera.chosen { // the desktop has a bar of its own for that
		s.shoot(aim{}, asItIs)
		return
	}
	if !s.camera.allowed() {
		s.post(func() { s.missed(errNotAllowed) })
		return
	}
	of, err := s.camera.front("") // before there is another window
	s.soon(func() {
		if s.picker.is == pickWhat {
			s.picker.take()
			return
		}
		s.picker.ask(of, err)
	})
}

// soon is post for what someone waits to see. It does not wait for a frame of the app's window,
// which may be away.
func (s *studio) soon(fn func()) {
	if s.post(fn); s.aside != nil {
		s.aside(s.drain)
	}
}

// ask opens the bar for someone to choose.
func (p *picker) ask(of aim, none error) {
	if p.s.recording() {
		return
	}
	if p.s.toast.passing { // it would be in the way, or has been read
		p.s.toast.close()
	}
	p.of, p.none = of, none
	p.show(pickWhat, p.wide(), pickHigh)
	p.watch = make(chan struct{})
	go p.look(of, p.watch)
	p.hear(true)
	p.seat()
}

// wide is how wide the bar is to choose. It has as many words as there is room for on the screen.
func (p *picker) wide() (wide int) {
	for p.terse = range pickWords {
		w := pickWords[p.terse]
		if wide = w.all - w.each*(3-len(p.whats())); p.s.camera.setDark == nil {
			wide -= w.themes
		}
		if p.across == nil || wide <= p.across(p.of.at) {
			break
		}
	}
	return wide
}

// seat has the bar be a window of its own, or be in what covers the screen while an area is chosen.
func (p *picker) seat() {
	area := p.is == pickWhat && p.s.kept.Capture.What == "area" && len(p.whats()) == 3
	switch {
	case p.open == nil || area == (p.cover != nil):
	case area:
		p.spread()
	default:
		foot := p.cover.foot
		p.cover = nil
		p.instead(func(there func()) func() { return p.own(pickWhat, p.wide(), pickHigh, foot, there) })
	}
}

// own opens a window of its own for the bar. behind is what is there, if that is known already.
func (p *picker) own(is, wide, high int, behind *document.Picture, there func()) (shut func()) {
	d := p.s.newBackdrop(false)
	if p.behind = d; behind != nil {
		d.show(behind)
	}
	return p.open(func() ui.Element { return onceDrawn(p.view(is, d), there) }, wide, high, p.of.at)
}

// spread covers the screen with a picture of itself.
func (p *picker) spread() {
	s, near := p.s, p.of.at
	room := s.camera.room(near)
	h := &cover{region: regionOn(room, s.kept.Area), fresh: s.kept.Area.Empty()}
	if p.foot != nil {
		h.bar = p.foot(near, p.wide(), pickHigh)
	}
	h.drawn = func() {
		s.kept.Area = h.at
		s.keep()
	}
	p.cover = h
	bar := p.behind // which is there already
	go func() {
		s.eye.Lock()
		pic, err := s.camera.still(room)
		s.eye.Unlock()
		var bitmap *ui.Bitmap
		if err == nil {
			m := pic.Show()
			if s.camera.asSeen != nil { // the bar is in such a picture. It knows what was there before
				before := make(chan *image.RGBA, 1)
				s.soon(func() { before <- bar.frame.Pixels })
				if was := <-before; was != nil {
					draw.Draw(m, bar.at.Sub(room.Min), was, image.Point{}, draw.Src)
				}
			}
			h.pixels = float64(pic.W) / float64(room.Dx())
			h.foot = cutOut(m, h.bar.Sub(room.Min), h.pixels)
			bitmap, err = ui.NewBitmap(m)
		}
		s.soon(func() {
			if p.cover != h { // something else was chosen, or taken
				return
			}
			if err != nil {
				p.close()
				s.missed(err)
				return
			}
			h.pic, h.behind = bitmap, s.newBackdrop(true)
			h.shines()
			p.behind = h.behind
			p.instead(func(there func()) func() {
				return p.openCover(func(bar ui.Rect) ui.Element { return onceDrawn(p.covered(h, bar), there) }, p.wide(), pickHigh, near)
			})
		})
	}()
}

// instead has the bar be in another window. The one before stays until that is there, which takes a
// while without a graphics card. Someone may be pressing a button in it.
func (p *picker) instead(open func(there func()) (shut func())) {
	was, asked := func() {}, time.Now()
	if p.shut != nil {
		was = sync.OnceFunc(p.shut)
	}
	shut := open(func() { time.AfterFunc(300*time.Millisecond-time.Since(asked), was) })
	p.shut = func() { shut(); was() }
	time.AfterFunc(5*time.Second, was)
}

// covered is what covers the screen, with the bar in it.
func (p *picker) covered(h *cover, bar ui.Rect) ui.Element {
	holder := ui.FlexRow(p.view(pickWhat, h.behind)).ID("bar-holder").Absolute(ui.Px(bar.Y), ui.Length{}, ui.Length{}, ui.Px(bar.X)).
		Width(ui.Px(bar.W)).Height(ui.Px(bar.H))
	holder.Widget.OnPointer = func(e ui.PointerEvent) bool { return e.Target == holder.Widget.ID } // or another area would begin between the buttons
	return ui.FlexRow(h.element(), holder).ID("covered").Fill()
}

// look follows the window in front, as someone may bring up another one first.
func (p *picker) look(was aim, done chan struct{}) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
		}
		if of, none := p.s.camera.front(""); of != was {
			was = of
			p.s.soon(func() {
				if p.is == pickWhat {
					if p.of, p.none = of, none; p.what.u != nil {
						p.what.u.Post(func() {}) // for a new frame, with its name
					}
				}
			})
		}
	}
}

// aimed is what the bar would take now. If there is none, it says why.
func (p *picker) aimed() (aim, error) {
	switch room := p.s.camera.room; {
	case p.cover != nil:
		if at := p.cover.at; p.of.id != 0 && at.In(p.of.at) {
			return aim{part: true, app: p.of.app, at: at}, nil
		}
		return aim{part: true, mixed: true, app: "Area", at: p.cover.at}, nil
	case room != nil && p.s.kept.Capture.What == "screen":
		if at := room(p.of.at); !at.Empty() {
			return aim{part: true, mixed: true, app: "Screen", at: at}, nil
		}
	}
	return p.of, p.none
}

const escape = "escape"

// hear has Escape close the bar while it is there to choose, although it never has the keys.
func (p *picker) hear(on bool) {
	k := &p.s.keys
	switch {
	case on == p.escapes || k.bind == nil || k.fixed:
	case on:
		p.escapes = k.bind(escape, func() { p.s.soon(p.away) }) == nil
	default:
		k.release(escape)
		p.escapes = false
	}
}

// away closes the bar if it is there to choose.
func (p *picker) away() {
	if p.is == pickWhat {
		p.close()
	}
}

// done closes it if it was there for a clip.
func (p *picker) done() {
	if p.marks(aim{}); p.is != pickWhat {
		p.close()
	}
}

// marks has a line around an area for as long as a clip of that is being made.
func (p *picker) marks(of aim) {
	switch {
	case of == p.marked:
		return
	case p.unmark != nil:
		p.unmark()
		p.unmark = nil
	}
	if p.marked = of; of.part && p.outline != nil && of.at != p.s.camera.room(of.at) {
		p.unmark = p.outline(of.at)
	}
}

func (p *picker) show(is, wide, high int) {
	p.close()
	p.is = is
	p.asking.Store(is == pickWhat)
	if p.open != nil {
		p.shut = p.own(is, wide, high, nil, func() {})
	}
}

func (p *picker) close() {
	p.is, p.over, p.told, p.hidden, p.turning, p.cover = pickNothing, "", "", false, false, nil
	p.asking.Store(false)
	if p.watch != nil {
		close(p.watch)
		p.watch = nil
	}
	if p.hear(false); p.shut != nil {
		p.shut()
		p.shut = nil
	}
}

// take takes what the bar says.
func (p *picker) take() {
	s, c, in := p.s, p.s.kept.Capture, p.s.anyWish()
	of, none := p.aimed()
	if of.none() {
		s.missed(none)
		return
	}
	switch {
	case in != inBoth:
	case c.Theme == "light":
		in = inLight
	case c.Theme == "dark":
		in = inDark
	}
	if p.close(); s.camera.asSeen != nil { // that would be in it
		s.toast.close()
	}
	go func() {
		s.eye.Lock() // what is being taken comes first
		s.eye.Unlock()
		switch {
		case mayQuit.Load():
		case c.How == "clip":
			s.record(plan{of: of, in: in})
		case c.How == "steps":
			_ = s.stepwise(of, in, false)
		case in == inBoth:
			s.shootBoth(of)
		default:
			s.shoot(of, in)
		}
	}()
}

// keys are what the one hotkey is, or "" if it has none.
func (p *picker) keys() string {
	if keys := p.s.keysFor("capture"); keys != "" {
		return human(keys)
	}
	return ""
}

// hides is whether this app can't have small windows while something is taken, as they would be in it.
func (s *studio) hides(of aim) bool {
	p := s.picker
	return of.part && s.camera.asSeen != nil && (p.foot == nil || p.foot(of.at, p.clipWide(), pickSmall).Overlaps(of.at))
}

// films is there for as long as something is being filmed. A film that begins again has it still.
func (p *picker) films(of aim, q plan, dark bool) {
	p.marks(of)
	p.clock.Set("0:00")
	if p.is == pickFilm {
		return
	}
	if p.heads(of, q, dark); !p.s.hides(of) {
		p.show(pickFilm, p.clipWide(), pickSmall)
		p.words()
	}
}

// soon says how to end a film that it can't be there for.
func (p *picker) soon(of aim, q plan, dark bool) {
	p.marks(of)
	p.heads(of, q, dark)
	if p.keys() == "" { // and there is no button by then
		p.usual = "End it under Capture"
		if p.s.tray.icon != nil {
			p.usual = "End it in the tray's menu"
		}
	}
	p.show(pickSoon, p.clipWide(), pickSmall)
	p.words()
}

// heads says what is being filmed.
func (p *picker) heads(of aim, q plan, dark bool) {
	p.of, p.usual = of, "Recording"
	if keys := p.keys(); keys != "" {
		p.usual = keys + " ends it"
	}
	title, in := of.app, map[bool]string{false: "light", true: "dark"}[dark]
	switch {
	case q.half.id != 0:
		title = "In " + in + ", 2 of 2"
	case q.in == inBoth:
		title = "In " + in + ", 1 of 2"
	}
	p.title.Set(title)
}

// clipWide leaves room for the keys in what it says with a clip. Only a Mac has signs for them.
func (p *picker) clipWide() int {
	return pickClip + 9*max(0, utf8.RuneCountInString(p.keys())-len("Ctrl+Shift+2"))
}

// tick says how long a film is, from any goroutine.
func (p *picker) tick(seconds int) {
	p.s.post(func() { p.clock.Set(fmt.Sprintf("%d:%02d", seconds/60, seconds%60)) })
}

// turns says that the theme is swapped for the second film, from any goroutine. There is nothing to
// end or to throw away meanwhile.
func (p *picker) turns() {
	p.s.post(func() { p.turning = true })
	p.say(swapping, time.Minute)
}

// steps is there for as long as a clip is made step by step, by someone or by an agent.
func (p *picker) steps(of aim, agent bool) {
	p.marks(of)
	p.title.Set("Step by step")
	switch keys := p.keys(); {
	case agent:
		p.usual = byAgent
	case keys != "":
		p.usual = keys + " takes each picture"
	default:
		p.usual = "Take each picture of the clip"
	}
	p.show(pickStep, p.clipWide(), pickSmall)
	p.words()
}

const byAgent = "An agent takes each picture"

// hide has it be away until stepped.
func (p *picker) hide() {
	if p.is == pickStep {
		p.close()
		p.hidden = true
	}
}

// stepped says how many steps there are now, and in how many places the last one differs in dark.
func (p *picker) stepped(n, places int, agent bool) {
	if p.hidden {
		p.show(pickStep, p.clipWide(), pickSmall)
	}
	if p.is != pickStep {
		return
	}
	p.told = ""
	if n > 0 {
		p.title.Set(fmt.Sprintf("Step %d", n))
		p.usual = "Do the next one"
	}
	switch {
	case places > 0:
		p.usual = "It differs in " + count(places, "place")
	case agent:
		p.usual = byAgent
	}
	p.words()
}

// again asks for the same once more, in the other theme. follows says that the window has it
// already.
func (p *picker) again(of aim, dark, follows bool) {
	p.marks(of)
	p.of = of
	p.title.Set("Now do the same in " + map[bool]string{false: "light", true: "dark"}[dark])
	switch p.usual = "Keep the same pace"; {
	case !follows:
		p.usual = "Swap the app's own theme first"
	case p.keys() != "":
		p.usual = "Same pace, " + p.keys() + " starts it"
	}
	p.show(pickAgain, p.clipWide(), pickSmall)
	p.words()
}

// say says something for a while, from any goroutine.
func (p *picker) say(text string, while time.Duration) {
	p.s.post(func() {
		p.told, p.until = text, time.Now().Add(while)
		p.words()
		time.AfterFunc(while, func() { p.s.post(p.words) })
	})
}

// words has the line below the title be what it is now.
func (p *picker) words() {
	switch {
	case p.over != "":
		p.line.Set(p.over)
	case p.told != "" && time.Now().Before(p.until):
		p.line.Set(p.told)
	default:
		p.line.Set(p.usual)
	}
}

// view is the bar, for one of those things, over what is behind its window.
func (p *picker) view(is int, behind *backdrop) ui.Element {
	back := ui.NewCustom(func(r *ui.Renderer, b ui.Rect) { p.clear = behind.paint(r, b) }).ID("bar-paper").Absolute(ui.Px(0), ui.Px(0), ui.Px(0), ui.Px(0))
	back.Widget.Inert = true
	back = stepped(back, func(u *ui.UI, dt float64) bool {
		says := map[string]string{"bar-pause": "Pause", "bar-restart": "Start again", "bar-drop": "Throw it away"}[u.Hovered()]
		if u.Hovered() == "bar-pause" && p.s.recorder.paused.Load() {
			says = "Go on"
		}
		if says != p.over {
			p.over = says
			p.words()
		}
		return behind.clear.step(dt, u.ReducedMotion)
	})
	row := func(gap float64, all ...ui.Element) ui.Element {
		return ui.FlexRow(append([]ui.Element{back}, all...)...).ID("bar").Fill().Gap(gap).Align(ui.AlignCenter).Padding(0, 12)
	}
	button := func(id, sign, name string, press func()) ui.Element {
		return flat(pill(id, 36, 36, func() face { return face{icon: sign, kind: bare, off: p.turning} }, press)).AccessibleName(name)
	}
	if is == pickWhat {
		all := []ui.Element{button("bar-close", "x", "Close", p.close), rule("1"), p.what.element(), rule("2"), p.how.element()}
		if p.s.camera.setDark != nil {
			all = append(all, rule("3"), p.in.element())
		}
		return row(6, append(all, ui.FlexRow().Grow(1), p.button())...)
	}
	words := ui.FlexColumn(
		ui.Text("").BindText(p.title).ID("bar-title").FontSize(14).Weight(680).Truncate(),
		ui.Text("").BindText(p.line).ID("bar-line").FontSize(12.5).Weight(480).Muted().Truncate(),
	).ID("bar-words").Gap(2).Grow(1).Basis(ui.Px(0))
	drop := button("bar-drop", "trash", "Throw it away", p.s.dropRecording)
	switch is {
	case pickSoon:
		sign := ui.NewCustom(func(r *ui.Renderer, b ui.Rect) {
			_ = r.DrawIcon(b, icon("circle-dot"), ui.IconOptions{Color: r.Theme.Primary, StrokeWidth: 2.2})
		}).ID("bar-soon").Size(26, 26).NoShrink()
		sign.Widget.Inert = true
		return row(14, ui.FlexRow().Width(ui.Px(2)).NoShrink(), sign, words, drop)
	case pickStep:
		return row(12, flat(pill("bar-step", 0, 38, still("Take", "footprints", hot), func() { go p.s.step() })), words,
			flat(pill("bar-end", 0, 34, still("Done", "check", quiet), p.s.endRecording)), drop)
	case pickAgain:
		only := "Only Light"
		if next := p.s.recorder.next.Load(); next != nil && !next.dark {
			only = "Only Dark"
		}
		return row(12, flat(pill("bar-again", 0, 38, still("Record", "circle-dot", hot), p.s.recordAgain)), words,
			flat(pill("bar-only", 0, 34, still(only, "", quiet), p.s.noAgain)))
	}
	return row(12, flat(pill("bar-end", 40, 40, func() face { return face{kind: halt, off: p.turning} }, p.s.endRecording)).AccessibleName("End the recording"),
		ui.Text("").BindText(p.clock).ID("bar-clock").FontSize(18).Weight(680).Width(ui.Px(62)).NoShrink(), words,
		ui.FlexRow(
			flat(pill("bar-pause", 36, 36, func() face {
				if p.s.recorder.paused.Load() {
					return face{icon: "play", kind: bare, off: p.turning}
				}
				return face{icon: "pause", kind: bare, off: p.turning}
			}, func() { p.s.recorder.paused.Store(!p.s.recorder.paused.Load()) })).AccessibleName("Pause"),
			button("bar-restart", "rotate-ccw", "Start again", func() { p.s.recorder.tell(restart) }),
			drop,
		).ID("bar-more").Gap(2).NoShrink())
}

// button takes it.
func (p *picker) button() ui.Element {
	does := map[string]face{"": {text: "Take", icon: "camera"}, "clip": {text: "Record", icon: "circle-dot"}, "steps": {text: "Start", icon: "footprints"}}
	all := []ui.Element{flat(pill("bar-take", 104, 38, func() face {
		now := does[p.s.kept.Capture.How]
		of, _ := p.aimed()
		now.kind, now.off = hot, of.none()
		return now
	}, p.take))}
	if keys := p.keys(); keys != "" {
		all = append(all, ui.Text("or "+keys).ID("bar-keys").FontSize(11).Weight(520).Muted())
	}
	return ui.FlexColumn(all...).ID("bar-go").Gap(3).Align(ui.AlignCenter).NoShrink()
}

// rule is a line between two groups.
func rule(id string) ui.Element {
	return ui.NewCustom(func(r *ui.Renderer, b ui.Rect) { r.Fill(b, 0, veil(darkness(r.Theme), .12)) }).ID("bar-rule-"+id).Size(1, 44).NoShrink()
}
