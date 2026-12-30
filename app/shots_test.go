package main

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// screen is a made-up desktop with one window on it.
type screen struct {
	sync.Mutex
	b       *bench
	id      uintptr
	app     string
	at      image.Rectangle
	room    image.Rectangle // the screen that it is on
	fine    int             // how many pixels the screen has for one that the system counts
	dark    bool
	look    func(dark bool, n int) *image.NRGBA // the window as it is the nth time that it is taken, nil while its app hangs
	n       int
	late    [2]int // so many pictures after a swap of the theme the bar of the desktop has the new one, and then the window
	since   int    // the last swap
	swaps   []bool
	when    []time.Time // each of them was
	refuses bool
	asked   int
}

func (b *bench) screen(look func(dark bool, n int) *image.NRGBA) *screen {
	s := &screen{b: b, id: 7, app: "Text Edit", at: image.Rect(1040, 80, 1360, 320), room: allOfIt, fine: 1, look: look}
	b.camera = camera{
		allowed: func() bool { return !s.refuses },
		ask:     func() { s.asked++ },
		front: func(app string) (aim, error) {
			s.Lock()
			defer s.Unlock()
			if !called(s.app, app) {
				return aim{}, noWindow(app)
			}
			return aim{id: s.id, app: s.app, at: s.at}, nil
		},
		take: func(of aim) (*document.Picture, error) {
			s.Lock()
			defer s.Unlock()
			m := (*image.NRGBA)(nil)
			if of.part {
				m = s.desktop(of.at)
			} else {
				m = s.look(s.dark, s.n)
			}
			s.n++
			if m == nil {
				return nil, errHangs
			}
			return pictureOf(m), nil
		},
		room: func(image.Rectangle) image.Rectangle { return s.room },
		dark: func() bool { s.Lock(); defer s.Unlock(); return s.dark },
		setDark: func(on bool) error {
			s.Lock()
			defer s.Unlock()
			s.dark, s.swaps, s.when = on, append(s.swaps, on), append(s.when, time.Now())
			s.since = s.n
			return nil
		},
	}
	return s
}

// allOfIt is where the made-up desktop is, on a second screen.
var allOfIt = image.Rect(1000, 20, 1640, 420)

// desktop is what a part of it shows: a dark picture that is the same in both themes, a bar of
// the system, and the window.
func (s *screen) desktop(at image.Rectangle) *image.NRGBA {
	m := image.NewNRGBA(image.Rectangle{Max: s.room.Size()})
	for y := range m.Rect.Dy() {
		for x := range m.Rect.Dx() {
			m.SetNRGBA(x, y, color.NRGBA{uint8(4 + x/16), uint8(8 + y/12), 40, 255})
		}
	}
	has := func(late int) bool { return s.dark == (len(s.swaps) == 0 || s.n >= s.since+late) } // or the one before
	bar := color.NRGBA{235, 235, 235, 255}
	if has(s.late[0]) {
		bar = color.NRGBA{30, 30, 30, 255}
	}
	draw.Draw(m, image.Rect(0, 0, m.Rect.Dx(), 20), image.NewUniform(bar), image.Point{}, draw.Src)
	if w := s.look(has(s.late[1]), s.n); w != nil {
		draw.Draw(m, s.at.Sub(s.room.Min), w, image.Point{}, draw.Src)
	}
	return larger(cropped(m, at.Sub(s.room.Min)), s.fine)
}

func larger(m *image.NRGBA, k int) *image.NRGBA {
	out := image.NewNRGBA(image.Rectangle{Max: m.Rect.Size().Mul(k)})
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			out.SetNRGBA(x, y, m.NRGBAAt(x/k, y/k))
		}
	}
	return out
}

func cropped(m *image.NRGBA, at image.Rectangle) *image.NRGBA {
	out := image.NewNRGBA(image.Rectangle{Max: at.Size()})
	draw.Draw(out, out.Rect, m, at.Min, draw.Src)
	return out
}

// shot presses a hotkey, and waits for what becomes of it.
func (s *screen) shot(name string) {
	s.b.t.Helper()
	turn := s.b.toast.turn
	go s.b.everywhere(name)()
	s.b.until("something is said about "+name, func() bool { return s.b.toast.turn != turn })
	s.b.run(.1)
}

func (b *bench) modesOf(name string) string {
	out := ""
	for _, im := range b.now.Images {
		if im.Name == name {
			for m, p := range im.Pics {
				if p != nil {
					out += b.now.Modes[m] + " "
				}
			}
		}
	}
	return out
}

func plain(dark bool, _ int) *image.NRGBA { return card(320, 240, 3, dark) }

// The first press makes a file with the picture in it, and the one after the theme was
// swapped puts the other mode beside it.
func TestShotsFindEachOther(t *testing.T) {
	for _, first := range []bool{false, true} {
		b := newBench(t)
		s := b.screen(plain)
		s.dark = first
		s.shot("shoot")
		if b.doc == nil {
			t.Fatal("there is no file")
		}
		is := map[bool]string{false: "light", true: "dark"}
		b.want("the images", b.names(), "text-edit ")
		b.want("their modes", b.modesOf("text-edit"), is[first]+" ")
		b.want("what is said", b.toast.title, "Taken in "+is[first])

		s.dark = !first
		s.shot("shoot")
		b.want("the images", b.names(), "text-edit ")
		b.want("their modes", b.modesOf("text-edit"), "light dark ")
		b.want("what is said", b.toast.title, "Light and dark line up")
		b.want("the mode shown", b.modeName(b.mode), is[!first])

		s.shot("shoot")
		b.want("the images after another press", b.names(), "text-edit ")
		b.want("what is said", b.toast.title, "Nothing has changed")

		// Another window of the same app does not take the place of the first.
		s.look = func(dark bool, _ int) *image.NRGBA { return card(320, 240, 11, dark) }
		s.shot("shoot")
		b.want("the images", b.names(), "text-edit text-edit-2 ")
		b.undo()
		b.undo()
		b.want("the modes after undo", b.modesOf("text-edit"), is[first]+" ")
	}
}

