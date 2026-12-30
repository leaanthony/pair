package document

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"testing"
)

// off is the share of the pixels in which two pictures are plainly not the same, in percent.
func off(p, q *Picture, by int) float64 {
	n := 0
	a, b := words(p.Pix()), words(q.Pix())
	for i := range a {
		if apartBy(a[i], b[i]) > by || a[i]>>24 != b[i]>>24 {
			n++
		}
	}
	return float64(n) / float64(len(a)) * 100
}

// Of the six states of a real dialog, the first and the last are known in light and in dark.
func TestGuessARealDialog(t *testing.T) {
	var light, dark []*Picture
	for i := range 6 {
		light, dark = append(light, dialog(t, fmt.Sprint(i, ".light"))), append(dark, dialog(t, fmt.Sprint(i, ".dark")))
	}
	for name, in := range map[string][2][]*Picture{"dark": {light, dark}, "light": {dark, light}} {
		g := NewGuess(Twin{in[0][0], in[1][0]}, Twin{in[0][5], in[1][5]})
		for i, p := range g.Film(&Film{}, in[0], nil) {
			if wrong := off(p, in[1][i], 40); wrong > .2 || (i == 0 || i == 5) && !p.Equal(in[1][i]) {
				t.Errorf("%s: %.2f%% of state %d is plainly wrong", name, wrong, i)
			}
		}
	}
}

// look is how a page looks in one theme.
type look struct{ paper, ink, side, card, note, sheet color.NRGBA }

var looks = [2]look{
	{paper: rgb(0xffffff), ink: rgb(0x202124), side: rgb(0xf1f3f4), card: rgb(0xe6f4ea), note: rgb(0x137333), sheet: rgb(0xfafafa)},
	{paper: rgb(0x1c1c1e), ink: rgb(0xe8eaed), side: rgb(0x2c2c2e), card: rgb(0x0f2e1a), note: rgb(0x81c995), sheet: rgb(0x303033)},
}

func rgb(c uint32) color.NRGBA { return color.NRGBA{byte(c >> 16), byte(c >> 8), byte(c), 255} }

// page is one with text that has soft edges, scrolled by some pixels. It can have a card that is
// there only for a while, and a dialog over a layer that dims all else.
func page(l look, scrolled int, card, dialog bool) *Picture {
	const w, h = 640, 420
	p := &Picture{W: w, H: h, pix: make([]byte, w*h*4)}
	fill := func(r image.Rectangle, c color.NRGBA) {
		for y := max(0, r.Min.Y); y < min(h, r.Max.Y); y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				copy(p.pix[(y*w+x)*4:], []byte{c.R, c.G, c.B, 255})
			}
		}
	}
	half := func(a, b color.NRGBA) color.NRGBA {
		return color.NRGBA{byte((int(a.R) + int(b.R)) / 2), byte((int(a.G) + int(b.G)) / 2), byte((int(a.B) + int(b.B)) / 2), 255}
	}
	write := func(r image.Rectangle, paper, ink color.NRGBA, seed int) {
		for y := r.Min.Y; y+12 < r.Max.Y; y += 20 {
			for x := r.Min.X; x+6 < r.Max.X; x += 8 {
				if (x*7+(y-r.Min.Y)*5+seed)%5 > 1 {
					fill(image.Rect(x, y, x+5, y+12), half(paper, ink))
					fill(image.Rect(x+1, y, x+4, y+12), ink)
				}
			}
		}
	}
	fill(image.Rect(0, 0, w, h), l.paper)
	write(image.Rect(200, 20-scrolled, 620, 820-scrolled), l.paper, l.ink, 1)
	fill(image.Rect(0, 0, 170, h), l.side)
	write(image.Rect(16, 20, 150, 400), l.side, l.ink, 2)
	if card {
		fill(image.Rect(240, 60, 600, 180), l.card)
		write(image.Rect(260, 80, 580, 170), l.card, l.note, 3)
	}
	if dialog {
		for i := range p.pix {
			if i%4 < 3 {
				p.pix[i] = byte(float64(p.pix[i])*.4 + .5)
			}
		}
		fill(image.Rect(180, 200, 460, 340), l.sheet)
		write(image.Rect(200, 220, 440, 330), l.sheet, l.ink, 4)
	}
	return p
}

