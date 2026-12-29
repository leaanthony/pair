package main

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// barWindow is the capture bar in a window of its own, as far as a test has one.
type barWindow struct {
	b      *bench
	u      *ui.UI // nil while it is away
	r      *ui.Renderer
	area   ui.Rect
	near   image.Rectangle // where the window is that it opened for
	opened int
	clock  time.Duration
	per    float64         // what the system counts for a point of the windows
	covers bool            // all of the screen
	marked image.Rectangle // what has a line around it
}

func (b *bench) capturer() *barWindow {
	w := &barWindow{b: b, per: 1}
	b.picker.outline = func(at image.Rectangle) func() {
		b.t.Helper()
		b.want("what has a line around it already", w.marked, image.Rectangle{})
		w.marked = at
		return func() { w.marked = image.Rectangle{} }
	}
	b.picker.openCover = func(content func(bar ui.Rect) ui.Element, wide, high int, near image.Rectangle) func() {
		b.t.Helper()
		room := b.camera.room(near).Size()
		x, y := int(float64(room.X)/w.per), int(float64(room.Y)/w.per)
		bar := ui.Rect{X: float64(x-wide) / 2, Y: float64(y - high - 32), W: float64(wide), H: float64(high)}
		shut := b.picker.open(func() ui.Element { return content(bar) }, x, y, near)
		w.covers = true
		return shut
	}
	b.picker.open = func(content func() ui.Element, wide, high int, near image.Rectangle) func() {
		b.t.Helper()
		theme := b.family.Light
		if b.systemIs {
			theme = b.family.Dark
		}
		u := ui.NewUI()
		u.SetSkin(b.family.Skin)
		r, err := ui.NewRenderer(2*wide, 2*high, 2, theme)
		if err != nil {
			b.t.Fatal(err)
		}
		u.SetRendererMeasurer(r)
		if err := u.AddTree(content()); err != nil {
			b.t.Fatal(err)
		}
		w.opened++
		w.u, w.r, w.area, w.near, w.covers = u, r, ui.Rect{W: float64(wide), H: float64(high)}, near, false
		w.run(.05)
		return func() {
			if r.Close(); w.u == u {
				w.u = nil
			}
		}
	}
	return w
}

func (w *barWindow) run(seconds float64) {
	w.b.t.Helper()
	const step = time.Second / 60
	for range int(seconds*60) + 1 {
		if w.u == nil {
			return
		}
		w.clock += step
		w.u.Flush()
		w.u.Update(w.clock)
		if err := w.u.Layout(w.area); err != nil {
			w.b.t.Fatal(err)
		}
	}
}

func (w *barWindow) at(id string) ui.Rect {
	w.b.t.Helper()
	if w.u == nil {
		w.b.t.Fatalf("the bar is away, and there is no %s", id)
	}
	at, ok := w.u.Bounds(id)
	if !ok {
		w.b.t.Fatalf("there is no %s in the bar", id)
	}
	return at
}

func (w *barWindow) press(x, y float64) {
	w.b.t.Helper()
	w.u.PointerMove(x, y)
	w.run(.02)
	w.u.PointerDown(x, y)
	w.run(.02)
	w.u.PointerUp(x, y)
	w.run(.1)
	w.b.run(.05)
}

func (w *barWindow) click(id string) {
	w.b.t.Helper()
	at := w.at(id)
	w.press(at.X+at.W/2, at.Y+at.H/2)
}

func (w *barWindow) segment(g *segments, i int) {
	w.b.t.Helper()
	at := w.at(g.id)
	w.press(at.X+g.spans[i].X+g.spans[i].W/2, at.Y+at.H/2)
}

// of chooses what is to be taken.
func (w *barWindow) of(what string) {
	w.b.t.Helper()
	w.segment(w.b.picker.what, slices.Index(w.b.picker.whats(), what))
}

// draw is the mouse on the screen that is covered, from one place to another.
func (w *barWindow) draw(from, to image.Point) {
	w.b.t.Helper()
	min := w.b.camera.room(image.Rectangle{}).Min
	on := func(p image.Point) (x, y float64) { p = p.Sub(min); return float64(p.X) / w.per, float64(p.Y) / w.per }
	w.u.PointerMove(on(from))
	w.run(.02)
	w.u.PointerDown(on(from))
	for i := range 4 {
		w.run(.02)
		w.u.PointerMove(on(from.Add(to.Sub(from).Mul(i + 1).Div(4))))
	}
	w.run(.02)
	w.u.PointerUp(on(to))
	w.run(.1)
	w.b.run(.05)
}

