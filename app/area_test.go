package main

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// The mouse draws an area, moves it and moves its sides. Nothing of it leaves the screen, which can
// be anywhere, as there may be others.
func TestRegion(t *testing.T) {
	room, first := image.Rect(-1200, 30, 0, 730), image.Rect(-1000, 100, -800, 200)
	p := image.Pt
	for name, c := range map[string]struct {
		press image.Point
		drag  []image.Point
		want  image.Rectangle
	}{
		"all of it":                  {p(-900, 150), []image.Point{p(0, 0), p(-890, 170)}, image.Rect(-990, 120, -790, 220)},
		"all of it, to the edge":     {p(-900, 150), []image.Point{p(5000, -5000)}, image.Rect(-200, 30, 0, 130)},
		"and to the other one":       {p(-900, 150), []image.Point{p(-5000, 5000)}, image.Rect(-1200, 630, -1000, 730)},
		"the left side":              {p(-1003, 150), []image.Point{p(-1023, 600)}, image.Rect(-1020, 100, -800, 200)},
		"the right side":             {p(-796, 150), []image.Point{p(-700, 40)}, image.Rect(-1000, 100, -704, 200)},
		"the top":                    {p(-900, 104), []image.Point{p(-300, 44)}, image.Rect(-1000, 40, -800, 200)},
		"the foot":                   {p(-900, 199), []image.Point{p(-300, 299)}, image.Rect(-1000, 100, -800, 300)},
		"a corner":                   {p(-1000, 100), []image.Point{p(-1100, 50)}, image.Rect(-1100, 50, -800, 200)},
		"the corner across":          {p(-801, 199), []image.Point{p(-701, 249)}, image.Rect(-1000, 100, -700, 250)},
		"a side past the other one":  {p(-1000, 150), []image.Point{p(-700, 150)}, image.Rect(-800, 100, -700, 200)},
		"a side to the edge":         {p(-794, 150), []image.Point{p(-1, 150)}, image.Rect(-1000, 100, 0, 200)},
		"another one":                {p(-600, 300), []image.Point{p(-590, 310), p(-500, 420)}, image.Rect(-600, 300, -500, 420)},
		"another one, the other way": {p(-600, 300), []image.Point{p(-900, 50)}, image.Rect(-900, 50, -600, 300)},
		"another one, to the corner": {p(-600, 300), []image.Point{p(-1, 729)}, image.Rect(-600, 300, 0, 730)},
		"only a click":               {p(-600, 300), nil, first},
		"hardly more than that":      {p(-600, 300), []image.Point{p(-500, 310)}, first},
		"a side so far that none is": {p(-1000, 150), []image.Point{p(-805, 150)}, first},
		"a click in it":              {p(-900, 150), nil, first},
		"away and back":              {p(-801, 199), []image.Point{p(-300, 700), p(-801, 199)}, first},
	} {
		t.Run(name, func(t *testing.T) {
			a := regionOn(room, first)
			a.press(c.press, 8)
			for _, to := range c.drag {
				a.drag(to)
				if a.at.Dx() > 0 && a.at.Dy() > 0 && !a.at.In(room) {
					t.Errorf("at %v it is %v, and leaves the screen", to, a.at)
				}
			}
			if a.lift(); a.at != c.want {
				t.Errorf("it is %v, want %v", a.at, c.want)
			}
			a.drag(p(-77, 77))
			if a.at != c.want {
				t.Errorf("it is %v, and goes on after the mouse is up", a.at)
			}
		})
	}
	middle := image.Rect(-960, 170, -240, 590)
	for name, last := range map[string]image.Rectangle{"none": {}, "one on another screen": image.Rect(100, 100, 300, 300),
		"one that is larger": image.Rect(-1300, 0, 100, 900), "one line": image.Rect(-900, 100, -100, 101)} {
		if a := regionOn(room, last); a.at != middle {
			t.Errorf("after %s it begins with %v, want %v", name, a.at, middle)
		}
	}
	tiny := regionOn(room, image.Rect(-600, 300, -584, 316))
	if tiny.holds(p(-592, 308), 8) != allEdges {
		t.Error("the smallest one has no middle to move it by")
	}
}

