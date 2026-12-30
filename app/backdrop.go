package main

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
	"github.com/wailsapp/wails/v3/pkg/application"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/media"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"
)

// backdrop is what is behind the capture bar, for its glass to show. The glass bends what was painted
// before it in the same window, and knows nothing of the screen behind that. So a picture of that part
// of the screen goes there first. It belongs to the UI thread, and to one window.
type backdrop struct {
	covers bool            // the window has all of the screen in it already,
	plain  bool            // or nobody wants glass
	frame  media.Frame     // the picture. It has no pixels until there is one
	at     image.Rectangle // and where it is, as the system counts there
	light  float64         // how bright it is there, 0 to 1,
	known  bool            // if anyone knows
	clear  spring          // how far the paper has turned into glass
	waits  bool            // the first glass takes a while, and is to come after the paper
	seen   bool            // someone saw paper
	system bool            // the system is in its dark appearance,
	night  bool            // and the bar is
	turn   func(to bool)   // has it get the other one
	draw   func()          // has the window be painted again

	by    *ui.Renderer // the one that painted it last,
	store ui.VideoPresenter
}

func (s *studio) newBackdrop(covers bool) *backdrop {
	d := &backdrop{covers: covers, plain: noGlass(), system: s.systemIs, night: s.systemIs, clear: soft(0)}
	if covers {
		d.clear.set(1)
	} else {
		d.waits = runtime.GOOS == "windows" // FluidUI has its shaders made for each window there
	}
	return d
}

// show has another picture be there.
func (d *backdrop) show(p *document.Picture) {
	m := p.Show()
	pixels := image.NewRGBA(image.Rectangle{Max: m.Rect.Size()})
	draw.Draw(pixels, pixels.Rect, m, m.Rect.Min, draw.Src)
	d.frame = media.Frame{Pixels: pixels, Sequence: d.frame.Sequence + 1}
	if d.clear.to = 1; !d.seen {
		d.clear.set(1)
	}
	if d.shines(p.Brightness()); d.draw != nil {
		d.draw()
	}
}

// shines says how bright it is there.
func (d *backdrop) shines(light float64) {
	d.light, d.known = light, true
	d.heeds(d.system)
}

// heeds has the bar be dark, or light, as the system is dark or not and with what is behind it.
func (d *backdrop) heeds(dark bool) {
	night := dark
	if d.system = dark; d.known {
		night = glassNight(dark, d.night, d.light)
	}
	if night != d.night {
		if d.night = night; d.turn != nil {
			d.turn(night)
		}
	}
}

// under paints the picture, all over the window. It says whether there is one.
func (d *backdrop) under(r *ui.Renderer, b ui.Rect) bool {
	if d.frame.Pixels == nil {
		return false
	}
	if d.by != r || d.store == nil {
		var err error
		if d.store, err = r.NewVideoPresenter(); err != nil {
			return false
		}
		d.by = r
	}
	return r.DrawVideoFrame(b, d.store, d.frame, ui.ImageFill, 0) == nil
}

// paint is what the bar is written on. It says whether that is glass.
func (d *backdrop) paint(r *ui.Renderer, b ui.Rect) bool {
	n, round, glass := darkness(r.Theme), 0., !d.plain && r.GlassAvailable()
	switch {
	case d.covers:
		round = barRound
		r.Shadow(b, round, 26, color.NRGBA{0, 0, 0, 110})
	case glass && d.under(r, b):
		round = barRound
	default: // paper all over the window
		glass = false
	}
	if glass && d.waits {
		d.waits, glass, d.clear = false, false, soft(0)
		if d.clear.to = 1; d.draw != nil {
			d.draw()
		}
	}
	if !glass {
		d.seen = true
		r.Fill(b, round, r.Theme.Popover)
		r.Border(b, round, 1, veil(n, .1))
		return false
	}
	r.Clip(b, barRound, func() { // or its shadow would fill the corners of the window
		r.LiquidGlass(b, thinGlass())
		r.LiquidGlass(b, barGlass(r.Theme, d.light, d.clear.at))
	})
	rim(r, b, barRound, lerp(.9, .32, n), lerp(.4, .08, n))
	r.Border(b, barRound, 1, color.NRGBA{A: uint8(36 * (1 - n) * d.light)}) // or it has no edge on a white page
	return true
}

// glassNight says whether glass is to be dark, over something so bright. It has the theme of the
// system, but not against what is behind it: nobody could read well what is on it. was keeps it from
// going back and forth.
func glassNight(system, was bool, light float64) bool {
	dark := .36
	if system {
		dark = .64
	}
	if was {
		return light < dark+.04
	}
	return light < dark-.04
}

// barGlass is what the capture bar is made of. It has the tint of a warm day, or of the logo's navy
// at night. light is how bright it is behind that: the less this is like the theme, the deeper is the
// tint. clear is how far it is glass, and not paper.
func barGlass(t ui.Theme, light, clear float64) ui.GlassOptions {
	n := darkness(t)
	apart := math.Abs(light - (1 - n))
	frost, saturation, magnify := .92, 1.45, .02
	colour := mix(ui.RGB(0xfff1da), ui.RGB(0x062a57), n)
	return ui.GlassOptions{Radius: barRound, Thickness: 22, BevelRadius: 17, Frost: &frost, Saturation: &saturation, Magnify: &magnify,
		Tint: alpha(mix(t.Popover, colour, clear), lerp(1, lerp(.48, .78, apart), clear))}
}

