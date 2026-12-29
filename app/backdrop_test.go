package main

import (
	"errors"
	"image"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
)

// grey is a picture of one colour, so bright.
func grey(light float64) *document.Picture {
	m := image.NewNRGBA(image.Rect(0, 0, 40, 10))
	for i := range m.Pix {
		if m.Pix[i] = uint8(light*255 + .5); i%4 == 3 {
			m.Pix[i] = 255
		}
	}
	return pictureOf(m)
}

// Glass has the theme of the system, but light glass is not to lie on something dark, nor dark glass
// on something light. In between it stays as it is.
func TestGlassTheme(t *testing.T) {
	for _, c := range []struct {
		system bool
		light  []float64
		night  []bool
	}{
		{false, []float64{1, .5, .38, .3, .38, .42, .33}, []bool{false, false, false, true, true, false, false}},
		{true, []float64{0, .5, .62, .7, .62, .58, .67}, []bool{true, true, true, false, false, true, true}},
	} {
		var turned []bool
		d := &backdrop{system: c.system, night: c.system, clear: soft(0)}
		d.turn = func(night bool) { turned = append(turned, night) }
		d.heeds(!c.system)
		if d.night == c.system {
			t.Errorf("dark system %v: the bar does not turn with the system while nobody knows what is behind it", c.system)
		}
		d.heeds(c.system)
		turned = nil
		was, turns := c.system, 0
		for i, light := range c.light {
			d.show(grey(light))
			if d.night != c.night[i] {
				t.Errorf("dark system %v: over %.2f the glass is dark %v", c.system, light, d.night)
			}
			if d.night != was {
				was = d.night
				turns++
			}
		}
		if len(turned) != turns || turns != 2 {
			t.Errorf("dark system %v: the window heard of %v", c.system, turned)
		}
	}
}

// The bar is glass from the start if the picture is there by then. Otherwise it turns into it.
func TestGlassComes(t *testing.T) {
	for _, late := range []bool{false, true} {
		drawn := 0
		d := &backdrop{clear: soft(0), seen: late, draw: func() { drawn++ }}
		d.show(grey(.9))
		want := 1.
		if late {
			want = 0
		}
		if d.clear.at != want || d.clear.to != 1 || drawn != 1 {
			t.Errorf("late %v: clear is %v on its way to %v, painted %d times", late, d.clear.at, d.clear.to, drawn)
		}
		for range 120 {
			d.clear.step(1./60, false)
		}
		if d.clear.at != 1 {
			t.Errorf("late %v: clear is %v after two seconds", late, d.clear.at)
		}
		first := d.frame.Sequence
		if d.show(grey(.8)); d.frame.Sequence == first {
			t.Error("the next picture has the number of the one before, and would not be drawn")
		}
	}
}

// looker is a camera for the glass.
type looker struct {
	sync.Mutex
	pic   *document.Picture // nil for an error
	at    []image.Rectangle
	when  []time.Time
	shown []*document.Picture
	there atomic.Int32
}

func (l *looker) take(of aim) (*document.Picture, error) {
	l.Lock()
	defer l.Unlock()
	if !of.part {
		return nil, errors.New("not a part of the screen")
	}
	if l.at, l.when = append(l.at, of.at), append(l.when, time.Now()); l.pic == nil {
		return nil, errors.New("there is nothing to see")
	}
	return pictureOf(l.pic.Show()), nil // another one each time
}

func (l *looker) shows(p *document.Picture) {
	l.Lock()
	defer l.Unlock()
	l.pic = p
}

// looks is how often it looked, and how many pictures were shown.
func (l *looker) looks() (taken, shown int) {
	l.Lock()
	defer l.Unlock()
	return len(l.at), len(l.shown)
}

func (l *looker) watch(s *studio, at image.Rectangle) (stop func()) {
	gone, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		s.watches(at, gone, func() { l.there.Add(1) }, func(p *document.Picture) {
			l.Lock()
			defer l.Unlock()
			l.shown = append(l.shown, p)
		})
	}()
	return func() { close(gone); <-ended }
}

