package main

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
)

// The whole screen is there to choose as well. Its colours do not say which theme it has: there is a
// picture behind the windows. And what is on it takes the new theme one after the other.
func TestBarScreen(t *testing.T) {
	is := map[bool]string{false: "light", true: "dark"}
	for _, dark := range []bool{false, true} {
		for theme, want := range map[string]string{"light": "light ", "dark": "dark ", "": "light dark "} {
			t.Run(is[dark]+" to "+cmp.Or(theme, "both"), func(t *testing.T) {
				b := newBench(t)
				s, w := b.screen(plain), b.capturer()
				s.dark, s.late = dark, [2]int{3, 8}
				w.chooses("", theme)
				w.of("screen")
				b.want("what is chosen", b.kept.Capture, choice{What: "screen", Theme: theme})
				w.click("bar-take")
				b.want("the bar", w.u == nil, true)
				b.until("it is there", func() bool { return b.toast.title != "" })
				b.want("the images", b.names(), "screen ")
				b.want("their modes", b.modesOf("screen"), want)
				swaps := []bool{!dark, dark}
				if theme == is[dark] {
					swaps = nil
				}
				b.want("the theme went", s.swaps, swaps)
				if theme == "" {
					b.want("what is said", b.toast.title, "Taken in light and dark")
				}
				s.late = [2]int{}
				for m, p := range b.now.Images[0].Pics {
					if s.dark = b.now.Modes[m] == "dark"; p != nil && !p.Equal(pictureOf(s.desktop(allOfIt))) {
						t.Errorf("the %s one is not all in that theme", b.now.Modes[m])
					}
				}
			})
		}
	}
}

// One theme after the other makes one image of the screen, too. Another page does not take the place
// of one that is there.
func TestBarScreenOneByOne(t *testing.T) {
	b := newBench(t)
	page := 3
	s, w := b.screen(func(dark bool, _ int) *image.NRGBA { return card(320, 240, page, dark) }), b.capturer()
	take := func(theme string) {
		t.Helper()
		w.chooses("", theme)
		w.of("screen")
		turn := b.toast.turn
		w.click("bar-take")
		b.until("something is said", func() bool { return b.toast.turn != turn })
	}
	take("light")
	b.want("what is said", b.toast.title, "Taken in light")
	take("dark")
	b.want("what is said", b.toast.title, "Taken in light and dark")
	b.want("the images", b.names()+b.modesOf("screen"), "screen light dark ")
	for _, theme := range []string{"dark", ""} {
		take(theme)
		b.want("what is said", b.toast.title, "Nothing has changed")
		b.want("and why", b.toast.text, map[string]string{"dark": "It is there already.", "": "Both are there already."}[theme])
	}
	page = 9
	take("dark")
	b.want("the images", b.names()+b.modesOf("screen")+b.modesOf("screen-2"), "screen screen-2 light dark dark ")
	take("light")
	b.want("the images", b.names()+b.modesOf("screen-2"), "screen screen-2 light dark ")
	b.want("the desktop is dark", s.dark, false)
}

func TestBarScreenClips(t *testing.T) {
	b := newBench(t)
	from, pace := 0, 2
	s, w := b.screen(func(dark bool, n int) *image.NRGBA { return walking(320, 240, min((n-from)/pace, 7), dark) }), b.capturer()
	again := func(every int) { s.Lock(); defer s.Unlock(); from, pace = s.n, every }
	w.chooses("clip", "")
	w.of("screen")
	again(2)
	w.click("bar-take")
	b.until("it records", func() bool { return b.picker.is == pickFilm })
	b.want("the title", b.picker.title.Get(), "In light, 1 of 2")
	b.want("on the screen of", w.near, allOfIt)
	s.taken(18)
	w.click("bar-end")
	b.until("it asks for the same again", func() bool { return b.picker.is == pickAgain })
	b.want("the line", b.picker.line.Get(), "Keep the same pace")
	again(3)
	w.click("bar-again")
	b.until("it records", func() bool { return b.picker.is == pickFilm })
	s.taken(26)
	w.click("bar-end")
	b.until("it is told what became of it", func() bool { return b.toast.passing })
	b.want("what is said", b.toast.title, "Recorded in light and dark")
	b.want("the images", b.names()+b.modesOf("screen"), "screen light dark ")
	last := b.lines.clip.Frames[len(b.lines.clip.Frames)-1]
	b.want("that both are there to the end", last.Pics[0].Brightness() > last.Pics[1].Brightness(), true)

	w.chooses("steps", "")
	w.click("bar-take")
	b.until("it waits for steps", func() bool { return b.picker.is == pickStep })
	for n := range 2 {
		again(1)
		w.click("bar-step")
		b.until("it is taken", func() bool { return b.picker.title.Get() == fmt.Sprintf("Step %d", n+1) })
		b.want("it says nothing of places", b.picker.usual, "Do the next one")
	}
	w.click("bar-end")
	b.until("the clip is there", func() bool { return b.names() == "screen screen-2 " })
	b.want("its modes", b.modesOf("screen-2"), "light dark ")
}

