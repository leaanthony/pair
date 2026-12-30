package main

import (
	"errors"
	"image"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// around has the small windows of the app be in pictures of the screen, as under X11.
func (b *bench) around() {
	b.camera.asSeen = func(at image.Rectangle) (*document.Picture, error) { return b.camera.take(aim{part: true, at: at}) }
}

// follows has the window take a new theme only after some more pictures.
func (s *screen) follows(after int) {
	look := s.look
	s.look = func(dark bool, n int) *image.NRGBA {
		return look(dark != (len(s.swaps) > 0 && n-s.since < after), n)
	}
}

// A film that is ended before it begins leaves nothing behind.
func TestBarEndsBeforeItBegins(t *testing.T) {
	over := func(b *bench, s *screen, title, text string) {
		b.t.Helper()
		b.until("it is over", func() bool { return !b.recording() })
		b.run(.2)
		b.want("what is said", b.toast.title, title)
		b.want("and why", b.toast.text, text)
		b.want("the bar", b.picker.is, pickNothing)
		b.want("the desktop is dark", b.camera.dark(), false)
		b.want("what is waited for", b.coming.n, 0)
		if !b.eye.TryLock() {
			b.t.Fatal("nobody else can take a picture")
		}
		b.eye.Unlock()
	}
	begin := func(t *testing.T) (*bench, *screen, *barWindow) {
		b := newBench(t)
		b.keyboard()
		s, w := b.screen(moving), b.capturer()
		b.around()
		w.chooses("clip", "")
		w.of("screen")
		w.click("bar-take")
		b.until("it says how to end it", func() bool { return b.picker.is == pickSoon })
		return b, s, w
	}
	const no, why = "No picture was taken", "It was ended before it began."
	t.Run("by the hotkey", func(t *testing.T) {
		b, s, _ := begin(t)
		b.studio.capture()
		over(b, s, no, why)
		b.want("a file", b.doc == nil, true)
	})
	t.Run("thrown away", func(t *testing.T) {
		b, s, w := begin(t)
		w.click("bar-drop")
		over(b, s, "", "")
		b.want("a file", b.doc == nil, true)
	})
	for _, theme := range []string{"dark", ""} {
		t.Run("while the theme is swapped for "+map[string]string{"dark": "one", "": "both"}[theme], func(t *testing.T) {
			b := newBench(t)
			s, w := b.screen(plain), b.capturer()
			s.follows(15)
			w.chooses("clip", theme)
			w.click("bar-take")
			b.until("the desktop is dark", b.camera.dark)
			b.studio.capture()
			over(b, s, no, why)
			b.want("the theme went", s.swaps, []bool{true, false})
			b.want("a file", b.doc == nil, true)
		})
	}
}

// Steps in a theme that the system does not go to would be in the other one.
func TestBarStepsWithoutTheirTheme(t *testing.T) {
	b := newBench(t)
	b.keyboard()
	b.screen(plain)
	w := b.capturer()
	b.camera.setDark = func(bool) error { return errors.New("the system does not let it") }
	w.chooses("steps", "dark")
	w.click("bar-take")
	b.until("it is said", func() bool { return b.toast.passing })
	b.want("what is said", b.toast.title+": "+b.toast.text, "No picture was taken: The system does not let it.")
	b.want("it goes on", b.recording(), false)
	b.want("the bar", b.picker.is, pickNothing)
	b.want("what is waited for", b.coming.n, 0)
	w.chooses("steps", "light") // which it is in
	w.click("bar-take")
	b.until("it waits for steps", func() bool { return b.picker.is == pickStep && b.picker.told == "" })
	w.click("bar-step")
	b.until("the step is taken", func() bool { return b.picker.title.Get() == "Step 1" })
}

// What a toast says about a step is not in the next one, where it would be seen.
func TestToastIsInNoStep(t *testing.T) {
	b := newBench(t)
	b.screen(plain)
	w := b.capturer()
	b.around()
	var there, fails atomic.Bool
	b.toast.open = func(func() ui.Element, int) func() {
		there.Store(true)
		return func() { there.Store(false) }
	}
	take := b.camera.take
	b.camera.take = func(of aim) (*document.Picture, error) {
		for start := time.Now(); there.Load(); time.Sleep(time.Millisecond) { // as the camera waits there
			if time.Since(start) > time.Second {
				t.Error("the toast is in the picture")
				break
			}
		}
		if fails.Load() {
			return nil, errors.New("the screen is away")
		}
		return take(of)
	}
	w.chooses("steps", "")
	w.of("screen")
	w.click("bar-take")
	b.until("it waits for steps", func() bool { return b.picker.is == pickStep })
	fails.Store(true)
	go b.studio.capture()
	b.until("it is said", there.Load)
	b.want("what is said", b.toast.title, "That step was not taken")
	b.until("the step is over", func() bool {
		ok := b.eye.TryLock()
		if ok {
			b.eye.Unlock()
		}
		return ok
	})
	fails.Store(false)
	go b.studio.capture()
	b.until("the step is taken", func() bool { return b.picker.title.Get() == "Step 1" })

	// So it is with a picture of the screen.
	w.click("bar-drop")
	b.until("it is over", func() bool { return !b.recording() })
	w.chooses("", "light")
	b.toast.stay("Something", "goes on", "circle-dot", "", nil)
	w.click("bar-take")
	b.until("it is there", func() bool { return b.names() == "screen " })
}

// On a small screen, or on one that shows everything large, the bar has fewer words. All of it can
// be reached.
func TestBarOnASmallScreen(t *testing.T) {
	b := newBench(t)
	b.keyboard()
	s, w := b.screen(plain), b.capturer()
	s.app = "Microsoft Edge"
	for _, across := range []int{1512, 911, 874, 873, 780, 773, 683, 640} {
		b.picker.across = func(image.Rectangle) int { return across }
		for i, what := range b.picker.whats() {
			if what == "area" { // the bar is the same in that
				continue
			}
			for j := range 3 {
				for k := range 3 {
					b.picker.close()
					w.opens()
					w.segment(b.picker.what, i)
					w.segment(b.picker.how, j)
					w.segment(b.picker.in, k)
					w.run(.3)
					b.want("what is chosen", []any{b.picker.what.chosen(), b.picker.how.chosen(), b.picker.in.chosen()}, []any{i, j, k})
					end := 0.
					for _, id := range []string{"bar-close", "bar-what", "bar-how", "bar-in", "bar-take"} {
						at := w.at(id)
						if at.X < end+6 {
							t.Errorf("%d wide: %s begins at %.0f, and what is before it ends at %.0f", across, id, at.X, end)
						}
						end = at.X + at.W
					}
					if w.area.W > float64(across) || end > w.area.W-8 {
						t.Errorf("%d wide: the button ends at %.0f of %.0f", across, end, w.area.W)
					}
				}
			}
		}
		w.look("small-" + []string{"all", "chosen", "none"}[b.picker.terse])
	}
}