func TestShotSaysWhatElseDiffers(t *testing.T) {
	b, rows, looks := newBench(t), 3, 0
	s := b.screen(func(dark bool, _ int) *image.NRGBA {
		looks++
		m := card(320, 240, rows, dark)
		if dark { // a cursor that was not there before
			draw.Draw(m, image.Rect(250, 100, 252, 118), image.NewUniform(color.NRGBA{230, 235, 244, 255}), image.Point{}, draw.Src)
		}
		return m
	})
	s.shot("shoot")
	s.dark = true
	s.shot("shoot")
	b.want("their modes", b.modesOf("text-edit"), "light dark ")
	b.want("what is said", b.toast.title, "They differ in 1 place")
	b.toast.press()
	b.want("the places ringed", len(b.stage.marks), 1)
	b.want("the ring is where the cursor is", b.stage.marks[0].Overlaps(image.Rect(250, 100, 252, 118)), true)
	b.run(.4)
	b.want("it shows", b.stage.marking.at > .5, true)
	b.shoot("shot-differs")
	b.run(10)
	b.want("it goes", b.stage.marking.at < .01, true)

	// It is there for good, so nobody has to wait for the next pair.
	s.dark, rows = false, 5
	s.shot("shoot")
	s.dark, looks = true, 0
	s.shot("shoot")
	b.want("the modes of the next", b.modesOf("text-edit-2"), "light dark ")
	b.want("what is said", b.toast.title, "They differ in 1 place")
	b.want("the pictures taken for it", looks, 2)
}

// Pictures of a window can differ in nothing but which of its buttons is chosen. A dark one goes
// to the light one with the same button. If there is only one with another, that is told.
func TestShotFindsTheSameButton(t *testing.T) {
	for _, only := range []bool{false, true} {
		b, chosen, since := newBench(t), 0, time.Time{}
		s := b.screen(func(dark bool, _ int) *image.NRGBA {
			m := card(320, 240, 3, dark)
			if dark && since.IsZero() {
				since = time.Now()
			}
			if !dark || time.Since(since)/(300*time.Millisecond)%2 == 1 { // the cursor blinks
				draw.Draw(m, image.Rect(250, 100, 252, 118), image.NewUniform(color.NRGBA{120, 128, 134, 255}), image.Point{}, draw.Src)
			}
			for i := range 2 {
				back := color.NRGBA{222, 224, 228, 255}
				if dark {
					back = color.NRGBA{46, 48, 54, 255}
				}
				if i == chosen {
					back = color.NRGBA{0, 122, 255, 255}
				}
				draw.Draw(m, image.Rect(200, 150, 250, 176).Add(image.Pt(i*60, 0)), image.NewUniform(back), image.Point{}, draw.Src)
			}
			return m
		})
		s.shot("shoot")
		chosen = 1
		if !only {
			s.shot("shoot")
			b.want("the images", b.names(), "text-edit text-edit-2 ")
		}
		s.dark = true
		s.shot("shoot")
		if only {
			b.want("their modes", b.modesOf("text-edit"), "light dark ")
			b.want("what is said", b.toast.title, "They differ in 1 place")
			continue
		}
		b.want("the modes of the one with that button", b.modesOf("text-edit-2"), "light dark ")
		b.want("those of the other", b.modesOf("text-edit"), "light ")
		b.want("what is said", b.toast.title, "Light and dark line up")
	}
}

// An app can have a theme of its own, and only the second picture tells which is which.
func TestShotCorrectsTheFirst(t *testing.T) {
	b := newBench(t)
	grey := func(back, ink uint8) *image.NRGBA {
		m := card(320, 240, 3, false)
		for i := 0; i < len(m.Pix); i += 4 {
			v := back
			if m.Pix[i] == 30 {
				v = ink
			}
			m.Pix[i], m.Pix[i+1], m.Pix[i+2] = v, v, v
		}
		return m
	}
	s := b.screen(func(bool, int) *image.NRGBA { return grey(133, 250) })
	s.dark = true // so the first goes to dark
	s.shot("shoot")
	b.want("the first is", b.modesOf("text-edit"), "dark ")
	first := b.now.Images[0].Pics[1]
	s.look = func(bool, int) *image.NRGBA { return grey(20, 250) }
	s.shot("shoot")
	b.want("their modes", b.modesOf("text-edit"), "light dark ")
	b.want("the first is light after all", b.now.Images[0].Pics[0] == first, true)
}

func TestShotOfWhatHasNoThemes(t *testing.T) {
	b := newBench(t)
	s := b.screen(func(bool, int) *image.NRGBA { return card(320, 240, 3, true) })
	s.shot("shoot")
	b.want("their modes", b.modesOf("text-edit"), "dark ") // whatever the system says
	s.shot("shoot")
	b.want("what is said", b.toast.title, "Nothing has changed")
	s.dark = true
	s.shot("shoot")
	b.want("what is said", b.toast.title, "It looks the same in both")
	b.want("their modes", b.modesOf("text-edit"), "light dark ")
}

func TestShotOfAnotherSize(t *testing.T) {
	b := newBench(t)
	s := b.screen(plain)
	s.shot("shoot")
	s.dark = true
	s.look = func(dark bool, _ int) *image.NRGBA { return card(330, 240, 3, dark) }
	s.shot("shoot")
	b.want("the images", b.names(), "text-edit text-edit-2 ")
	b.want("what is said", b.toast.title, "Not the same size")
}

// A picture of a window that moves waits until it rests.
func TestShotWaits(t *testing.T) {
	b := newBench(t)
	s := b.screen(func(dark bool, n int) *image.NRGBA { return card(320, 240, min(n, 5), dark) })
	s.shot("shoot")
	want := card(320, 240, 5, false)
	b.want("the last of them was taken", b.now.Images[0].Pics[0].Equal(document.NewPicture(320, 240, want.Pix)), true)
}

// One press takes both, and leaves the theme as it was. Of a cursor that blinks, the
// second picture has what the first had.
func TestShootBoth(t *testing.T) {
	b := newBench(t)
	s := b.screen(func(dark bool, n int) *image.NRGBA {
		m := card(320, 240, 3, dark)
		if n/3%2 == 1 {
			draw.Draw(m, image.Rect(250, 100, 252, 118), image.NewUniform(color.NRGBA{120, 128, 134, 255}), image.Point{}, draw.Src)
		}
		return m
	})
	s.dark = true
	s.shot("both")
	b.until("both are there", func() bool { return b.modesOf("text-edit") == "light dark " })
	b.want("the images", b.names(), "text-edit ")
	b.want("what is said", b.toast.title, "Light and dark line up")
	b.want("the theme went", s.swaps, []bool{false, true})
	b.want("the steps to undo", func() string { u, _ := b.steps(); return u }(), "Take Screenshot")
}