// look writes a picture of it, with some of what may be behind it.
func (w *barWindow) look(name string) {
	w.b.t.Helper()
	dir := os.Getenv("PAIR_STUDIO_LOOK")
	if dir == "" || w.u == nil {
		return
	}
	w.r.Clear()
	w.u.DrawViewport(w.r, w.area)
	writePNG(w.b.t, filepath.Join(dir, name+".png"), w.r.Image())
}

func TestBarLooks(t *testing.T) {
	for _, dark := range []bool{false, true} {
		b := newBench(t)
		b.keyboard()
		s := b.screen(plain)
		s.dark, b.systemIs = dark, dark
		w := b.capturer()
		is := map[bool]string{false: "light-", true: "dark-"}[dark]
		b.everywhere("capture")()
		b.run(.1)
		w.run(1)
		w.look("bar-" + is + "1")
		w.segment(b.picker.how, 1)
		w.segment(b.picker.in, 1)
		w.run(1)
		w.look("bar-" + is + "2")
		s.app = "Microsoft Edge"
		b.until("it follows the window in front", func() bool { return w.name() == s.app })
		w.segment(b.picker.how, 2)
		w.u.PointerMove(w.at("bar-in").X+20, 30)
		w.run(1)
		w.look("bar-" + is + "3")
		b.camera.setDark = nil
		b.picker.close()
		b.everywhere("capture")()
		b.run(.1)
		w.run(1)
		w.look("bar-" + is + "4")
		b.picker.close()
		b.picker.films(aim{app: "Visual Studio Code"}, plan{}, dark)
		w.run(1)
		w.look("bar-" + is + "5")
		b.picker.clock.Set("10:00")
		w.u.PointerMove(w.at("bar-pause").X+20, 30)
		w.run(1)
		w.look("bar-" + is + "6")
		b.picker.close()
		b.picker.films(aim{app: "Safari"}, plan{in: inBoth}, dark)
		w.run(1)
		w.look("bar-" + is + "7")
		b.picker.again(aim{app: "Safari"}, !dark, true)
		w.run(1)
		w.look("bar-" + is + "8")
		b.picker.again(aim{app: "Terminal"}, !dark, false)
		w.run(1)
		w.look("bar-" + is + "9")
		b.picker.steps(aim{}, false)
		w.run(1)
		w.look("bar-" + is + "a")
		b.picker.stepped(3, 0, false)
		w.run(1)
		w.look("bar-" + is + "b")
		b.picker.stepped(120, 12, false)
		w.run(1)
		w.look("bar-" + is + "c")
		b.picker.soon(aim{app: "Screen"}, plan{in: inBoth}, dark)
		w.run(1)
		w.look("bar-" + is + "d")
	}
}

// opens presses the hotkey, and waits until the bar is there to choose.
func (w *barWindow) opens() {
	w.b.t.Helper()
	go w.b.everywhere("capture")()
	w.b.until("the bar is there", func() bool { return w.b.picker.is == pickWhat })
	w.run(.3)
}

// chooses opens the bar and has it say what to take.
func (w *barWindow) chooses(how, theme string) {
	w.b.t.Helper()
	w.opens()
	w.segment(w.b.picker.how, map[string]int{"": 0, "clip": 1, "steps": 2}[how])
	w.segment(w.b.picker.in, map[string]int{"light": 0, "dark": 1, "": 2}[theme])
	w.b.want("what is chosen", w.b.kept.Capture, choice{w.b.kept.Capture.What, how, theme})
}

// name is what the window in front is called there.
func (w *barWindow) name() string { return w.b.picker.what.items()[0].text }