// An area of the screen is drawn over a picture of that. What is taken is what was within the lines,
// to the pixel, on a screen with any number of them.
func TestBarArea(t *testing.T) {
	for name, c := range map[string]struct {
		per  float64
		fine int
	}{"as it is": {1, 1}, "Windows at 125 %": {1.25, 1}, "a Mac": {1, 2}} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.keyboard()
			s, w := b.screen(plain), b.capturer()
			s.room, s.fine, w.per = image.Rect(1000, 20, 2200, 720), c.fine, c.per
			covered := func() {
				t.Helper()
				b.until("the screen is covered", func() bool { return w.covers && w.u != nil })
				w.run(.2)
			}
			w.chooses("", "")
			w.of("area")
			b.want("what is chosen", b.kept.Capture, choice{What: "area"})
			covered()
			b.want("the area", b.picker.cover.at, image.Rect(1240, 160, 1960, 580))
			b.want("the desktop is as it was", len(s.swaps), 0)
			w.look("area-1 " + name)

			at := image.Rect(1200, 100, 1500, 300) // more than the window
			w.draw(image.Pt(1500, 300), image.Pt(1504, 302))
			b.want("the area after hardly more than a click", b.picker.cover.at, image.Rect(1240, 160, 1960, 580))
			w.draw(at.Max, at.Min) // that begins in what is only where one could be
			b.want("the area", b.picker.cover.at, at)
			b.want("it is remembered", b.kept.Area, at)
			b.want("its size", b.picker.cover.size(), fmt.Sprintf("%d × %d", 300*c.fine, 200*c.fine))
			w.look("area-2 " + name)
			w.click("bar-take")
			b.want("the bar", w.u == nil, true)
			b.until("it is there", func() bool { return b.toast.title != "" })
			b.want("what is said", b.toast.title, "Taken in light and dark")
			b.want("the images", b.names()+b.modesOf("area"), "area light dark ")
			taken := func(i int, at image.Rectangle) {
				t.Helper()
				for m, p := range b.now.Images[i].Pics {
					s.Lock()
					was := s.dark
					s.dark = b.now.Modes[m] == "dark"
					if !p.Equal(pictureOf(s.desktop(at))) {
						t.Errorf("the %s one is not what was within the lines", b.now.Modes[m])
					}
					s.dark = was
					s.Unlock()
				}
			}
			taken(0, at)

			w.opens()
			covered()
			b.want("the area", b.picker.cover.at, at)
			at = image.Rect(1060, 100, 1340, 300) // a part of the window
			w.draw(image.Pt(1300, 200), image.Pt(1300-140, 200))
			b.want("the area", b.picker.cover.at, image.Rect(1060, 100, 1360, 300))
			w.draw(image.Pt(1360, 200), image.Pt(1340, 210))
			b.want("the area", b.picker.cover.at, at)
			turn := b.toast.turn
			go b.everywhere("capture")() // the same keys take it
			b.until("it is there", func() bool { return b.toast.turn != turn && !b.recording() })
			b.want("what is said", b.toast.title, "Light and dark line up")
			b.want("the images", b.names()+b.modesOf("text-edit"), "area text-edit light dark ")
			taken(1, at)
		})
	}
}

// While an area is chosen, the bar is where it always is, and does what it always does.
func TestBarAreaAndTheRest(t *testing.T) {
	b := newBench(t)
	k := b.keyboard()
	s, w := b.screen(plain), b.capturer()
	s.room = image.Rect(1000, 20, 2200, 720)
	w.chooses("clip", "dark")
	w.of("area")
	b.until("the screen is covered", func() bool { return w.covers })
	w.run(.2)
	at := w.at("bar")
	b.want("the bar is at the foot", at, ui.Rect{X: (1200 - pickWide) / 2, Y: 700 - pickHigh - 32, W: pickWide, H: pickHigh})
	w.press(at.X+3, at.Y+3)
	b.want("nothing is drawn below it", b.picker.cover.held, noEdge)
	w.segment(b.picker.how, 2)
	w.segment(b.picker.in, 0)
	b.want("what is chosen", b.kept.Capture, choice{"area", "steps", "light"})
	s.Lock()
	s.app = "Microsoft Edge"
	s.Unlock()
	b.until("it follows the window in front", func() bool { return w.name() == s.app })

	w.of("screen")
	b.until("the bar is on its own", func() bool { return !w.covers && w.u != nil })
	w.run(.2)
	b.want("the cover", b.picker.cover == nil, true)
	w.of("area")
	b.until("the screen is covered again", func() bool { return w.covers })
	w.run(.2)
	w.of("")
	b.until("the bar is on its own again", func() bool { return !w.covers && w.u != nil })
	w.run(.2)
	w.of("area")
	b.until("the screen is covered once more", func() bool { return w.covers })
	k.press(b, escape)
	b.until("Escape closes it", func() bool { return w.u == nil && b.picker.is == pickNothing })
	b.want("nothing was taken", b.names(), "")

	// Someone in a hurry presses the keys twice. The area is taken all the same.
	b.kept.Area, b.kept.Capture = image.Rect(1100, 100, 1200, 180), choice{What: "area", Theme: "light"}
	turn := b.toast.turn
	b.studio.capture()
	b.studio.capture()
	b.until("it is taken", func() bool { return b.toast.turn != turn })
	b.want("the images", b.names(), "microsoft-edge ")
	b.want("its size", b.now.Images[0].Pics[0].W, 100)

	b.picker.openCover = nil // as where that can't be
	w.opens()
	b.want("what there is to choose", fmt.Sprint(b.picker.whats()), "[ screen]")
	b.want("what is taken", b.picker.of.app, "Microsoft Edge")
	b.want("the first is lit", b.picker.what.chosen(), 0)
}