func TestGlassWatches(t *testing.T) {
	b, l, at := newBench(t), &looker{}, image.Rect(100, 700, 974, 778)
	b.studio.glimpse = camera{take: l.take}
	stop := l.watch(b.studio, at)
	b.until("the bar need not wait for a picture that doesn't come", func() bool { return l.there.Load() > 0 })
	l.shows(grey(.5))
	b.until("the first picture is shown", func() bool { _, n := l.looks(); return n == 1 })
	before, _ := l.looks()
	time.Sleep(1500 * time.Millisecond)
	after, shown := l.looks()
	if n := after - before; n < 3 || n > 12 {
		t.Errorf("it looked %d times in 1.5 seconds in which nothing changed", n)
	}
	b.want("pictures shown while nothing changes", shown, 1)
	l.shows(grey(.7))
	b.until("the other picture is shown", func() bool { _, n := l.looks(); return n == 2 })

	b.studio.recorder.doing.Store(filming)
	time.Sleep(400 * time.Millisecond) // the last wait that began before
	before, _ = l.looks()
	time.Sleep(1300 * time.Millisecond)
	if after, _ = l.looks(); after-before > 3 {
		t.Errorf("it looked %d times in 1.3 seconds of a recording", after-before)
	}
	b.studio.recorder.doing.Store(0)
	stop()
	before, _ = l.looks()
	time.Sleep(400 * time.Millisecond)
	after, _ = l.looks()
	b.want("looks once the bar is gone", after-before, 0)
	for _, r := range l.at {
		if r != at {
			t.Fatalf("it looked at %v, and the bar is at %v", r, at)
		}
	}
}

// Where the bar can't be left out of a picture of the screen, there is one from before it was there.
func TestGlassOnce(t *testing.T) {
	b, l := newBench(t), &looker{pic: grey(.5)}
	b.studio.glimpse = camera{take: l.take, asSeen: func(image.Rectangle) (*document.Picture, error) { return nil, errors.New("not this") }}
	stop := l.watch(b.studio, image.Rect(0, 0, 40, 10))
	time.Sleep(300 * time.Millisecond)
	stop()
	taken, shown := l.looks()
	b.want("looks", taken, 1)
	b.want("pictures", shown, 1)
	if l.there.Load() == 0 {
		t.Error("the bar waits for ever")
	}
}

// While an area is chosen, the bar lies on the dimmed screen, or on what is in the area.
func TestGlassInArea(t *testing.T) {
	b := newBench(t)
	h := &cover{region: region{room: image.Rect(0, 0, 1000, 600), at: image.Rect(100, 100, 300, 200)}, bar: image.Rect(200, 500, 800, 560), foot: grey(.9), behind: b.studio.newBackdrop(true)}
	h.behind.system, h.behind.night = false, false
	near := func(what string, got, want float64) {
		t.Helper()
		if got < want-.01 || got > want+.01 {
			t.Errorf("%s: it is %.2f bright behind the bar, not %.2f", what, got, want)
		}
	}
	h.shines()
	near("beside the area", h.behind.light, .45)
	h.at = image.Rect(500, 300, 1000, 600)
	h.shines()
	near("half in the area", h.behind.light, .675)
	h.at = h.room
	h.shines()
	near("in the area", h.behind.light, .9)
	h.foot = grey(.5)
	h.shines()
	if h.behind.night {
		t.Error("the glass is dark over what is bright enough")
	}
	h.at = image.Rect(100, 100, 300, 200)
	h.shines()
	if near("dark now", h.behind.light, .25); !h.behind.night {
		t.Error("the glass is light over what is dark")
	}
}

func TestCutOut(t *testing.T) {
	m := image.NewNRGBA(image.Rect(0, 0, 20, 12))
	for i := range m.Pix {
		m.Pix[i] = uint8(i / 4)
	}
	p := cutOut(m, image.Rect(2, 1, 6, 4), 2)
	if p == nil || p.W != 8 || p.H != 6 || p.Pix()[0] != 2*20+4 || p.Pix()[len(p.Pix())-1] != 7*20+11 {
		t.Fatalf("it is %+v", p)
	}
	if p = cutOut(m, image.Rect(8, 4, 40, 40), 2); p == nil || p.W != 4 || p.H != 4 {
		t.Errorf("at the corner it is %+v", p)
	}
	if p = cutOut(m, image.Rect(30, 30, 40, 40), 2); p != nil {
		t.Error("there is something beside the picture")
	}
}

// Between dark and light, the glass follows the system.
func TestGlassHeeds(t *testing.T) {
	d := &backdrop{clear: soft(0)}
	d.show(grey(.5))
	if d.heeds(true); !d.night {
		t.Error("the system is dark, and the glass is not")
	}
	d.show(grey(.9))
	if d.heeds(true); d.night {
		t.Error("dark glass over something light")
	}
}