// A page can take its parts away when the theme changes, and show them again a moment later:
// at once, bit by bit, or in a window that is smaller until then. It can take its time, and
// have something in it that never rests. The picture is of the end.
func TestShootBothOfWhatComesBack(t *testing.T) {
	for _, how := range []string{"at once", "bit by bit", "smaller", "late", "slowly", "with something that moves", "while something moves"} {
		b, since, start := newBench(t), -1, time.Time{}
		look := func(dark bool, seen float64) *image.NRGBA {
			m, ink := card(640, 480, 3, dark), color.NRGBA{60, 64, 70, 255}
			if dark {
				ink = color.NRGBA{214, 220, 228, 255}
			}
			ink.A = byte(255 * seen)
			for i := range 6 {
				draw.Draw(m, image.Rect(0, 0, 50, 14).Add(image.Pt(420+i%2*150, 20+i/2*100)), image.NewUniform(ink), image.Point{}, draw.Over)
			}
			return m
		}
		s := b.screen(func(dark bool, n int) *image.NRGBA {
			moves := how == "with something that moves"
			dot := func(m *image.NRGBA, x int) *image.NRGBA {
				draw.Draw(m, image.Rect(x, 440, x+9, 449), image.NewUniform(color.NRGBA{120, 128, 134, 255}), image.Point{}, draw.Src)
				return m
			}
			if !dark || moves && since >= 0 && n >= since+6 {
				if m := look(dark, 1); moves {
					return dot(m, 20+n*7%80)
				} else if how == "while something moves" {
					return dot(m, 20)
				} else {
					return m
				}
			}
			if since < 0 {
				since, start = n, time.Now()
			}
			switch n -= since; {
			case how == "while something moves" && n >= 6: // which is where it was only before all is there
				if n == 11 {
					return dot(look(true, .8), 20)
				}
				return dot(look(true, min(1, float64(n-5)/7.5)), 60+n%6*24)
			case how == "late": // it begins shortly before the time is over, and ends after that
				return look(true, max(0, min(1, time.Since(start).Seconds()/.4-3)))
			case how == "slowly":
				return look(true, max(0, min(1, time.Since(start).Seconds()/1.3-.4)))
			case n >= 12:
				return look(true, 1)
			case n < 6 && how == "smaller":
				return card(640, 400, 3, true)
			case n >= 6 && how == "bit by bit":
				return look(true, float64(n-5)/7)
			}
			return look(true, 0)
		})
		s.shot("both")
		b.until("both are there", func() bool { return b.modesOf("text-edit") == "light dark " })
		got, want := b.now.Images[0].Pics[1], look(true, 1)
		b.want("the dark picture has all that comes back "+how, slices.Equal(got.Pix()[:430*640*4], want.Pix[:430*640*4]), true)
		if !strings.HasSuffix(how, "moves") {
			b.want("what is said of what comes back "+how, b.toast.title, "Light and dark line up")
		}
	}
}

// An app can fade from one theme to the other, and stand still on the way for a moment, as everything
// on the desktop changes at once. The picture is of the end, and so is the first one of a clip.
func TestFadeThatStandsStill(t *testing.T) {
	const stands = 220 * time.Millisecond
	bars := func(dark bool, grey uint8) *image.NRGBA { // what is between them changes at once
		m := card(640, 480, 3, dark)
		for _, y := range []int{0, 440} {
			draw.Draw(m, image.Rect(0, y, 640, y+40), image.NewUniform(color.NRGBA{grey, grey, grey, 255}), image.Point{}, draw.Src)
		}
		return m
	}
	end := bars(true, 32)
	begin := func(t *testing.T) (*bench, *screen) {
		b, s := newBench(t), (*screen)(nil)
		s = b.screen(func(dark bool, n int) *image.NRGBA {
			switch {
			case !dark:
				return bars(false, 232)
			case time.Since(s.when[len(s.when)-1]) < stands:
				return bars(true, 132)
			}
			return end
		})
		return b, s
	}
	t.Run("both", func(t *testing.T) {
		b, s := begin(t)
		s.shot("both")
		b.until("both are there", func() bool { return b.modesOf("text-edit") == "light dark " })
		b.want("the dark one is of the end", b.now.Images[0].Pics[1].Equal(pictureOf(end)), true)
	})
	t.Run("a clip", func(t *testing.T) {
		b, _ := begin(t)
		b.record(plan{in: inDark})
		b.until("it records", b.films)
		time.Sleep(200 * time.Millisecond)
		b.endRecording()
		b.told()
		b.want("the images", len(b.now.Images), 1)
		b.want("it is of the end", b.now.Images[0].Pics[len(b.now.Modes)-1].Bare().Equal(pictureOf(end)), true)
	})
}

// Behind everything a soft light can move for ever, so that no two pictures are the same. A
// cursor is waited for all the same.
func TestShootBothBesideSomethingSoft(t *testing.T) {
	b, dawn := newBench(t), 0
	s := b.screen(func(dark bool, n int) *image.NRGBA {
		if dark && dawn == 0 {
			dawn = n
		}
		m := page{dark: dark, cursor: !dark || (n-dawn)%40 >= 32}.look()
		for y := range m.Rect.Dy() {
			for x := range m.Rect.Dx() {
				i := y*m.Stride + x*4
				for c := range 3 {
					m.Pix[i+c] = uint8(max(0, min(255, int(m.Pix[i+c])+(x/8+n*3)%16-8)))
				}
			}
		}
		return m
	})
	s.shot("both")
	b.until("both are there", func() bool { return b.modesOf("text-edit") == "light dark " })
	b.want("what is said", b.toast.title, "Light and dark line up")
}

// What differs in light and in dark for good, however long one waits, is waited for only once.
// The whole desktop has the other theme until then.
func TestShootBothIsQuick(t *testing.T) {
	b, looks, rows := newBench(t), 0, 3
	s := b.screen(func(dark bool, n int) *image.NRGBA {
		m := card(640, 480, rows, dark)
		if dark {
			looks++
			for i := range 6 {
				draw.Draw(m, image.Rect(0, 0, 50, 14).Add(image.Pt(420+i%2*150, 20+i/2*100)), image.NewUniform(color.NRGBA{214, 220, 228, 255}), image.Point{}, draw.Src)
			}
		}
		return m
	})
	s.shot("both")
	b.until("both are there", func() bool { return b.modesOf("text-edit") == "light dark " })
	b.want("what is said", b.toast.title, "They differ in 6 places")
	looks, rows = 0, 5
	s.shot("both")
	b.until("both are there", func() bool { return b.modesOf("text-edit-2") == "light dark " })
	b.want("what is said", b.toast.title, "They differ in 6 places")
	if looks > 9 { // about as many as it takes to have rested
		t.Errorf("the next one was looked at %d times", looks)
	}
}