// While a clip of an area is made, there is a line around that. It stays between the two parts of one
// in light and dark, and goes with the clip. Nothing else has one.
func TestAreaHasALine(t *testing.T) {
	b := newBench(t)
	s, w := b.screen(func(dark bool, n int) *image.NRGBA { return walking(320, 240, n/2%30, dark) }), b.capturer()
	s.room = image.Rect(1000, 20, 2200, 720)
	at := image.Rect(1060, 100, 1340, 300)
	b.kept.Area = at
	none := image.Rectangle{}
	begins := func(what, how, theme string, is int, marked image.Rectangle) {
		t.Helper()
		b.kept.Capture = choice{What: what, How: how, Theme: theme}
		w.opens()
		b.want("a line, before there is a clip", w.marked, none)
		w.click("bar-take")
		b.until("it begins", func() bool { return b.picker.is == is })
		b.want("the line around "+cmp.Or(what, "a window"), w.marked, marked)
	}
	over := func() {
		t.Helper()
		b.until("it is over", func() bool { return !b.recording() && b.picker.is == pickNothing })
		b.run(.05)
		b.want("a line, after the clip", w.marked, none)
	}
	begins("area", "clip", "", pickFilm, at)
	s.taken(4)
	w.click("bar-restart")
	s.taken(4)
	b.want("the line, as it begins again", w.marked, at)
	w.click("bar-end")
	b.until("it asks for the same again", func() bool { return b.picker.is == pickAgain })
	b.want("the line meanwhile", w.marked, at)
	w.click("bar-again")
	b.until("it records", func() bool { return b.picker.is == pickFilm })
	b.want("the line around the second part", w.marked, at)
	s.taken(4)
	w.click("bar-end")
	over()

	begins("area", "clip", "light", pickFilm, at)
	w.click("bar-drop")
	over()
	begins("area", "steps", "light", pickStep, at)
	b.until("the desktop is ready", func() bool { return b.picker.told == "" && b.eye.TryLock() })
	b.eye.Unlock()
	w.click("bar-step")
	b.until("the step is taken", func() bool { return b.picker.title.Get() == "Step 1" })
	w.click("bar-end")
	over()
	for _, what := range []string{"", "screen"} {
		begins(what, "clip", "light", pickFilm, none)
		w.click("bar-drop")
		over()
	}

	// Where the bar would be in the pictures it is away meanwhile, and the line, which is beside them, is not.
	b.camera.asSeen = func(at image.Rectangle) (*document.Picture, error) { return b.camera.take(aim{part: true, at: at}) }
	begins("area", "clip", "light", pickSoon, at)
	b.until("the bar is away", func() bool { return b.picker.is == pickNothing })
	b.want("the line without the bar", w.marked, at)
	s.taken(4)
	b.want("the line while it is recorded", w.marked, at)
	b.studio.capture()
	over()
}

// On X11 a picture of the screen has the bar in it. What covers the screen shows it as it was before.
func TestAreaWithoutTheBar(t *testing.T) {
	for name, remembered := range map[string]bool{"chosen": false, "remembered": true} {
		t.Run(name, func(t *testing.T) { areaWithoutTheBar(t, remembered) })
	}
}

// The bar can open as someone chose it before. It is not there yet then when the picture is taken,
// or only just.
func areaWithoutTheBar(t *testing.T, remembered bool) {
	b := newBench(t)
	b.keyboard()
	s, w := b.screen(plain), b.capturer()
	s.room = image.Rect(1000, 20, 2200, 720)
	bar := image.Rect(1163, 610, 2037, 688)
	b.picker.foot = func(image.Rectangle, int, int) image.Rectangle { return bar }
	of := func(at image.Rectangle, colour uint8) *image.NRGBA {
		m := image.NewNRGBA(image.Rectangle{Max: at.Size()})
		draw.Draw(m, m.Rect, image.NewUniform(color.Gray{colour}), image.Point{}, draw.Src)
		return m
	}
	looks := func() {
		b.picker.behind.at = bar
		b.picker.behind.show(pictureOf(of(bar, 128)))
	}
	b.camera.asSeen = func(image.Rectangle) (*document.Picture, error) {
		m := of(s.room, 255)
		draw.Draw(m, bar.Sub(s.room.Min), image.Black, image.Point{}, draw.Src)
		if remembered {
			b.studio.post(looks)
		}
		return pictureOf(m), nil
	}
	if remembered {
		b.kept.Capture.What = "area"
		w.opens()
	} else {
		w.opens()
		looks()
		w.of("area")
	}
	b.until("the screen is covered", func() bool { return w.covers && w.u != nil })
	foot := b.picker.cover.foot
	b.want("the size of what is behind the bar", image.Pt(foot.W, foot.H), bar.Size())
	b.want("how bright it is there", fmt.Sprintf("%.2f", foot.Brightness()), "0.50")
}