// The bar takes a screenshot in each theme that is chosen, whatever the system has, and gives it
// back its own.
func TestBarScreenshots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for theme, want := range map[string]string{"light": "light ", "dark": "dark ", "": "light dark "} {
			t.Run(map[bool]string{false: "light", true: "dark"}[dark]+" to "+cmp.Or(theme, "both"), func(t *testing.T) {
				b := newBench(t)
				s, w := b.screen(plain), b.capturer()
				s.dark = dark
				w.chooses("", theme)
				b.want("the pictures until then", s.n, 0)
				b.want("the window", w.name(), "Text Edit")
				w.click("bar-take")
				b.want("the bar", w.u == nil, true)
				b.until("it is there", func() bool { return b.toast.title != "" })
				b.want("the images", b.names(), "text-edit ")
				b.want("their modes", b.modesOf("text-edit"), want)
				swaps := []bool{!dark, dark}
				if theme == "light" && !dark || theme == "dark" && dark {
					swaps = nil
				}
				b.want("the theme went", s.swaps, swaps)
				if other := map[string]string{"light": "Dark", "dark": "Light"}[theme]; other != "" {
					b.want("what is next", b.toast.text, "Take it again in "+other+", and it has both.")
				}
				for m, p := range b.now.Images[0].Pics {
					if p != nil && !p.Equal(pictureOf(plain(b.now.Modes[m] == "dark", 0))) {
						t.Errorf("the %s one is of another theme", b.now.Modes[m])
					}
				}
			})
		}
	}
}

func pictureOf(m *image.NRGBA) *document.Picture {
	return document.NewPicture(m.Rect.Dx(), m.Rect.Dy(), m.Pix)
}

// An app that is dark for itself is taken as it is when the dark one is wanted.
func TestBarKnowsAThemeOfItsOwn(t *testing.T) {
	b := newBench(t)
	s, w := b.screen(func(bool, int) *image.NRGBA { return plain(true, 0) }), b.capturer()
	w.chooses("", "dark")
	w.click("bar-take")
	b.until("it is there", func() bool { return b.toast.title != "" })
	b.want("its mode", b.modesOf("text-edit"), "dark ")
	b.want("the theme went", len(s.swaps), 0)
}

// The hotkey opens the bar, and then takes what that says. It does not matter what is in front by
// then: the bar has the name of what it takes.
func TestBarHotkey(t *testing.T) {
	b := newBench(t)
	s, w, k := b.screen(plain), b.capturer(), b.keyboard()
	b.keys.start()
	is := func(want int) {
		t.Helper()
		b.until(fmt.Sprintf("the bar is for %d", want), func() bool { return b.picker.is == want })
	}
	taken := map[uintptr]int{}
	take := b.camera.take
	b.camera.take = func(of aim) (*document.Picture, error) { taken[of.id]++; return take(of) }
	const keys = "CmdOrCtrl+Shift+2"
	k.press(b, keys)
	is(pickWhat)
	b.want("on the screen of", w.near, s.at)
	b.want("Escape is", k.bound["escape"] != nil, true)
	k.press(b, "escape")
	is(pickNothing)
	b.want("Escape is", k.bound["escape"] != nil, false)
	b.want("what was taken", len(taken), 0)

	k.press(b, keys)
	is(pickWhat)
	w.click("bar-close")
	is(pickNothing)
	b.want("Escape is", k.bound["escape"] != nil, false)

	// Another window comes to the front, and is the one to take.
	k.press(b, keys)
	is(pickWhat)
	s.Lock()
	s.app, s.id = "Safari", 8
	s.Unlock()
	b.until("the bar has its name", func() bool { return w.name() == "Safari" })
	w.segment(b.picker.in, 0)
	k.press(b, keys)
	b.until("it is there", func() bool { return b.names() == "safari " })
	b.want("only that one was taken", taken[7], 0)
	b.want("what is next", b.toast.text, "Press "+human(keys)+" and choose Dark for the other one.")
	b.want("the bar", b.picker.is, pickNothing)
	b.want("the bar opened so often", w.opened, 3)

	// What was chosen is there again, also the next time that the app runs.
	b.want("what is chosen", b.kept.Capture, choice{Theme: "light"})
	k.press(b, keys)
	is(pickWhat)
	b.want("the bar has it", b.picker.in.chosen(), 0)

	// There is no window at all.
	b.camera.front = func(string) (aim, error) { return aim{}, errors.New("there is no window to take a picture of") }
	b.until("the bar says so", func() bool { return w.name() == "No window" })
	n := s.n
	w.click("bar-take")
	b.want("the bar is still there", b.picker.is, pickWhat)
	k.press(b, keys)
	b.until("it is said", func() bool { return b.toast.text == "There is no window to take a picture of." })
	b.want("the pictures", s.n, n)

	// Without the permission there is nothing to choose.
	s.refuses = true
	b.picker.close()
	k.press(b, keys)
	b.until("it is said", func() bool { return b.toast.title == "PAIR Studio can't see other windows yet" })
	is(pickNothing)
}