// The whole desktop has the other theme until the second picture is there. That is not for long
// either if a window has no other theme, or never rests.
func TestShootBothGivesTheThemeBack(t *testing.T) {
	for how, most := range map[string]time.Duration{"it follows": time.Second, "it has no other": 2400 * time.Millisecond,
		"it never rests": 3600 * time.Millisecond, "it rests only for a moment": 3600 * time.Millisecond} {
		b, dusk := newBench(t), -1
		s := b.screen(func(dark bool, n int) *image.NRGBA {
			m, ink := card(640, 480, 3, dark && how != "it has no other"), image.NewUniform(color.NRGBA{214, 220, 228, 255})
			if !dark || how != "it never rests" && how != "it rests only for a moment" {
				return m
			}
			if dusk < 0 {
				dusk = n
			}
			if n -= dusk; how == "it rests only for a moment" && n >= 14 && n < 18 {
				n = 14
			}
			draw.Draw(m, image.Rect(480, 20, 530, 34), ink, image.Point{}, draw.Src) // which light does not have
			// It is faint here, so nothing says where it does not line up.
			if how == "it rests only for a moment" {
				ink = image.NewUniform(color.NRGBA{64, 68, 76, 255})
			}
			draw.Draw(m, image.Rect(0, 0, 90, 60).Add(image.Pt(20+n*37%360, 130+n*53%280)), ink, image.Point{}, draw.Src)
			return m
		})
		s.shot("both")
		b.want("the theme went when "+how, s.swaps, []bool{true, false})
		if away := s.when[1].Sub(s.when[0]); away > most {
			t.Errorf("when %s, the desktop has the other theme for %v", how, away)
		}
	}
}

// Who swaps the theme gets the moment in which the cursor is as it was. In one theme, there is
// nothing to wait for.
func TestShotWaitsForTheCursor(t *testing.T) {
	for _, gone := range []time.Duration{0, 300 * time.Millisecond, 500 * time.Millisecond} {
		b, looks, since := newBench(t), 0, time.Time{}
		look := func(dark, cursor bool) *image.NRGBA {
			m := card(320, 240, 3, dark)
			if cursor {
				draw.Draw(m, image.Rect(250, 100, 252, 118), image.NewUniform(color.NRGBA{120, 128, 134, 255}), image.Point{}, draw.Src)
			}
			return m
		}
		s := b.screen(func(dark bool, n int) *image.NRGBA {
			if looks++; dark && since.IsZero() {
				since = time.Now()
			}
			return look(dark, !dark || gone == 0 || time.Since(since)/gone%2 == 1)
		})
		s.shot("shoot")
		s.dark, looks = true, 0
		s.shot("shoot")
		b.want("the modes", b.modesOf("text-edit"), "light dark ")
		b.want("what is said", b.toast.title, "Light and dark line up")
		b.want("the cursor is there again", b.now.Images[0].Pics[1].Equal(document.NewPicture(320, 240, look(true, true).Pix)), true)
		if gone == 0 && looks > 2 {
			t.Errorf("without a reason it was looked at %d times", looks)
		}
		s.look = func(dark bool, n int) *image.NRGBA { looks++; return card(320, 240, 5, dark) }
		looks = 0
		s.shot("shoot")
		b.want("the images", b.names(), "text-edit text-edit-2 ")
		if looks > 2 {
			t.Errorf("the first of another one was looked at %d times", looks)
		}
	}
}

// The cursor of GTK 4 fades out and in, and rests for no longer than that takes. A scroll bar
// that was needed a moment ago fades away meanwhile, and is waited for. One that stays is told,
// and the cursor is there all the same.
func TestShotWaitsBesideAScrollBar(t *testing.T) {
	for _, wide := range []int{320, 326, 331} { // the bar is in one square, or in two
		for stays, said := range map[float64]string{0: "Light and dark line up", 1: "They differ in 1 place"} {
			b, start := newBench(t), time.Time{}
			look := func(dark bool, cursor, bar float64) *image.NRGBA {
				m, paper := card(wide, 240, 3, dark), color.NRGBA{250, 250, 250, 255}
				if dark {
					paper = color.NRGBA{24, 27, 32, 255}
				}
				ink := func(at image.Rectangle, v uint8, seen float64) {
					draw.Draw(m, at, image.NewUniform(color.NRGBA{v, v, v, byte(255 * seen)}), image.Point{}, draw.Over)
				}
				draw.Draw(m, image.Rect(200, 0, wide, 240), image.NewUniform(paper), image.Point{}, draw.Src)
				ink(image.Rect(wide-1, 0, wide, 240), 128, .2)
				ink(image.Rect(250, 100, 251, 118), 128, cursor)
				ink(image.Rect(wide-8, 0, wide-4, 240), 128, .9*bar)
				return m
			}
			s := b.screen(func(dark bool, _ int) *image.NRGBA {
				if !dark {
					return look(false, 1, 0)
				}
				if start.IsZero() {
					start = time.Now()
				}
				since := time.Since(start).Seconds()
				phase := math.Mod(since/.3+2, 4) // gone at first
				return look(true, max(0, min(1, 2-phase), phase-3), max(stays, min(1, 1.6-since)))
			})
			s.shot("shoot")
			s.dark = true
			s.shot("shoot")
			b.want("what is said", b.toast.title, said)
			got, want := b.now.Images[0].Pics[1], look(true, 1, stays)
			at := []image.Rectangle{image.Rect(200, 0, wide, 240)}
			b.want("the cursor is there, and the bar as it stays", rests(got, document.NewPicture(wide, 240, want.Pix), at), true)
		}
	}
}

// What does not line up counts before anything else. These are the numbers of a real editor: in
// the first its scroll bar shows, and in the second that has gone, but so has the cursor.
func TestNearer(t *testing.T) {
	bar := document.Likeness{Drawn: 210, Turned: 163, Odd: 2}
	cursor := document.Likeness{Drawn: 164, Unlike: 2, Turned: 161, Odd: 2, Places: []image.Rectangle{image.Rect(6, 186, 30, 222)}}
	if !cursor.Closer(bar) || nearer(cursor, bar) || !nearer(bar, cursor) {
		t.Error("the cursor counts for less than the scroll bar")
	}
	if gone := (document.Likeness{Drawn: 164, Turned: 163, Odd: 2}); !nearer(gone, bar) || nearer(bar, gone) {
		t.Error("without both it is not better")
	}
}