// Whatever else is in a clip, a picture that was taken in both themes is as it was there. In between
// is one that has nothing to do with these, and is not a page behind a layer.
func TestGuessLeavesWhatIsKnown(t *testing.T) {
	themes := looks
	themes[1].paper = rgb(0x030712) // hardly to be told from black
	other := page(looks[0], 0, false, false)
	for i := range other.pix {
		if i%4 < 3 {
			other.pix[i] = byte(90 + (i/4%other.W/80+i/4/other.W/60)%2*70)
		}
	}
	for from, name := range []string{"dark", "light"} {
		twin := func(scrolled int, card, dialog bool) Twin {
			return Twin{page(themes[from], scrolled, card, dialog), page(themes[1-from], scrolled, card, dialog)}
		}
		marked := twin(0, true, false) // at the side, where only the other theme shows it
		for i := 80 * 4; i < 160*4; i++ {
			marked.To.pix[i] ^= 8
		}
		for what, twins := range map[string][]Twin{
			"scrolled": {twin(0, false, false), twin(90, false, false)},
			"a dialog": {twin(0, false, false), twin(0, false, true)},
			"marked":   {twin(0, false, false), marked},
		} {
			a, b := twins[0], twins[1]
			for i, p := range NewGuess(a, b).Film(&Film{}, []*Picture{a.From, other, b.From, other, a.From, b.From}, nil) {
				if want := []*Picture{a.To, nil, b.To, nil, a.To, b.To}[i]; want != nil && !p.Equal(want) {
					t.Errorf("%s, %s: %.2f%% of picture %d is not as it was taken", name, what, off(p, want, 0), i)
				}
			}
		}
	}
}

// The row of a table that the pointer is on has a colour that nobody has seen in the other theme. It
// has to stand out from the other rows there, and not from the page around the table.
func TestGuessAMarkedRow(t *testing.T) {
	type theme struct{ page, card, line, ink, mark color.NRGBA }
	themes := [2]theme{
		{rgb(0xf6f7fb), rgb(0xffffff), rgb(0xe3e7ef), rgb(0x1f2733), rgb(0xe4ecff)},
		{rgb(0x0f131a), rgb(0x181e28), rgb(0x283040), rgb(0xe8ecf4), rgb(0x24345c)},
	}
	table := func(l theme, marked int) *Picture {
		m := image.NewNRGBA(image.Rect(0, 0, 640, 420))
		fill := func(r image.Rectangle, c color.NRGBA) { draw.Draw(m, r, image.NewUniform(c), image.Point{}, draw.Src) }
		fill(m.Rect, l.page)
		fill(image.Rect(60, 40, 580, 246), l.line)
		for i := range 5 {
			row := image.Rect(61, 41+i*41, 579, 81+i*41)
			if fill(row, l.card); i == marked {
				fill(row, l.mark)
			}
			for x := 80; x < 500; x += 9 {
				fill(image.Rect(x, row.Min.Y+14, x+5, row.Min.Y+26), l.ink)
			}
		}
		return NewPicture(640, 420, m.Pix)
	}
	for from, name := range []string{"dark", "light"} {
		is, was := themes[1-from], themes[from]
		g := NewGuess(Twin{table(was, -1), table(is, -1)})
		for i := range 5 {
			p := g.Film(&Film{}, []*Picture{table(was, i)}, nil)[0]
			got, want := words(p.Pix())[(45+i*41)*640+70], uint32(is.mark.B)<<16|uint32(is.mark.G)<<8|uint32(is.mark.R)
			if apartBy(got, want) > 24 {
				t.Errorf("%s: row %d is %06x, want about %06x (blue comes first)", name, i, got&0xffffff, want)
			}
			if wrong := off(p, table(is, i), 40); wrong > 0 {
				t.Errorf("%s: %.2f%% is plainly wrong with row %d marked", name, wrong, i)
			}
			if all := p.Tints(); len(all) == 0 || all[0].On.Was != [3]uint8{was.card.R, was.card.G, was.card.B} {
				t.Errorf("%s: row %d does not lie on the others: %+v", name, i, all)
			}
		}
	}
}

