package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"
)

// bench is a studio with no window. A test moves the time, the pointer and the keys
// itself, and answers for the system's dialogs.
type bench struct {
	*studio
	t     *testing.T
	u     *ui.UI
	r     *ui.Renderer
	area  ui.Rect
	clock time.Duration // since the window opened
}

func newBench(t *testing.T) *bench { return newBenchOf(t, settings{}) }

func newBenchOf(t *testing.T, kept settings) *bench {
	t.Helper()
	return benchFor(t, newStudio(nil, kept))
}

func benchFor(t *testing.T, s *studio) *bench {
	t.Helper()
	b := &bench{studio: s, t: t, u: ui.NewUI(), area: ui.Rect{W: 1320, H: 840}}
	b.asks(asker{})
	b.studio.frame = func(string) {} // there is no window to do it to
	b.attach(&window.View{UI: b.u})
	b.u.SetSkin(b.family.Skin)
	r, err := ui.NewRenderer(1320, 840, 1, b.family.Light)
	if err != nil {
		t.Fatal(err)
	}
	b.r = r
	t.Cleanup(r.Close)
	b.u.SetRendererMeasurer(r)
	if err := b.u.AddTree(b.content()); err != nil {
		t.Fatal(err)
	}
	b.run(.2)
	return b
}

// asks sets the answers of the system's dialogs. One that a test does not expect fails it.
func (b *bench) asks(a asker) {
	no := func(what string) error {
		b.t.Errorf("asked for %s", what)
		return nil
	}
	if a.pair == nil {
		a.pair = func() (string, error) { return "", no("a PAIR file") }
	}
	if a.pngs == nil {
		a.pngs = func(string, bool) ([]string, error) { return nil, no("PNGs") }
	}
	if a.folder == nil {
		a.folder = func(string) (string, error) { return "", no("a folder") }
	}
	if a.save == nil {
		a.save = func(string, string, string, string) (string, error) { return "", no("where to save") }
	}
	b.ask = a
}

// draws has the bar be as on a Mac, or as elsewhere, for as long as the test runs.
func draws(t *testing.T, all bool) {
	was := drawn
	t.Cleanup(func() { drawn = was })
	drawn = all
}

// frame is a sixtieth of a second. It says whether anything moved.
func (b *bench) frame() bool {
	b.t.Helper()
	const step = time.Second / 60
	b.clock += step
	moved := b.u.Flush()
	moved = b.view.Update() || moved
	moved = b.u.StepScroll(step.Seconds()) || moved
	moved = b.u.Update(b.clock) || moved
	if err := b.u.Layout(b.area); err != nil {
		b.t.Fatal(err)
	}
	return moved
}

// run lets some seconds go by. It draws the window now and then, and at the end: small
// pictures, for one, are not made before they are to be drawn.
func (b *bench) run(seconds float64) {
	b.t.Helper()
	for i := range int(seconds*60) + 1 {
		if b.frame(); i%30 == 29 {
			b.draw()
		}
	}
	b.draw()
}

func (b *bench) draw() *image.RGBA {
	b.r.Theme = b.view.Theme
	b.r.Clear()
	b.u.DrawViewport(b.r, b.area)
	return b.r.Image()
}

// until waits for work that goes on elsewhere.
func (b *bench) until(what string, ok func() bool) {
	b.t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(time.Millisecond) {
		if b.frame(); ok() {
			b.draw()
			return
		}
		if time.Now().After(end) {
			b.t.Fatalf("not in time: %s", what)
		}
	}
}

// packed waits for the file as it is now to be made.
func (b *bench) packed() {
	b.t.Helper()
	b.until("the file is packed", func() bool { return b.packer.done != nil && b.packer.done.State == b.now })
}

func (b *bench) move(x, y float64) { b.u.PointerMove(x, y) }

func (b *bench) press(x, y float64) {
	b.t.Helper()
	b.u.PointerMove(x, y)
	b.frame()
	b.u.PointerDown(x, y)
	b.frame()
	b.u.PointerUp(x, y)
	b.run(.05)
}

// drop lets go of files over the middle of a widget, as the window does for the system.
func (b *bench) drop(id string, paths ...string) {
	b.t.Helper()
	at := b.bounds(id)
	to := reflect.ValueOf(b.u).MethodByName("FilesDroppedAt") // which takes a type that has no name out here
	to.Call([]reflect.Value{reflect.Zero(to.Type().In(0)), reflect.ValueOf(at.X + at.W/2), reflect.ValueOf(at.Y + at.H/2), reflect.ValueOf(paths)})
	time.Sleep(20 * time.Millisecond) // it has a goroutine of its own
	b.run(.1)
}