// Someone who is quick may be on another page while a cursor is waited for. The picture is of
// the page that the keys were pressed on, though the other one would go better with the one in
// light. Keys that are pressed meanwhile are for that one, and they do not wait.
func TestShotIsOfItsMoment(t *testing.T) {
	for _, quick := range []bool{false, true} {
		b, page, looks, there := newBench(t), 0, 0, make(chan bool)
		look := func(dark bool, page int) *image.NRGBA {
			m := card(320, 240, 3, dark)
			draw.Draw(m, image.Rect(200, 150, 250, 176).Add(image.Pt(page*60, 0)), image.NewUniform(color.NRGBA{0, 122, 255, 255}), image.Point{}, draw.Src)
			return m
		}
		s := b.screen(func(dark bool, _ int) *image.NRGBA {
			if dark {
				if looks, page = looks+1, 1; looks > 4 { // two are enough to see that it rests
					page = 0
				}
				if looks == 5 {
					close(there)
				}
			}
			return look(dark, page)
		})
		s.shot("shoot")
		s.dark = true
		start := time.Now()
		if quick {
			go func() {
				<-there
				b.everywhere("shoot")()
			}()
		}
		s.shot("shoot")
		b.want("the modes", b.modesOf("text-edit"), "light dark ")
		if !quick {
			b.want("the picture is of its moment", b.now.Images[0].Pics[1].Equal(document.NewPicture(320, 240, look(true, 1).Pix)), true)
			b.want("what is said", b.toast.title, "They differ in 1 place")
		} else {
			b.until("the next one is there", func() bool { return b.modesOf("text-edit-2") == "dark " })
			if since := time.Since(start); since > restless {
				t.Errorf("that took %v", since)
			}
			b.want("the next one is where it belongs", b.now.Images[0].Pics[1].Equal(document.NewPicture(320, 240, look(true, 0).Pix)), true)
			b.want("and the one before is not lost", b.now.Images[1].Pics[1].Equal(document.NewPicture(320, 240, look(true, 1).Pix)), true)
			b.want("what is said", b.toast.text, "The dark one from before is in “text-edit-2” now.")
		}
	}
}

// The cursor of a terminal is a block, and here something beside it is in the dark only, so that
// the place never goes, but gets smaller. The better picture counts once the window is as it was
// again, and not if it stays as it is then: someone may have typed something.
func TestShotWaitsForABlock(t *testing.T) {
	for _, blinks := range []bool{true, false} {
		b, looks := newBench(t), 0
		look := func(dark, cursor bool) *image.NRGBA {
			m, ink := card(320, 240, 3, dark), image.NewUniform(color.NRGBA{120, 128, 134, 255})
			if cursor {
				draw.Draw(m, image.Rect(250, 100, 266, 126), ink, image.Point{}, draw.Src)
			}
			if dark {
				draw.Draw(m, image.Rect(270, 100, 290, 126), ink, image.Point{}, draw.Src)
			}
			return m
		}
		s := b.screen(func(dark bool, _ int) *image.NRGBA {
			looks++
			return look(dark, !dark || looks > 6 && (!blinks || looks/6%2 == 1))
		})
		s.shot("shoot")
		s.dark, looks = true, 0
		s.shot("shoot")
		b.want("what is said", b.toast.title, "They differ in 1 place")
		b.want("the cursor is there", b.now.Images[0].Pics[1].Equal(document.NewPicture(320, 240, look(true, blinks).Pix)), true)
	}
}

// While a cursor is waited for, something else can change with it and come back. The picture is
// not of that.
func TestShotIsOfOneMoment(t *testing.T) {
	b, looks := newBench(t), 0
	look := func(dark, cursor bool) *image.NRGBA {
		m, grey := card(320, 240, 3, dark), color.NRGBA{200, 200, 200, 255}
		if dark {
			grey = color.NRGBA{60, 60, 60, 255}
		}
		if cursor {
			draw.Draw(m, image.Rect(250, 100, 252, 118), image.NewUniform(color.NRGBA{120, 128, 134, 255}), image.Point{}, draw.Src)
		} else if dark {
			grey = color.NRGBA{66, 66, 66, 255}
		}
		draw.Draw(m, image.Rect(200, 20, 260, 44), image.NewUniform(grey), image.Point{}, draw.Src)
		return m
	}
	s := b.screen(func(dark bool, _ int) *image.NRGBA {
		looks++
		return look(dark, dark && looks/5%2 == 0)
	})
	s.shot("shoot")
	s.dark, looks = true, 0
	s.shot("shoot")
	b.want("what is said", b.toast.title, "They differ in 1 place")
	b.want("the picture is of its moment", b.now.Images[0].Pics[1].Equal(document.NewPicture(320, 240, look(true, true).Pix)), true)
	if looks < 12 {
		t.Errorf("it was looked at only %d times", looks)
	}
}

// A cursor that stood still was the one thing wrong. Whoever takes that page again after it
// began to blink gets the right moment, though it is there at first as it was before. That is
// also so for both at once.
func TestShotAgainWaits(t *testing.T) {
	for _, how := range []string{"shoot", "both"} {
		b, looks, blinks := newBench(t), 0, false
		s := b.screen(func(dark bool, _ int) *image.NRGBA {
			looks++
			return page{dark: dark, cursor: dark && (!blinks || looks%16 < 8)}.look()
		})
		take := func() {
			if s.dark, looks = false, 0; how == "shoot" {
				if b.doc == nil {
					s.shot(how)
				}
				s.dark, looks = true, 0
			}
			s.shot(how)
		}
		take()
		b.want("what is said of the first with "+how, b.toast.title, "They differ in 1 place")
		take()
		b.want("what is said of the same again with "+how, b.toast.text, "They still differ in 1 place.")
		blinks = true
		take()
		b.want("what is said of the last with "+how, b.toast.title, "Light and dark line up")
		b.want("the images with "+how, b.names(), "text-edit ")
	}
}