// A page scrolls, a card comes up in it, and then a dialog. The colours of the card and of the dialog
// are in no picture that was taken in both themes. What was guessed wrong comes right as it is
// changed, with the text on it, and also where it is seen through a layer.
func TestGuessAndChange(t *testing.T) {
	type state struct {
		scrolled     int
		card, dialog bool
	}
	film := []state{{}, {scrolled: 37}, {scrolled: 90}, {scrolled: 90, card: true}, {scrolled: 90, card: true, dialog: true}, {scrolled: 90}}
	for from, name := range []string{"dark", "light"} {
		is := func(theme int, s state) *Picture { return page(looks[theme], s.scrolled, s.card, s.dialog) }
		to := 1 - from
		var recorded []*Picture
		for _, s := range film {
			recorded = append(recorded, is(from, s))
		}
		last := film[len(film)-1]
		g := NewGuess(Twin{is(from, film[0]), is(to, film[0])}, Twin{is(from, last), is(to, last)})
		done, all := 0, 0
		worked := g.Film(&Film{}, recorded, func(n, of int) { done, all = n, of })
		if done != len(film) || all != done {
			t.Errorf("%s: it says that %d of %d pictures are done", name, done, all)
		}
		var frames []Frame
		for i, p := range worked {
			if wrong := off(p, is(to, film[i]), 2); wrong > 0 && !film[i].card {
				t.Errorf("%s: %.2f%% of picture %d is wrong", name, wrong, i)
			}
			at := Pointer{X: 200 + i, Y: 100, Scale: 1}
			frames = append(frames, Frame{i * 100, []*Picture{recorded[i].Pointed(at), p.Pointed(at)}})
		}
		c, err := NewClip(frames, 600, 0)
		if err != nil {
			t.Fatal(err)
		}
		// The picture that the dialog is over goes, and the rest comes out right without it.
		if c, err = c.Cut(300, 400); err != nil {
			t.Fatal(err)
		}
		change := func(part Part, frame int, was, want color.NRGBA) {
			t.Helper()
			all := c.Frames[frame].Pics[1].Tints()
			i := slices.IndexFunc(all, func(q Tint) bool { return q.Part == part && q.Shade.Was == [3]uint8{was.R, was.G, was.B} })
			if i < 0 {
				t.Fatalf("%s: %v is not among %+v", name, was, all)
			}
			if c, err = c.Tinted(all[i], [3]uint8{want.R, want.G, want.B}, nil); err != nil {
				t.Fatal(err)
			}
		}
		dialog := 3
		change(Area, dialog, looks[from].sheet, looks[to].sheet)
		change(Stroke, dialog, looks[from].ink, looks[to].ink)
		for i, f := range c.Frames {
			s := film[i]
			if i >= dialog {
				s = film[i+1]
			}
			p := f.Pics[1]
			if p.Pointer().X == 0 || !p.Guessed() {
				t.Errorf("%s: picture %d has lost its pointer", name, i)
			}
			if i == dialog { // the card under it is still as it was guessed
				q := page(looks[to], s.scrolled, s.card, s.dialog)
				if wrong := off(p.Bare(), q, 2); wrong > 100*360*120/(640*420.) {
					t.Errorf("%s: %.2f%% of the dialog is wrong", name, wrong)
				}
				continue
			}
			if wrong := off(p.Bare(), is(to, s), 2); wrong > 0 {
				t.Errorf("%s: %.2f%% of picture %d is wrong after the change", name, wrong, i)
			}
		}
	}
}