// Something on a screen can move for ever. The desktop does not have the other theme for longer than
// for a window then.
func TestBarScreenNeverRests(t *testing.T) {
	b := newBench(t)
	s, w := b.screen(moving), b.capturer()
	w.chooses("", "")
	w.of("screen")
	w.click("bar-take")
	b.until("it is there", func() bool { return b.toast.title != "" })
	b.want("the modes", b.modesOf("screen"), "light dark ")
	b.want("the theme went", s.swaps, []bool{true, false})
	if long := s.when[1].Sub(s.when[0]); long > 2*restless+500*time.Millisecond {
		t.Errorf("the desktop had the other theme for %v", long)
	}
}

// A cursor that blinks does not keep the desktop in the other theme.
func TestBarScreenWithACursor(t *testing.T) {
	b := newBench(t)
	s, w := b.screen(func(dark bool, n int) *image.NRGBA {
		m := card(320, 240, 3, dark)
		if n%2 == 0 {
			draw.Draw(m, image.Rect(100, 60, 102, 78), image.NewUniform(color.NRGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
		}
		return m
	}), b.capturer()
	w.chooses("", "")
	w.of("screen")
	w.click("bar-take")
	b.until("it is there", func() bool { return b.toast.title != "" })
	b.want("the modes", b.modesOf("screen"), "light dark ")
	if long := s.when[1].Sub(s.when[0]); long > restless {
		t.Errorf("the desktop had the other theme for %v", long)
	}
}

// Where the small windows of the app can't be left out of a picture of the screen, there are none
// while it is taken. How to end it is said before.
func TestBarScreenWithoutTheBar(t *testing.T) {
	b := newBench(t)
	b.keyboard()
	from := 0
	s, w := b.screen(func(dark bool, n int) *image.NRGBA { return walking(320, 240, min(n-from, 5), dark) }), b.capturer()
	b.camera.asSeen = func(at image.Rectangle) (*document.Picture, error) { return b.camera.take(aim{part: true, at: at}) }
	again := func() { s.Lock(); defer s.Unlock(); from = s.n }
	in := func(is int) {
		t.Helper()
		b.until(fmt.Sprintf("the bar is %d", is), func() bool { return b.picker.is == is })
	}
	w.chooses("clip", "")
	w.of("screen")
	w.click("bar-take")
	in(pickSoon)
	b.want("the title", b.picker.title.Get(), "In light, 1 of 2")
	b.want("the line", b.picker.line.Get(), human("CmdOrCtrl+Shift+2")+" ends it")
	b.want("nothing is taken yet", s.n, 0)
	in(pickNothing)
	s.taken(6)
	b.want("the bar", w.u == nil, true)
	b.studio.capture()
	in(pickAgain)
	again()
	b.studio.capture()
	in(pickSoon)
	b.want("the title", b.picker.title.Get(), "In dark, 2 of 2")
	in(pickNothing)
	s.taken(6)
	b.studio.capture()
	b.until("it is told what became of it", func() bool { return b.toast.passing })
	b.want("the images", b.names()+b.modesOf("screen"), "screen light dark ")

	w.chooses("steps", "")
	w.click("bar-take")
	in(pickStep)
	for n := range 2 {
		go b.studio.capture()
		in(pickNothing)
		in(pickStep)
		b.want("the title", b.picker.title.Get(), fmt.Sprintf("Step %d", n+1))
	}
	w.click("bar-end")
	b.until("the clip is there", func() bool { return b.names() == "screen screen-2 " })

	w.chooses("steps", "dark")
	w.click("bar-take")
	in(pickNothing) // while the theme is swapped
	in(pickStep)
	b.want("the desktop is dark", s.dark, true)
	w.click("bar-drop")
	in(pickNothing)
	b.until("the desktop is light", func() bool { return !b.recording() })
	b.want("the theme", s.dark, false)

	b.kept.Hotkeys = map[string]string{"capture": noKeys}
	w.chooses("clip", "light")
	w.click("bar-take")
	in(pickSoon)
	b.want("the line without keys", b.picker.line.Get(), "End it under Capture")
	b.recorder.tell(discard)
	b.until("it is thrown away", func() bool { return !b.recording() })
}