// Something was not as it should be, and is taken again. The better one replaces the one before,
// also if that is the first of the two. The same mistake once more goes nowhere else.
func TestShotAgain(t *testing.T) {
	for _, first := range []bool{false, true} {
		b, cursor, page := newBench(t), true, 0
		look := func(dark, cursor bool, page int) *image.NRGBA {
			m := card(320, 240, 3, dark)
			if cursor {
				draw.Draw(m, image.Rect(250, 100, 252, 118), image.NewUniform(color.NRGBA{120, 128, 134, 255}), image.Point{}, draw.Src)
			}
			draw.Draw(m, image.Rect(200, 150, 250, 176).Add(image.Pt(page*60, 0)), image.NewUniform(color.NRGBA{0, 122, 255, 255}), image.Point{}, draw.Src)
			return m
		}
		s := b.screen(func(dark bool, _ int) *image.NRGBA { return look(dark, cursor, page) })
		s.shot("shoot")
		page = 1
		s.shot("shoot") // which has no other mode yet, and could take what is not its own
		page = 0
		s.dark, cursor = true, false
		s.shot("shoot")
		b.want("the modes", b.modesOf("text-edit"), "light dark ")
		b.want("what is said", b.toast.title, "They differ in 1 place")
		s.shot("shoot")
		b.want("what is said about the same once more", b.toast.title+": "+b.toast.text, "Nothing has changed: They still differ in 1 place.")
		at := 1
		if cursor = true; first { // the cursor of the first one was the one too many
			s.dark, cursor, at = false, false, 0
		}
		s.shot("shoot")
		b.want("the images", b.names(), "text-edit text-edit-2 ")
		b.want("the modes of the other page", b.modesOf("text-edit-2"), "light ")
		b.want("the better one is there", b.now.Images[0].Pics[at].Equal(document.NewPicture(320, 240, look(!first, cursor, 0).Pix)), true)
		b.want("what is said", b.toast.title, "Light and dark line up")
		b.want("and more", b.toast.text, "This one replaces the "+b.now.Modes[at]+" one from before.")
		b.shoot("shot-again")
		b.toast.press()
		b.run(.2)
		b.want("the images with both", b.names(), "text-edit text-edit-2 text-edit-3 ")
		b.want("the modes of the one from before", b.modesOf("text-edit-3"), "light dark ")
		b.keeps(make([]shot, 1), map[string]*document.Picture{b.now.Modes[at]: b.now.Images[2].Pics[at]})()
		b.want("the images if it is there already", b.names(), "text-edit text-edit-2 text-edit-3 ")
		b.want("the one from before", b.now.Images[2].Pics[at].Equal(document.NewPicture(320, 240, look(!first, !cursor, 0).Pix)), true)

		// One with something else is a new image, and not that of another page.
		s.dark, cursor = true, true
		s.look = func(dark bool, _ int) *image.NRGBA {
			m := look(dark, true, 0)
			draw.Draw(m, image.Rect(20, 200, 60, 230), image.NewUniform(color.NRGBA{120, 128, 134, 255}), image.Point{}, draw.Src)
			return m
		}
		s.shot("shoot")
		b.want("the modes of the other page", b.modesOf("text-edit-2"), "light ")
		b.want("the modes of the new one", b.modesOf("text-edit-4"), "dark ")
		b.want("what is said", b.toast.text, "Take it again in Light, and it has both.")
	}
}

// Another tab can be nothing but another colour. Its picture is not gone when the one that
// belongs there comes.
func TestShotKeepsAnotherTab(t *testing.T) {
	b, tab := newBench(t), 0
	s := b.screen(func(dark bool, _ int) *image.NRGBA {
		m := card(320, 240, 3, dark)
		grey, blue := color.NRGBA{200, 200, 200, 255}, color.NRGBA{150, 215, 255, 255} // as bright
		if dark {
			grey, blue = color.NRGBA{60, 60, 60, 255}, color.NRGBA{20, 70, 115, 255}
		}
		for i := range 2 {
			c := grey
			if i == tab {
				c = blue
			}
			draw.Draw(m, image.Rect(200, 100, 248, 136).Add(image.Pt(i*60, 0)), image.NewUniform(c), image.Point{}, draw.Src)
		}
		return m
	})
	s.shot("shoot")
	s.dark, tab = true, 1
	s.shot("shoot")
	b.want("the modes", b.modesOf("text-edit"), "light dark ")
	b.want("that they differ", strings.HasPrefix(b.toast.title, "They differ in "), true)
	tab = 0
	s.shot("shoot")
	b.want("the images", b.names(), "text-edit text-edit-2 ")
	b.want("what is said", b.toast.text, "The dark one from before is in “text-edit-2” now.")
}

// In the dark, pages can be taken in any order, and also one that is not there in light yet.
func TestShotsInAnyOrder(t *testing.T) {
	b, page := newBench(t), 0
	s := b.screen(func(dark bool, _ int) *image.NRGBA {
		m := card(320, 240, 3, dark)
		draw.Draw(m, image.Rect(200, 20, 250, 46).Add(image.Pt(0, page*50)), image.NewUniform(color.NRGBA{0, 122, 255, 255}), image.Point{}, draw.Src)
		return m
	})
	take := func(dark bool, pages ...int) {
		for _, page = range pages {
			s.dark = dark
			s.shot("shoot")
		}
	}
	take(false, 0, 1)
	take(true, 3, 2, 1, 0)
	b.want("what is next for the last two", b.toast.title, "Light and dark line up")
	take(false, 3, 2)
	take(true, 4) // the others are all there, so this is a new one like any
	b.want("what is said of a new page", b.toast.text, "Take it again in Light, and it has both.")
	b.undo()
	b.want("the images", len(b.now.Images), 4)
	for _, im := range b.now.Images {
		if light, dark := im.Pics[0], im.Pics[1]; light == nil || dark == nil || len(document.Alike(light, dark).Places) > 0 {
			t.Errorf("%s does not line up", im.Name)
		}
	}
}

// An app can hang just when the theme is swapped. The desktop gets its own one back, and the
// picture that was taken before stays.
func TestShotOfAnAppThatHangs(t *testing.T) {
	b := newBench(t)
	s := b.screen(func(dark bool, _ int) *image.NRGBA {
		if dark {
			return nil
		}
		return card(320, 240, 3, false)
	})
	s.shot("both")
	b.want("the images", b.modesOf("text-edit"), "light ")
	b.want("the theme is swapped back", s.swaps, "[true false]")
	b.want("what is said", b.toast.title+": "+b.toast.text, "No picture was taken: The app does not answer.")
}

func TestShotIsRefused(t *testing.T) {
	b := newBench(t)
	s := b.screen(plain)
	s.refuses = true
	s.shot("shoot")
	b.want("there is a file", b.doc != nil, false)
	b.want("the button", b.toast.button, "Allow…")
	b.toast.press()
	b.want("the system asks", s.asked, 1)
	s.refuses = false
	b.camera.front = func(string) (aim, error) { return aim{}, errors.New("there is no window to take a picture of") }
	s.shot("shoot")
	b.want("what is said", b.toast.text, "There is no window to take a picture of.")
}

// A file whose modes are not light and dark takes a shot in the mode that shows.
func TestShotInOtherModes(t *testing.T) {
	b := newBench(t)
	b.openPath(madeFile(t, []string{"plain", "sepia"}, "one"))
	s := b.screen(plain)
	b.chooseMode(1)
	s.shot("shoot")
	b.want("their modes", b.modesOf("text-edit"), "sepia ")
	s.look = func(dark bool, _ int) *image.NRGBA { return page{dark: dark, cursor: true}.look() }
	s.dark, s.n = true, 0
	s.shot("shoot")
	b.want("the modes of the next", b.modesOf("text-edit-2"), "sepia ")
	if s.n > 2 { // it is the other mode of nothing, so there is nothing to wait for
		t.Errorf("the next one was looked at %d times", s.n)
	}
}

// Hotkeys

type keyboard struct {
	taken map[string]bool // by other apps
	bound map[string]func()
	asked int // how often for any
}