func (b *bench) bounds(id string) ui.Rect {
	b.t.Helper()
	at, ok := b.u.Bounds(id)
	if !ok || !b.u.Visible(id) {
		b.t.Fatalf("%s is not on the screen", id)
	}
	return at
}

// click presses the middle of a widget.
func (b *bench) click(id string) {
	b.t.Helper()
	at := b.bounds(id)
	b.press(at.X+at.W/2, at.Y+at.H/2)
}

// segment presses one of a switch's items.
func (b *bench) segment(g *segments, i int) {
	b.t.Helper()
	at := b.bounds(g.id)
	if i >= len(g.spans) {
		b.t.Fatalf("%s has no item %d", g.id, i)
	}
	s := g.spans[i]
	b.press(at.X+s.X+s.W/2, at.Y+s.Y+s.H/2)
}

func (b *bench) tap(k ui.Key, m ...ui.Modifiers) {
	b.t.Helper()
	mods := ui.Modifiers{}
	if len(m) > 0 {
		mods = m[0]
	}
	if err := b.u.KeyDownWithModifiers(k, mods); err != nil {
		b.t.Fatal(err)
	}
	b.u.KeyUpWithModifiers(k, mods)
	b.run(.05)
}

// types replaces the text of a prompt, and typesIn that of another field.
func (b *bench) types(text string) {
	b.t.Helper()
	b.typesIn("prompt-value", text)
}

func (b *bench) typesIn(id, text string) {
	b.t.Helper()
	if got := b.u.Focused(); got != id {
		b.t.Fatalf("%q has the focus, not %q", got, id)
	}
	w, _ := b.u.Lookup(id)
	if err := b.u.SetSelection(id, 0, len([]rune(w.Text))); err != nil {
		b.t.Fatal(err)
	}
	b.u.TextInput(text)
	b.run(.05)
}

// names are the images', in order.
func (b *bench) names() string {
	out := ""
	for _, im := range b.now.Images {
		out += im.Name + " "
	}
	return out
}

func (b *bench) want(what, got, want any) {
	b.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		b.t.Errorf("%s: %v, want %v", what, got, want)
	}
}

// openPath opens a file and waits for its pictures.
func (b *bench) openPath(path string) {
	b.t.Helper()
	b.open(path)
	b.until("the file is open", func() bool { return b.doc != nil && !b.working })
	b.run(1.5)
}

// card draws a made-up screenshot, light or dark; n changes a line of it.
func card(w, h, n int, dark bool) *image.NRGBA {
	back, ink := color.NRGBA{244, 246, 250, 255}, color.NRGBA{30, 36, 48, 255}
	if dark {
		back, ink = color.NRGBA{16, 18, 24, 255}, color.NRGBA{232, 236, 244, 255}
	}
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := back
			if row := y / 10; row%3 == 1 && x > 10 && x < 40+(row*37+n*row)%(w/2) {
				c = ink
			}
			m.SetNRGBA(x, y, c)
		}
	}
	return m
}

func writePNG(t *testing.T, path string, m image.Image) string {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, m); err != nil {
		t.Fatal(err)
	}
	return path
}

// madeFile is a PAIR file with images of these names, in light and dark.
func madeFile(t *testing.T, modes []string, names ...string) string {
	t.Helper()
	d := document.New(modes...)
	if err := d.Edit("Add", func(s *document.State) error {
		var files []document.Loaded
		for i, name := range names {
			for m, mode := range modes {
				raw := card(120, 80, i, m%2 == 1)
				files = append(files, document.Loaded{Path: name + "." + mode + ".png", Picture: document.NewPicture(120, 80, raw.Pix)})
			}
		}
		_, err := s.Import(files, 0)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p, err := document.Pack(d.State(), nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "made.pair")
	if err := document.Write(path, p.Bytes); err != nil {
		t.Fatal(err)
	}
	return path
}

// shoot keeps a picture of the window, to look at, in the folder that PAIR_STUDIO_LOOK
// names. This renderer has no glass and no water, so it is for where things are.
func (b *bench) shoot(name string) {
	b.t.Helper()
	dir := os.Getenv("PAIR_STUDIO_LOOK")
	if dir == "" {
		return
	}
	writePNG(b.t, filepath.Join(dir, name+".png"), b.draw().SubImage(image.Rect(0, 0, int(b.area.W), int(b.area.H))))
}
