package main

import (
	"image"
	"image/color"
	"testing"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// A picture that is drawn in tiles looks as it does in one piece.
func TestTiles(t *testing.T) {
	const w, h = 4500, 9000
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{uint8(x), uint8(y), uint8((x/7 + y/5) * 40), 255}
			if (x/50+y/50)%3 == 0 {
				c.A = 128
			}
			im.SetNRGBA(x, y, c)
		}
	}
	tiled, err := newSheet(im)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(tiled.sizes[0].tiles); n != 6 {
		t.Fatalf("%d tiles, want 2 by 3", n)
	}
	for _, s := range tiled.sizes {
		for _, p := range s.tiles {
			if b := p.holds; b.Dx() > tileSide || b.Dy() > tileSide {
				t.Errorf("a tile is %v", b.Size())
			}
		}
	}
	whole := &sheet{sizes: []sheetSize{{w: w, h: h, tiles: []tile{{}}}}}
	if whole.sizes[0].tiles[0].bitmap, err = ui.NewBitmap(im); err != nil {
		t.Fatal(err)
	}
	r, err := ui.NewRenderer(600, 400, 2, ui.Theme{}) // 300 by 200, on a screen with two pixels to a point
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	view := ui.Rect{W: 300, H: 200}
	shot := func(b ui.Rect, m *sheet) *image.RGBA {
		r.Clear()
		r.Fill(view, 0, color.White)
		picture(r, view, b, m, 0)
		out := *r.Image()
		out.Pix = append([]byte(nil), out.Pix...)
		return &out
	}
	const at = tileSide - 2*tileEdge // where the first tiles meet
	for _, zoom := range []float64{.5, .37, .8, 1, 2.3, 8} {
		b := ui.Rect{X: 150.2 - at*zoom, Y: 100.4 - at*zoom, W: w * zoom, H: h * zoom}
		if zoom == .5 { // a pixel for each of the screen's
			b.X, b.Y = 150-at*zoom, 100-at*zoom
		}
		got, want := shot(b, tiled), shot(b, whole)
		worst := 0
		for i := range got.Pix {
			worst = max(worst, abs(int(got.Pix[i])-int(want.Pix[i])))
		}
		if worst > 4 { // no more than the interpolation rounds off
			t.Errorf("at %v, a pixel is off by %d", zoom, worst)
		}
	}
}

func abs(n int) int { return max(n, -n) }

// Pages taller than the GPU takes in one piece show too.
func TestTallPicture(t *testing.T) {
	b := newBench(t)
	doc := document.New("light", "dark")
	page := func(c color.NRGBA) *document.Picture {
		var pix []byte
		for range 40 * 20000 {
			pix = append(pix, c.R, c.G, c.B, c.A)
		}
		return document.NewPicture(40, 20000, pix)
	}
	if err := doc.Edit("Add", func(s *document.State) error {
		_, err := s.Import([]document.Loaded{{Path: "page.light.png", Picture: page(color.NRGBA{250, 80, 20, 255})}, {Path: "page.dark.png", Picture: page(color.NRGBA{20, 80, 250, 255})}}, 0)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	b.show(doc)
	b.until("it is on the stage", func() bool { return b.stage.main.pic != nil && b.stage.other.pic != nil })
	b.stage.zoomTo(4)
	b.run(1.5)
	at := b.stage.hand
	if c := b.draw().RGBAAt(int(at.X+at.W/2), int(at.Y+at.H/2)); c != (color.RGBA{250, 80, 20, 255}) {
		t.Errorf("the middle of the picture is %v", c)
	}
}

// What was drawn last stays when the others are forgotten.
func TestForgottenBitmaps(t *testing.T) {
	b := newBitmaps(func(fn func()) { fn() }, 6, 1e6)
	for i := range 5 {
		b.kept[i] = &kept{sheet: &sheet{pixels: 100}, used: i}
		b.held += 100
	}
	b.kept["being made"], b.clock = &kept{used: 9}, 9
	b.get(1, nil)
	b.leave(3, 0)
	if len(b.kept) != 3 || b.kept[1] == nil || b.kept[4] == nil || b.kept["being made"] == nil || b.held != 200 {
		t.Errorf("left are %v, with %d pixels", b.kept, b.held)
	}
}