func (b *bench) keyboard(taken ...string) *keyboard {
	k := &keyboard{taken: map[string]bool{}, bound: map[string]func(){}}
	for _, keys := range taken {
		k.taken[keys] = true
	}
	b.keys.bind = func(keys string, press func()) error {
		if k.asked++; k.taken[keys] || k.bound[keys] != nil {
			return errors.New("taken")
		}
		k.bound[keys] = press
		return nil
	}
	b.keys.release = func(keys string) { delete(k.bound, keys) }
	return k
}

func (k *keyboard) press(b *bench, keys string) {
	if fn := k.bound[keys]; fn != nil {
		go fn()
	}
	b.run(.05)
}

// more are the keys of someone who wants the direct commands as well.
func more() settings {
	return settings{Hotkeys: map[string]string{"both": "CmdOrCtrl+Shift+1", "record": "CmdOrCtrl+Shift+9"}}
}

func TestHotkeys(t *testing.T) {
	b := newBenchOf(t, more())
	s := b.screen(plain)
	k := b.keyboard("CmdOrCtrl+Shift+1")
	k.press(b, "CmdOrCtrl+Shift+2") // too early, and nothing
	b.keys.start()
	b.run(.6)
	b.want("those that work", len(k.bound), 2)
	b.want("the first page says", b.keys.hint.Get(), "Press "+human("CmdOrCtrl+Shift+2")+" in any app to capture its window.")
	b.click("notice-close")
	b.run(.5)
	b.shoot("first-page")
	b.keys.tellRefused()
	b.run(.6)
	b.want("the notice is about", b.noted.text.Get(), "Another app has "+human("CmdOrCtrl+Shift+1")+", so “Take Light and Dark” needs other keys")
	b.click("notice-do")
	b.run(.6)
	b.want("the dialog is open", b.keys.open.Get(), true)
	b.want("and says", b.keys.wrong.Get(), "Another app has "+human("CmdOrCtrl+Shift+1")+".")
	b.want("the others work meanwhile", len(k.bound), 2)
	b.shoot("hotkeys")
	cmd := ui.Modifiers{Control: !mac, Meta: mac}
	b.click("keys-both")
	b.want("all are free to be pressed", len(k.bound), 0)
	b.keys.leave() // for another window
	b.want("the others work there", len(k.bound), 2)
	b.click("keys-both")
	b.want("all are free to be pressed", len(k.bound), 0)
	b.tap(ui.KeyA) // would be gone from every other app
	b.want("still waiting", b.keys.waiting, "both")
	b.tap(ui.Key2, ui.Modifiers{Control: !mac, Meta: mac, Shift: true})
	b.want("what is wrong", b.keys.wrong.Get(), "“Capture…” has those keys.")
	cmd.Alt = true
	b.tap(ui.KeyB, cmd)
	b.want("not waiting", b.keys.waiting, "")
	b.want("the keys", b.keysFor("both"), "CmdOrCtrl+Alt+B")
	b.want("they work with the dialog still open", k.bound["CmdOrCtrl+Alt+B"] != nil && len(k.bound) == 3, true)
	b.want("nothing is wrong", b.keys.wrong.Get(), "")

	// Another app can take one while all are free to be pressed.
	b.click("keys-both")
	k.taken["CmdOrCtrl+Shift+9"] = true
	b.tap(ui.KeyEscape)
	b.run(.6)
	b.want("the dialog is open", b.keys.open.Get(), false)
	b.want("the notice is about", b.noted.text.Get(), "Another app has "+human("CmdOrCtrl+Shift+9")+", so “Record a Clip” needs other keys")
	b.studio.run("hotkeys")
	b.run(.4)
	b.want("the dialog says so", b.keys.wrong.Get(), "Another app has "+human("CmdOrCtrl+Shift+9")+".")
	b.click("keys-both")
	b.tap(ui.KeyB, cmd)
	b.want("it still says so", b.keys.wrong.Get(), "Another app has "+human("CmdOrCtrl+Shift+9")+".")
	b.click("keys-done")
	b.run(.4)
	delete(k.taken, "CmdOrCtrl+Shift+9")
	b.studio.run("hotkeys")
	b.run(.4)
	b.want("but not once it is free again", b.keys.wrong.Get(), "")
	b.want("those that work", len(k.bound), 3)
	b.click("keys-off-capture")
	b.want("no keys", b.keysFor("capture"), "")
	b.want("nor does anything have them", k.bound["CmdOrCtrl+Shift+2"] == nil, true)
	b.tap(ui.KeyEscape)
	b.run(.3)
	b.want("the first page says", b.keys.hint.Get(), "")
	b.want("the dialog is closed", b.keys.open.Get(), false)
	if k.bound["CmdOrCtrl+Alt+B"] == nil || len(k.bound) != 2 {
		t.Errorf("bound: %v", k.bound)
	}
	k.press(b, "CmdOrCtrl+Alt+B")
	b.until("both were taken", func() bool { return b.modesOf("text-edit") == "light dark " })
	b.want("the theme went", len(s.swaps), 2)
}

// Keys that another app has are no trouble any more once they are turned off here.
func TestRefusedHotkeyTurnedOff(t *testing.T) {
	b := newBenchOf(t, more())
	b.screen(plain)
	k := b.keyboard("CmdOrCtrl+Shift+1", "CmdOrCtrl+Shift+9")
	b.keys.start()
	b.run(.6)
	b.studio.run("hotkeys")
	b.run(.4)
	b.want("what is wrong", b.keys.wrong.Get(), "Another app has "+human("CmdOrCtrl+Shift+1")+".")
	b.click("keys-off-both")
	b.want("what is still wrong", b.keys.wrong.Get(), "Another app has "+human("CmdOrCtrl+Shift+9")+".")
	b.click("keys-off-record")
	b.want("nothing is wrong", b.keys.wrong.Get(), "")
	b.want("those that work", len(k.bound), 1)
}

// Under Wayland the desktop has the say, and an app can ask for its hotkeys only once.
func TestHotkeysOfTheDesktop(t *testing.T) {
	b := newBenchOf(t, more())
	b.screen(plain)
	k := b.keyboard()
	b.keys.fixed = true
	b.keys.start()
	b.want("the keys asked for", k.asked, 3)
	b.studio.run("hotkeys")
	b.run(.4)
	b.want("the dialog is open", b.keys.open.Get(), false)
	b.want("what is said", b.noted.text.Get(), "Your desktop keeps the hotkeys. Change them in its settings.")
	b.keys.leave()
	b.want("the keys asked for", k.asked, 3)
	b.want("those that work", len(k.bound), 3)
}

