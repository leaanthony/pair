package main

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/leaanthony/pair/app/internal/document"
)

// stroll is a window in which something walks for as long as it is told to, and rests otherwise.
type stroll struct{ at, to atomic.Int32 }

func (g *stroll) look(dark bool, _ int) *image.NRGBA {
	if g.at.Load() < g.to.Load() {
		g.at.Add(1)
	}
	return walking(320, 240, int(g.at.Load())/2, dark)
}

// walks has it go some steps on, and waits until each of them was recorded.
func (g *stroll) walks(s *screen, steps int32) {
	s.b.t.Helper()
	g.to.Add(2 * steps)
	s.b.until("it has walked", func() bool { return g.at.Load() == g.to.Load() })
	s.taken(3)
}

// films says that something is recorded just now, and not only taken in both themes before that.
func (b *bench) films() bool { return b.picker.is == pickFilm && b.picker.busy == "" }

// told waits for what is said at the end.
func (b *bench) told() string {
	b.t.Helper()
	b.until("it is told what became of it", func() bool { return b.toast.passing })
	b.until("it is over", func() bool { return !b.recording() })
	b.run(.1)
	if !b.eye.TryLock() {
		b.t.Fatal("nobody else can take a picture")
	}
	b.eye.Unlock()
	return b.toast.title + ": " + b.toast.text
}

// apiece are the pictures of a clip in one mode, without those that go on.
func apiece(c *document.Clip, mode int) (all []*document.Picture) {
	for _, f := range c.Frames {
		if p := f.Pics[mode]; len(all) == 0 || all[len(all)-1] != p {
			all = append(all, p)
		}
	}
	return all
}

// A clip in both themes is recorded once. The app takes the window in both before that and after it,
// and works out the rest.
func TestBarClipInBoth(t *testing.T) {
	for _, dark := range []bool{false, true} {
		b := newBench(t)
		const keys = "CmdOrCtrl+Shift+2"
		is, step := map[bool]string{false: "light", true: "dark"}, stroll{}
		s, w := b.screen(step.look), b.capturer()
		s.dark = dark
		s.follows(12)
		k := b.keyboard()
		b.keys.start()
		w.chooses("clip", "")
		k.press(b, keys)
		busy := func(when string) {
			t.Helper()
			b.until("the theme is swapped "+when, func() bool { return b.camera.dark() != dark })
			b.want("the bar "+when, b.picker.is, pickFilm)
			b.want("its title", b.picker.title.Get(), "Text Edit")
			b.want("its line", b.picker.line.Get(), taking)
			for _, id := range []string{"bar-pause", "bar-restart", "bar-drop", "bar-end"} {
				w.click(id) // there is nothing to end
			}
			b.want("it is still that", b.picker.busy, taking)
			b.want("the film stands still", b.recorder.paused.Load(), false)
		}
		busy("before")
		b.until("it records", b.films)
		b.want("the line", b.picker.line.Get(), human(keys)+" ends it")
		b.want("the desktop is dark", b.camera.dark(), dark)
		step.walks(s, 7)
		k.press(b, keys)
		busy("after")
		b.want("nothing is in a file yet", b.doc == nil, true)
		said := b.told()
		c := b.lines.clip
		b.want("what is said", said, "Recorded "+brief(c.End)+" in "+is[dark]+": "+map[bool]string{false: "Dark", true: "Light"}[dark]+" is worked out from that.")
		b.want("the bar", b.picker.is, pickNothing)
		b.want("the images", b.names()+b.modesOf("text-edit"), "text-edit light dark ")
		b.want("the mode shown", b.modeName(b.mode), is[dark])
		b.want("the theme went", s.swaps, []bool{!dark, dark, !dark, dark})
		b.want("what is left to fix", len(b.problems), 0)
		for m, night := range []bool{false, true} {
			all := apiece(c, m)
			b.want("the pictures in "+is[night], len(all), 8)
			for i, p := range all {
				if !p.Equal(pictureOf(walking(320, 240, i, night))) {
					t.Errorf("recorded in %s, picture %d is not right in %s", is[dark], i, is[night])
				}
				b.want("that it was worked out", p.Guessed(), night != dark)
			}
		}
		b.packed()
		b.undo()
		b.want("the images after undo", b.names(), "")
	}
}