func TestBarRemembers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	b := newBenchOf(t, loadSettings(path))
	b.screen(plain)
	w := b.capturer()
	w.chooses("steps", "dark")
	b.finish()
	b = newBenchOf(t, loadSettings(path))
	b.want("what was chosen", b.kept.Capture, choice{How: "steps", Theme: "dark"})
	if err := os.WriteFile(path, []byte(`{"capture": {"how": "film", "theme": "blue"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	b = newBenchOf(t, loadSettings(path))
	b.want("for a word that it does not know", []int{b.picker.how.chosen(), b.picker.in.chosen()}, []int{0, 2})
}

// A clip in one theme has the desktop in that one for as long as it takes.
func TestBarClips(t *testing.T) {
	for _, dark := range []bool{false, true} {
		b := newBench(t)
		s, w := b.screen(func(dark bool, n int) *image.NRGBA { return walking(320, 240, n/2, dark) }), b.capturer()
		w.chooses("clip", map[bool]string{false: "light", true: "dark"}[dark])
		w.click("bar-take")
		b.until("it records", func() bool { return b.picker.is == pickFilm })
		b.want("the title", b.picker.title.Get(), "Text Edit")
		b.want("the desktop is dark", b.camera.dark(), dark)
		s.taken(9)
		w.click("bar-end")
		b.until("the clip is there", func() bool { return b.lines.clip != nil })
		b.want("the modes", b.now.Modes, "["+map[bool]string{false: "light", true: "dark"}[dark]+"]")
		for i, f := range b.lines.clip.Frames {
			if m := f.Pics[0]; (m.Brightness() < .5) != dark {
				t.Errorf("frame %d is of the other theme", i)
			}
		}
		b.want("the desktop is dark after it", b.camera.dark(), false)
		b.want("the bar", b.picker.is, pickNothing)
	}
}

// For a clip in both, the same is recorded twice. The app swaps the theme in between, asks for it,
// and puts the second one beside the first, by the clock.
func TestBarClipInBoth(t *testing.T) {
	seen := func(c *document.Clip, mode int) (all []*document.Picture) { // without those that go on
		for _, f := range c.Frames {
			if p := f.Pics[mode]; len(all) == 0 || all[len(all)-1] != p {
				all = append(all, p)
			}
		}
		return all
	}
	for _, dark := range []bool{false, true} {
		b := newBench(t)
		const keys = "CmdOrCtrl+Shift+2"
		from, pace := 0, 2
		s, w := b.screen(func(dark bool, n int) *image.NRGBA { return walking(320, 240, min((n-from)/pace, 7), dark) }), b.capturer()
		s.dark = dark
		k := b.keyboard()
		b.keys.start()
		again := func(every int) { s.Lock(); defer s.Unlock(); from, pace = s.n, every }
		is := map[bool]string{false: "light", true: "dark"}
		w.chooses("clip", "")
		again(2)
		k.press(b, keys)
		b.until("it records", func() bool { return b.picker.is == pickFilm })
		b.want("the title", b.picker.title.Get(), "In "+is[dark]+", 1 of 2")
		s.taken(18)
		k.press(b, keys)
		b.until("it asks for the same again", func() bool { return b.picker.is == pickAgain })
		b.want("the title", b.picker.title.Get(), "Now do the same in "+is[!dark])
		b.want("the line", b.picker.line.Get(), "Same pace, "+human(keys)+" starts it")
		b.want("the first one is in the file", b.names()+b.modesOf("text-edit"), "text-edit "+is[dark]+" ")
		b.want("nothing is said yet", b.toast.title, "")
		b.want("the desktop is dark", b.camera.dark(), !dark)
		b.want("the menu goes on with it", b.captureItem("capture").Label, "Record the Same Again")
		b.want("that quitting has nothing to wait for", b.coming.n, 0)
		first := b.lines.clip
		again(4)
		if dark {
			k.press(b, keys)
		} else {
			w.click("bar-again")
		}
		b.until("it records", func() bool { return b.picker.is == pickFilm })
		b.want("the title", b.picker.title.Get(), "In "+is[!dark]+", 2 of 2")
		s.taken(34)
		k.press(b, keys)
		b.until("it is told what became of it", func() bool { return b.toast.passing })
		b.want("what is said", b.toast.title+": "+b.toast.text, "Recorded in light and dark: “text-edit” has both now.")
		b.want("the images", b.names(), "text-edit ")
		b.want("the modes", b.modesOf("text-edit"), "light dark ")
		b.want("the theme went", s.swaps, []bool{!dark, dark})
		c := b.lines.clip
		for m, dark := range []bool{false, true} { // both are there as they were recorded
			all := seen(c, m)
			b.want("the pictures in "+is[dark], len(all), 8)
			for i, p := range all {
				if !p.Equal(pictureOf(walking(320, 240, i, dark))) {
					t.Errorf("picture %d is not right with dark %v", i, dark)
				}
			}
		}
		for i, f := range c.Frames { // and each at its own time, the slower one to its end
			if f.At%40 != 0 {
				t.Errorf("frame %d comes after %d ms", i, f.At)
			}
			m := map[bool]int{false: 0, true: 1}[dark]
			if f.Pics[m] != first.Frames[first.Frame(f.At+19)].Pics[0] {
				t.Errorf("after %d ms the first recording is not as it was", f.At)
			}
		}
		b.want("that the longer one is all there", c.End > first.End+300, true)
		b.undo()
		b.want("the modes after undo", b.modesOf("text-edit"), is[dark]+" ")
	}
}

// The second one can be left out, thrown away, or be of something else.
func TestBarOnlyOneOfBoth(t *testing.T) {
	begin := func(t *testing.T) (*bench, *screen, *barWindow) {
		b := newBench(t)
		s, w := b.screen(moving), b.capturer()
		w.chooses("clip", "")
		w.click("bar-take")
		b.until("it records", func() bool { return b.picker.is == pickFilm })
		s.taken(6)
		w.click("bar-end")
		b.until("it asks for the same again", func() bool { return b.picker.is == pickAgain })
		return b, s, w
	}
	over := func(b *bench, s *screen, said string) {
		b.t.Helper()
		b.until("something is said", func() bool { return b.toast.passing })
		b.until("it is over", func() bool { return !b.recording() })
		b.want("what is said", b.toast.title, said)
		b.want("the bar", b.picker.is, pickNothing)
		b.want("the desktop is dark", b.camera.dark(), false)
		b.want("the theme went", s.swaps, []bool{true, false})
		if !b.eye.TryLock() {
			b.t.Fatal("nobody else can take a picture")
		}
		b.eye.Unlock()
	}
	t.Run("left out", func(t *testing.T) {
		b, s, w := begin(t)
		w.click("bar-only")
		over(b, s, "Recorded "+brief(b.lines.clip.End))
		b.want("the images", b.names()+b.modesOf("text-edit"), "text-edit light ")
	})
	t.Run("thrown away", func(t *testing.T) {
		b, s, w := begin(t)
		w.click("bar-again")
		b.until("it records", func() bool { return b.picker.is == pickFilm })
		s.taken(3)
		w.click("bar-drop")
		over(b, s, "Recorded "+brief(b.lines.clip.End))
		b.want("the images", b.names()+b.modesOf("text-edit"), "text-edit light ")
	})
	second := func(b *bench, s *screen, w *barWindow) {
		w.click("bar-again")
		b.until("it records", func() bool { return b.picker.is == pickFilm })
		s.taken(6)
		w.click("bar-end")
	}
	t.Run("of another size", func(t *testing.T) {
		b, s, w := begin(t)
		s.Lock()
		s.look = func(dark bool, n int) *image.NRGBA { return walking(300, 240, n/2, dark) }
		s.Unlock()
		second(b, s, w)
		over(b, s, "The two don't go together")
		b.want("the images", b.names()+b.modesOf("text-edit")+b.modesOf("text-edit-2"), "text-edit text-edit-2 light dark ")
	})
	t.Run("without the first one", func(t *testing.T) {
		b, s, w := begin(t)
		b.run(.1)
		b.studio.remove(b.image)
		second(b, s, w)
		over(b, s, "The two don't go together")
		b.want("the images", b.names()+b.modesOf("text-edit"), "text-edit dark ")
	})
	t.Run("with another file", func(t *testing.T) { // whose images have the same numbers
		b, s, w := begin(t)
		b.run(.1)
		other := document.New("light")
		c := b.lines.clip
		if err := other.Edit("Add", func(st *document.State) error {
			st.Images = append(st.Images, document.Image{Name: "other", Clip: c})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		b.studio.show(other)
		b.want("the number of its clip", b.now.Images[0].ID, 1)
		second(b, s, w)
		over(b, s, "The two don't go together")
		b.want("the images", b.names()+b.modesOf("other")+b.modesOf("text-edit"), "other text-edit light dark ")
	})
	t.Run("the window went", func(t *testing.T) {
		b, s, w := begin(t)
		take := b.camera.take
		b.camera.take = func(of aim) (*document.Picture, error) { // it is another one by now
			if of.id == 7 {
				return nil, errors.New("the window has gone")
			}
			return take(of)
		}
		s.Lock()
		s.id = 9
		s.Unlock()
		w.click("bar-again")
		b.until("it records", func() bool { return b.picker.is == pickFilm })
		s.taken(6)
		w.click("bar-end")
		b.until("something is said", func() bool { return b.toast.passing })
		b.want("the desktop is dark", b.camera.dark(), false)
		b.want("the modes", b.modesOf("text-edit"), "light dark ")
	})
	t.Run("the end of the app", func(t *testing.T) {
		b, s, _ := begin(t)
		quits := b.quits()
		b.want("that it may quit without asking", b.askToQuit(), false)
		b.until("it asks about the clip", b.unsaved.open.Get)
		b.until("the desktop is as it was", func() bool { return !b.camera.dark() })
		b.run(.4)
		b.click("unsaved-leave")
		b.until("it is told to quit", func() bool { return *quits == 1 })
		b.finish()
		b.want("the theme went", s.swaps, []bool{true, false})
	})
	t.Run("a screenshot meanwhile", func(t *testing.T) {
		b, s, w := begin(t)
		b.everywhere("shoot")() // which starts the second one
		b.until("it records", func() bool { return b.picker.is == pickFilm })
		s.taken(3)
		w.click("bar-drop")
		over(b, s, "Recorded "+brief(b.lines.clip.End))
	})
}

// An app that does not follow the system is to be swapped by hand.
func TestBarAsksForTheAppsOwnTheme(t *testing.T) {
	b, own := newBench(t), true
	s, w := b.screen(func(_ bool, n int) *image.NRGBA { return walking(320, 240, n, own) }), b.capturer()
	w.chooses("clip", "")
	w.click("bar-take")
	b.until("it records", func() bool { return b.picker.is == pickFilm })
	b.want("the title", b.picker.title.Get(), "In dark, 1 of 2")
	s.taken(5)
	w.click("bar-end")
	b.until("it asks for the same again", func() bool { return b.picker.is == pickAgain })
	b.want("the title", b.picker.title.Get(), "Now do the same in light")
	b.want("the line", b.picker.line.Get(), "Swap the app's own theme first")
	b.want("the first one is", b.modesOf("text-edit"), "dark ")
	w.click("bar-only")
	b.until("the desktop is as it was", func() bool { return !b.camera.dark() })
}

// While the time is stopped nothing is recorded. One can begin again, or throw it all away.
func TestBarPauseAndAgain(t *testing.T) {
	b := newBench(t)
	at := 0
	s := b.screen(func(dark bool, _ int) *image.NRGBA { return walking(320, 240, at, dark) })
	w := b.capturer()
	shows := func(n int) { s.Lock(); at = n; s.Unlock() }
	w.chooses("clip", "light")
	w.click("bar-take")
	b.until("it records", func() bool { return b.picker.is == pickFilm })
	for n := range 4 {
		shows(n)
		s.taken(3)
	}
	w.click("bar-pause")
	time.Sleep(2 * time.Second / perSecond)
	shows(9)
	n := s.n
	time.Sleep(700 * time.Millisecond)
	b.want("the pictures meanwhile", s.n, n)
	w.u.PointerMove(w.at("bar-pause").X+18, 32)
	w.run(.1)
	b.run(.05)
	b.want("the line", b.picker.line.Get(), "Go on")
	shows(4)
	w.click("bar-pause")
	s.taken(3)
	w.click("bar-end")
	b.until("the clip is there", func() bool { return b.lines.clip != nil })
	c := b.lines.clip
	if c.End > 1500 {
		t.Errorf("the clip has %d ms, and with that the pause", c.End)
	}
	b.want("the frames", len(c.Frames), 5)
	for i, f := range c.Frames {
		if !f.Pics[0].Equal(pictureOf(walking(320, 240, i, false))) {
			t.Errorf("frame %d is not what was in the window", i)
		}
	}

	shows(0)
	w.opens()
	w.click("bar-take")
	b.until("it records", func() bool { return b.picker.is == pickFilm })
	for n := range 4 {
		shows(n)
		s.taken(3)
	}
	opened := w.opened
	w.click("bar-restart")
	s.taken(3)
	shows(6)
	s.taken(3)
	b.want("the bar that opened anew", w.opened, opened)
	w.click("bar-end")
	b.until("the clip is there", func() bool { return b.names() == "text-edit text-edit-2 " })
	b.want("the frames of the second one", len(b.lines.clip.Frames), 2)

	was := b.toast.turn
	w.opens()
	w.click("bar-take")
	b.until("it records", func() bool { return b.picker.is == pickFilm })
	s.taken(3)
	w.click("bar-drop")
	b.until("it is over", func() bool { return !b.recording() })
	b.run(.2)
	b.want("the images", b.names(), "text-edit text-edit-2 ")
	b.want("something is said", b.toast.turn > was+1, false)
	b.until("nothing is waited for", func() bool { return b.coming.n == 0 })
}

// The steps of a clip are of the window that was chosen, whatever is in front.
func TestBarSteps(t *testing.T) {
	for theme, want := range map[string]string{"light": "[light]", "dark": "[dark]", "": "[light dark]"} {
		b := newBench(t)
		at, of := 0, []uintptr{}
		s := b.screen(func(dark bool, _ int) *image.NRGBA { return walking(320, 240, at, dark) })
		take := b.camera.take
		b.camera.take = func(w aim) (*document.Picture, error) { of = append(of, w.id); return take(w) }
		w := b.capturer()
		w.chooses("steps", theme)
		w.click("bar-take")
		b.until("the bar is there", func() bool { return b.picker.is == pickStep })
		b.until("the desktop is ready", func() bool { return b.camera.dark() == (theme == "dark") && b.picker.told == "" })
		s.Lock()
		s.id = 8 // another one comes in front
		s.Unlock()
		for i := range 3 {
			s.Lock()
			at = i
			s.Unlock()
			was := b.picker.title.Get()
			w.click("bar-step")
			b.until("the step is taken", func() bool { return b.picker.title.Get() != was })
			b.want("the title", b.picker.title.Get(), fmt.Sprintf("Step %d", i+1))
		}
		w.click("bar-end")
		b.until("the clip is there", func() bool { return b.lines.clip != nil })
		b.want("the modes", b.now.Modes, want)
		b.want("the steps", len(b.lines.clip.Frames), 3)
		b.want("the desktop is dark after it", b.camera.dark(), false)
		if slices.Contains(of, 8) {
			t.Error("another window was taken")
		}

		w.chooses("steps", theme)
		w.click("bar-take")
		b.until("the bar is there", func() bool { return b.picker.is == pickStep })
		b.until("the desktop is ready", func() bool { return b.camera.dark() == (theme == "dark") && b.picker.told == "" })
		w.click("bar-step")
		b.until("the step is taken", func() bool { return b.picker.title.Get() == "Step 1" })
		w.click("bar-drop")
		b.until("it is over", func() bool { return !b.recording() })
		b.run(.2)
		b.want("the images", b.names(), "text-edit ")
		b.want("the desktop is dark after it", b.camera.dark(), false)
	}
}

// Without a graphics card it takes a while until a window shows anything. The one before it stays.
func TestBarStaysUntilTheNextIsDrawn(t *testing.T) {
	b := newBench(t)
	var gone atomic.Int32
	b.picker.shut = func() { gone.Add(1) }
	u := ui.NewUI()
	b.picker.instead(func(there func()) func() {
		if err := u.AddTree(onceDrawn(ui.FlexRow().ID("bar"), there)); err != nil {
			t.Fatal(err)
		}
		return func() { gone.Add(10) }
	})
	frame := func() {
		u.Flush()
		if err := u.Layout(ui.Rect{W: 100, H: 50}); err != nil {
			t.Fatal(err)
		}
	}
	if err := u.Layout(ui.Rect{W: 100, H: 50}); err != nil { // as a window does before its first frame
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	b.want("windows that are gone before the next is drawn", int(gone.Load()), 0)
	frame()
	time.Sleep(50 * time.Millisecond)
	b.want("and while it is drawn", int(gone.Load()), 0)
	frame()
	b.until("the one before is gone", func() bool { return gone.Load() == 1 })
	b.picker.shut()
	b.want("and only the next is closed then", int(gone.Load()), 11)
}

// No word in the bar is cut off, or goes on in another line.
func TestBarFits(t *testing.T) {
	b := newBench(t)
	b.kept.Hotkeys = map[string]string{"capture": "CmdOrCtrl+Alt+Shift+9"}
	b.keyboard()
	b.screen(plain)
	w := b.capturer()
	fits := func(what string, ids ...string) {
		t.Helper()
		w.run(.2)
		for _, id := range ids {
			at := w.at(id)
			text, size, weight := w.said(id)
			if wide := textWidth(w.u, text, size, weight); wide > at.W+1 {
				t.Errorf("%s: %q needs %.0f and has %.0f", what, text, wide, at.W)
			}
			if at.X < 0 || at.X+at.W > w.area.W || at.Y < 0 || at.Y+at.H > w.area.H || at.H > size*1.8 {
				t.Errorf("%s: %q is at %v of %v", what, text, at, w.area)
			}
		}
	}
	last := func(what, id string) {
		t.Helper()
		if at := w.at(id); at.X+at.W > w.area.W-8 {
			t.Errorf("%s: %s ends at %.0f of %.0f", what, id, at.X+at.W, w.area.W)
		}
	}
	w.opens()
	for i := range 3 {
		w.segment(b.picker.how, i)
		fits("to choose", "bar-keys")
		last("to choose", "bar-take")
	}
	swap := b.camera.setDark
	b.camera.setDark = nil
	b.picker.close()
	w.opens()
	last("without the themes", "bar-take")
	b.camera.setDark = swap
	b.picker.close()
	b.picker.films(aim{app: "Microsoft Edge"}, plan{half: half{id: 1}, in: inBoth}, true)
	b.picker.clock.Set("10:00")
	fits("a recording", "bar-title", "bar-line", "bar-clock")
	last("a recording", "bar-drop")
	b.picker.say("No screenshots meanwhile", time.Second)
	b.run(.05)
	fits("a recording", "bar-line")
	for _, dark := range []bool{false, true} {
		for _, follows := range []bool{false, true} {
			b.picker.again(aim{}, dark, follows)
			fits("the same again", "bar-title", "bar-line")
			last("the same again", "bar-only")
		}
	}
	b.picker.steps(aim{}, false)
	fits("steps", "bar-title", "bar-line")
	b.picker.stepped(120, 120, false)
	fits("steps", "bar-title", "bar-line")
	b.picker.say("Taking it in light and dark…", time.Second)
	b.run(.05)
	fits("steps", "bar-line")
	last("steps", "bar-drop")
	b.picker.done()
	b.picker.steps(aim{}, true)
	fits("steps of an agent", "bar-title", "bar-line")
}

// said is what a text in the bar says, and in what letters.
func (w *barWindow) said(id string) (text string, size float64, weight int) {
	w.b.t.Helper()
	is, ok := w.u.Lookup(id)
	if !ok {
		w.b.t.Fatalf("there is no %s in the bar", id)
	}
	return is.Text, is.Size, is.Weight
}