// X11 repeats a hotkey for as long as it is held down, also one that was chosen just now. It
// counts when it is let go, or at once if there is a film to end.
func TestHeldHotkey(t *testing.T) {
	var n atomic.Int32
	var film atomic.Bool
	up := make(chan struct{})
	press := once(func() { n.Add(1) }, func() { <-up }, film.Load)
	hold := func(what string, want int32) {
		t.Helper()
		for range 9 {
			go press()
			time.Sleep(3 * time.Millisecond)
		}
		if n.Load() != want {
			t.Errorf("%s: it counts %d times, want %d", what, n.Load(), want)
		}
	}
	letGo := func(want int32) {
		t.Helper()
		up <- struct{}{}
		for end := time.Now().Add(5 * time.Second); n.Load() != want; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("let go, it counts %d times, want %d", n.Load(), want)
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	hold("held since it was chosen", 0)
	letGo(0)
	for i := range int32(3) {
		hold("held", i)
		letGo(i + 1)
	}
	film.Store(true)
	hold("held to end a film", 4)
	letGo(4)
}

func TestHuman(t *testing.T) {
	want := map[string]string{"": "None", "CmdOrCtrl+Shift+2": "Ctrl+Shift+2", "Alt+F5": "Alt+F5"}
	if mac {
		want = map[string]string{"": "None", "CmdOrCtrl+Shift+2": "⇧⌘2", "CmdOrCtrl+Ctrl+Alt+Shift+K": "⌃⌥⇧⌘K", "F5": "F5"}
	}
	for keys, s := range want {
		if got := human(keys); got != s {
			t.Errorf("%s: %s, want %s", keys, got, s)
		}
	}
	for keys := range want {
		if keys == "" {
			continue
		}
		k, m := pressed(keys)
		if back, ok := combination(k, m); !ok || back != keys {
			t.Errorf("%s comes back as %s", keys, back)
		}
	}
}

// FluidUI stops doing what is posted to a window that is put away. It is done all the same.
func TestPostedWithoutFrames(t *testing.T) {
	b := newBench(t)
	aside := make(chan func(), 9)
	b.aside = func(fn func()) { aside <- fn }
	b.run(.1)
	order := ""
	b.post(func() { order += "1"; b.post(func() { order += "3" }) })
	b.post(func() { order += "2" })
	for _, want := range []string{"12", "123"} {
		start := time.Now()
		select {
		case fn := <-aside:
			fn()
		case <-time.After(5 * time.Second):
			t.Fatal("it is never done")
		}
		b.want("what was done", order, want)
		if since := time.Since(start); since < patience/2 {
			t.Errorf("it did not wait for a frame, but %v", since)
		}
	}
	// With frames, they are what does it.
	b.post(func() { order += "4" })
	b.run(.05)
	b.want("what was done in a frame", order, "1234")
	time.Sleep(3 * patience)
	b.want("that was not done again", len(aside), 0)
}

// Started in the tray, there may be no window for days, and on Linux no view either. The
// hotkeys work all the same, and nothing that was taken is lost by quitting.
func TestBeforeTheWindow(t *testing.T) {
	s := newStudio(nil, settings{})
	b := &bench{studio: s, t: t}
	b.screen(plain)
	aside, came := make(chan func(), 9), 0
	s.aside, s.front = func(fn func()) { aside <- fn }, func() { came++ }
	b.want("that it may quit with nothing in it", s.askToQuit(), true)
	s.everywhere("shoot")()
	time.Sleep(2 * patience)
	b.want("what is done before the app runs", len(aside), 0)
	s.comeBack() // for a file that is opened as early as this
	b.want("that the window can come", came, 0)
	s.goOn()
	b.want("that it comes then", came, 1)
	(<-aside)()
	b.want("the images", b.names(), "text-edit ")
	b.want("that it may quit with a picture that is not saved", s.askToQuit(), false)
	b.want("that the window comes for the question", came, 2)
	(<-aside)()
	b.want("the question", s.unsaved.open.Get(), true)
}

// The bar is there at once when it is chosen in the menu of the tray, and what it is for waits
// until that menu has gone. A recording ends where that is chosen.
func TestFromTheTray(t *testing.T) {
	b := newBenchOf(t, settings{Capture: choice{How: "clip", Theme: "light"}})
	s := b.screen(func(dark bool, n int) *image.NRGBA { return walking(320, 240, n/3, dark) })
	looks := func() int { s.Lock(); defer s.Unlock(); return s.n }
	b.fromTray("capture")(nil)
	b.until("the bar is there", func() bool { return b.picker.is == pickWhat })
	b.fromTray("capture")(nil)
	b.run(menuGoes.Seconds() / 2)
	b.want("the pictures while the menu closes", looks(), 0)
	b.until("it records", b.recording)
	s.taken(5)
	n := looks()
	b.fromTray("capture")(nil)
	b.until("the recording is over", func() bool { return !b.recording() })
	if n = looks() - n; n > 4 { // a second has 25
		t.Errorf("%d more pictures were taken after the end", n)
	}
}

func TestTrayMenu(t *testing.T) {
	b := newBench(t)
	b.screen(plain)
	b.keyboard()
	labels := ""
	for _, it := range b.tray.menu() {
		if it.Label != "" && !it.Disabled {
			labels += it.Label + ", "
		}
	}
	b.want("the menu", labels, "Capture…, Open PAIR Studio, Hotkeys…, Agents…, Check for Updates…, Quit PAIR Studio, ")
}

// While its window is away nobody sees how large the file is, so shots do not have it packed.
// Saving does, and the window's return.
func TestUnseen(t *testing.T) {
	b := newBench(t)
	page := 1
	s := b.screen(func(dark bool, _ int) *image.NRGBA { return card(320, 240, page, dark) })
	for page = range 4 {
		s.shot("both")
	}
	b.packed()
	b.run(1)
	b.leaves()
	if n := len(b.pictures.kept); n > 2 {
		t.Errorf("%d pictures are still there to be drawn", n)
	}
	for page = range 6 {
		s.shot("both")
	}
	b.run(1)
	b.want("the images", len(b.now.Images), 6)
	if b.packer.done.State == b.now || b.packer.active > 0 {
		t.Error("the file is packed for nobody")
	}
	path := filepath.Join(t.TempDir(), "a.pair")
	b.asks(asker{save: func(string, string, string, string) (string, error) { return path, nil }})
	b.studio.run("save")
	b.until("it is saved", func() bool { return !b.doc.Dirty() })
	page = 9
	s.shot("both")
	b.run(1)
	b.want("the images in the file that is known", len(b.packer.done.State.Images), 6)
	b.returns()
	b.packed()
	b.want("the images once the window is back", len(b.packer.done.State.Images), 7)
}