// thinGlass goes under that, and only blurs. The rim of the other one is clear, and turns what is
// there upside down: that is good for colours, but not for the letters of a page.
func thinGlass() ui.GlassOptions {
	frost, saturation, magnify := 1., 1., 0.
	return ui.GlassOptions{Variant: ui.GlassClear, Radius: barRound, Thickness: .5, BevelRadius: .5, Frost: &frost, Saturation: &saturation, Magnify: &magnify}
}

// bubble is the light on glass behind what is chosen. A colour would be another one over each
// background.
func bubble(r *ui.Renderer, b ui.Rect, radius float64) {
	n := darkness(r.Theme)
	r.ClipOutside(b, radius, func() {
		r.Shadow(ui.Rect{X: b.X + 1, Y: b.Y + 2, W: b.W - 2, H: b.H - 2}, radius, 5, alpha(navy, lerp(.2, .35, n)))
	})
	r.Fill(b, radius, white(lerp(.66, .14, n)))
	rim(r, b, radius, lerp(1, .42, n), lerp(.6, .1, n))
}

// How long to wait until the screen is looked at again behind the bar: as long as something moves
// there, if nothing does, and while a clip is being made, which is not to be held up.
const (
	lookSoon   = 40 * time.Millisecond
	lookLate   = 300 * time.Millisecond
	lookSeldom = 600 * time.Millisecond
)

// stillGlass is for pictures of the bar itself. Windows can only leave a window out of its own look
// at the screen by leaving it out of everybody's.
var stillGlass = os.Getenv("PAIR_STUDIO_STILL_GLASS") != ""

// looksOnce is whether there can only be a picture from before the bar was there. The next one would
// have the bar in it.
func (s *studio) looksOnce() bool { return s.glimpse.asSeen != nil || stillGlass }

// openPicker opens the window that the bar is in, unless an area is chosen. The picture for its glass
// comes first, or it would turn from paper into glass after a moment.
func (s *studio) openPicker(content func() ui.Element, wide, high int, near image.Rectangle) (shut func()) {
	d, at := s.picker.behind, s.footAt(near, wide, high)
	d.at = at
	ready, gone := make(chan struct{}), make(chan struct{})
	there := sync.OnceFunc(func() { close(ready) })
	switch {
	case d.plain || at.Empty() || s.glimpse.room == nil || s.looksOnce() && d.frame.Pixels != nil:
		there()
	default:
		go s.watches(at, gone, there, func(p *document.Picture) {
			application.InvokeSync(func() {
				select {
				case <-gone:
				default:
					d.show(p)
				}
			})
		})
	}
	inFront := s.float(func() floating {
		var late <-chan time.Time
		if !s.looksOnce() {
			late = time.After(250 * time.Millisecond)
		}
		select {
		case <-ready:
		case <-late:
		case <-gone:
		}
		p := s.placed("PAIR Studio", content, wide, high, near, atFoot)
		p.round, p.bare, p.view = barRound, !d.plain, s.sees(d)
		return p
	})
	return func() { inFront(); close(gone) }
}

// sees has a window be as dark as what is behind the bar in it wants.
func (s *studio) sees(d *backdrop) func(*window.View) {
	return func(v *window.View) {
		v.OnSystemPreferences = func(p ui.SystemPreferences) { d.heeds(p.Dark) } // or it would be as dark as that
		v.ShowTheme(s.wears(d.night))
		d.turn = func(night bool) { v.Theme = s.wears(night) }
		d.draw = v.Invalidate
	}
}

// watches looks at a part of the screen until the bar there is gone. show hears of each picture that
// is another one, and there that nobody has to wait for the first one any more.
func (s *studio) watches(at image.Rectangle, gone <-chan struct{}, there func(), show func(*document.Picture)) {
	defer there()
	var last *document.Picture
	for wait := time.Duration(0); ; {
		select {
		case <-gone:
			return
		case <-time.After(wait):
		}
		p, err := s.glimpse.take(aim{part: true, at: at})
		switch {
		case err != nil:
			wait = lookLate
		case last != nil && p.Equal(last):
			wait = min(max(wait, lookSoon)*3/2, lookLate)
		default:
			wait, last = lookSoon, p
			show(p)
		}
		if there(); s.looksOnce() {
			return
		}
		if s.recording() {
			wait = max(wait, lookSeldom)
		}
	}
}

// cutOut is what a picture has at a place, with k pixels for each one there. It is nil if that is
// beside the picture.
func cutOut(m *image.NRGBA, at image.Rectangle, k float64) *document.Picture {
	on := func(v int) int { return int(math.Round(float64(v) * k)) }
	in := image.Rect(on(at.Min.X), on(at.Min.Y), on(at.Max.X), on(at.Max.Y)).Intersect(m.Rect)
	if in.Empty() {
		return nil
	}
	out := image.NewNRGBA(image.Rectangle{Max: in.Size()})
	draw.Draw(out, out.Rect, m, in.Min, draw.Src)
	return document.NewPicture(in.Dx(), in.Dy(), out.Pix)
}