// What can go wrong with that.
func TestBarClipInBothOrNot(t *testing.T) {
	begin := func(t *testing.T, change func(*bench, *screen)) (*bench, *screen, *barWindow, *stroll) {
		b, step := newBench(t), &stroll{}
		s, w := b.screen(step.look), b.capturer()
		if change != nil {
			change(b, s)
		}
		w.chooses("clip", "")
		w.click("bar-take")
		b.until("it records", b.films)
		return b, s, w, step
	}
	once, twice := []bool{true, false}, []bool{true, false, true, false}
	ends := func(b *bench, s *screen, said, modes string, swaps []bool) {
		b.t.Helper()
		if got := b.told(); !strings.HasPrefix(got, said) {
			b.t.Errorf("it says %q, and should say %q", got, said)
		}
		b.want("the images", b.names()+b.modesOf("text-edit"), "text-edit "+modes)
		b.want("the theme went", fmt.Sprint(s.swaps), fmt.Sprint(swaps))
		b.want("the desktop is dark", b.camera.dark(), false)
		b.want("the bar", b.picker.is, pickNothing)
	}
	right := func(b *bench) {
		b.t.Helper()
		for m, night := range []bool{false, true} {
			for i, p := range apiece(b.lines.clip, m) {
				if !p.Equal(pictureOf(walking(320, 240, i, night))) {
					b.t.Errorf("picture %d is not right with dark %v", i, night)
				}
			}
		}
	}
	t.Run("it has no other theme", func(t *testing.T) {
		b, s, w, step := begin(t, func(_ *bench, s *screen) {
			look := s.look
			s.look = func(_ bool, n int) *image.NRGBA { return look(true, n) }
		})
		step.walks(s, 4)
		w.click("bar-end")
		b.told()
		ends(b, s, "Recorded "+brief(b.lines.clip.End)+" in dark only: Text Edit looks the same in both themes.", "dark ", once)
		b.want("what is left to fix", len(b.problems), 0)
	})
	t.Run("the theme stays", func(t *testing.T) {
		b, s, w, step := begin(t, func(b *bench, _ *screen) {
			b.camera.setDark = func(bool) error { return errors.New("the system does not let it") }
		})
		step.walks(s, 4)
		w.click("bar-end")
		b.told()
		ends(b, s, "Recorded "+brief(b.lines.clip.End)+" in light only: The system does not let it.", "light ", nil)
	})
	t.Run("the window goes", func(t *testing.T) {
		b, s, _, step := begin(t, nil)
		step.walks(s, 4)
		s.Lock()
		take := b.camera.take
		s.Unlock()
		var gone atomic.Bool
		b.camera.take = func(of aim) (*document.Picture, error) {
			if gone.Load() {
				return nil, errors.New("the window has gone")
			}
			return take(of)
		}
		gone.Store(true)
		ends(b, s, "It ended after ", "light dark ", once)
		b.want("and why", b.toast.text, "The window has gone.")
		right(b)
	})
	t.Run("the window gets another size", func(t *testing.T) {
		b, s, _, step := begin(t, nil)
		step.walks(s, 4)
		s.Lock()
		s.look = func(dark bool, n int) *image.NRGBA { return walking(300, 240, 4, dark) }
		s.Unlock()
		ends(b, s, "It ended after ", "light dark ", twice)
		b.want("and why", b.toast.text, "The window has another size now.")
		right(b)
	})
	t.Run("nothing moves", func(t *testing.T) {
		b, s, w, _ := begin(t, nil)
		s.taken(4)
		w.click("bar-end")
		ends(b, s, "Nothing moved: So “text-edit” is one picture.", "light dark ", once)
		for m, night := range []bool{false, true} {
			if p := b.now.Images[0].Pics[m]; !p.Equal(pictureOf(walking(320, 240, 0, night))) {
				t.Errorf("the picture is not right with dark %v", night)
			}
		}
	})
	t.Run("it begins again", func(t *testing.T) {
		b, s, w, step := begin(t, nil)
		step.walks(s, 2)
		w.click("bar-restart")
		b.until("it records again", b.films)
		step.at.Store(0)
		step.to.Store(0)
		step.walks(s, 3)
		w.click("bar-end")
		ends(b, s, "Recorded ", "light dark ", slices.Concat(twice, once))
	})
	t.Run("it is thrown away", func(t *testing.T) {
		b, s, w, step := begin(t, nil)
		step.walks(s, 2)
		w.click("bar-drop")
		b.until("it is over", func() bool { return !b.recording() })
		b.run(.1)
		b.want("a file", b.doc == nil, true)
		b.want("the theme went", s.swaps, once)
	})
	t.Run("the app ends", func(t *testing.T) {
		b, s, _, step := begin(t, nil)
		quits := b.quits()
		step.walks(s, 3)
		b.want("that it may quit at once", b.askToQuit(), false)
		b.until("it is told to quit again", func() bool { return *quits == 1 })
		b.want("the images", b.names()+b.modesOf("text-edit"), "text-edit light dark ")
		b.want("the theme went", s.swaps, twice)
		right(b)
	})
}
