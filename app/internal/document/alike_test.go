package document

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func dialog(t testing.TB, name string) *Picture {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("../../../testdata/dialog", name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Decode(raw, 0)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Six states of a dialog differ in little: in two of them only a row is tinted. The dark
// picture of each is most like the light one of the same state, and nothing else is
// unlike in these. Two of one theme are not taken for light and dark.
func TestAlikeFindsTheOtherMode(t *testing.T) {
	var light, dark []*Picture
	for i := range 6 {
		light, dark = append(light, dialog(t, fmt.Sprint(i, ".light"))), append(dark, dialog(t, fmt.Sprint(i, ".dark")))
	}
	for i, d := range dark {
		best, all := 0, []Likeness{}
		for j, l := range light {
			all = append(all, Alike(l, d))
			if all[j].Closer(all[best]) {
				best = j
			}
			if other := Alike(dark[j], d); i != j && other.Other() {
				t.Errorf("the dark pictures %d and %d pass for light and dark: %+v", j, i, other)
			}
		}
		if best != i || all[i].Unlike != 0 || !all[i].Other() {
			t.Errorf("the dark picture %d is most like the light one %d, and beside its own %+v", i, best, all[i])
		}
	}
}

// A cursor that is in one picture only is told, and where: in an empty part, after some
// text, and over it.
func TestAlikeTellsWhatElseDiffers(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	for _, bar := range []image.Rectangle{image.Rect(700, 100, 702, 130), image.Rect(436, 422, 438, 442), image.Rect(400, 422, 402, 442)} {
		with := NewPicture(dark.W, dark.H, slices.Clone(dark.Pix()))
		for y := bar.Min.Y; y < bar.Max.Y; y++ {
			for x := bar.Min.X; x < bar.Max.X; x++ {
				copy(with.pix[(y*with.W+x)*4:], []byte{255, 255, 255, 255})
			}
		}
		l := Alike(light, with)
		if len(l.Places) != 1 || !bar.Min.Add(bar.Size().Div(2)).In(l.Places[0]) || l.Places[0].Dx() > 60 || l.Places[0].Dy() > 60 {
			t.Errorf("the cursor at %v is found in %v", bar, l.Places)
		}
		if l.Same() < .95 || !l.Other() {
			t.Errorf("one cursor makes them another thing: %+v", l)
		}
	}
	if l := Alike(light, NewPicture(10, 10, make([]byte, 400))); l.Same() != 0 {
		t.Errorf("a picture of another size: %+v", l)
	}
}

// An icon has its own colours in both, on paper that is white in one and dark in the
// other. It is the same thing, unless one of them does not have it.
func TestAlikeKnowsPictures(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	icon := func(p *Picture, cx, cy int) *Picture {
		q := NewPicture(p.W, p.H, slices.Clone(p.Pix()))
		for y := cy - 12; y < cy+12; y++ {
			for x := cx - 12; x < cx+12; x++ {
				a := max(0, min(1, 11-math.Hypot(float64(x-cx), float64(y-cy)))) // smooth at the edge
				to := q.pix[(y*q.W+x)*4:]
				for c, v := range []int{180 + 5*(x-cx), 120 - 6*(y-cy), 90 + 40*((x/4+y/4)%2)} {
					to[c] = byte(float64(v)*a + float64(to[c])*(1-a))
				}
			}
		}
		return q
	}
	for _, at := range []image.Point{{700, 100}, {466, 432}, {30, 200}, {451, 380}} {
		if l := Alike(icon(light, at.X, at.Y), icon(dark, at.X, at.Y)); l.Unlike != 0 || !l.Other() {
			t.Errorf("an icon at %v that both have: %+v", at, l)
		}
		for _, l := range []Likeness{Alike(icon(light, at.X, at.Y), dark), Alike(light, icon(dark, at.X, at.Y))} {
			if len(l.Places) != 1 || !at.In(l.Places[0]) {
				t.Errorf("an icon at %v that one of them has: %+v", at, l)
			}
		}
	}
}

// switched is a picture with a switch in it, on a card: the brightness of that, of the switch,
// of its knob, and of the line around that.
func switched(p *Picture, x, y int, on bool, card, track, knob, line float64) *Picture {
	q := NewPicture(p.W, p.H, slices.Clone(p.Pix()))
	pill := func(cx, half, r, tone float64) { // smooth at the edge
		for v := y - 6; v < y+30; v++ {
			for u := x - 6; u < x+54; u++ {
				a := max(0, min(1, r+.5-math.Hypot(max(0, math.Abs(float64(u)-cx)-half), float64(v-y-12))))
				for c := range 3 {
					to := &q.pix[(v*q.W+u)*4+c]
					*to = byte(tone*a + float64(*to)*(1-a))
				}
			}
		}
	}
	at := float64(x) + 12
	if on {
		at, track = at+24, 110
	}
	pill(float64(x)+24, 99, 99, card)
	pill(float64(x)+24, 12, 12, track)
	pill(at, 0, 11, line)
	pill(at, 0, 10, knob)
	return q
}

// A switch that is off is white on white in light, with a thin line around its knob, and in the
// dark the knob is bright all over. It is the same thing, unless only one of them is on.
func TestAlikeKnowsSwitches(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	for shift := range 12 {
		x, y := 660+shift, 90+shift*5%12
		day := func(on bool) *Picture { return switched(light, x, y, on, 255, 225, 255, 195) }
		night := switched(dark, x, y, false, 54, 85, 205, 70)
		if l := Alike(day(false), night); l.Unlike != 0 || len(l.Places) != 0 || !l.Other() {
			t.Errorf("a switch at %d,%d that is off in both: %+v", x, y, l)
		}
		if l := Alike(day(true), night); len(l.Places) != 1 || !image.Pt(x+24, y+12).In(l.Places[0]) {
			t.Errorf("a switch at %d,%d that is on in one of them: %+v", x, y, l)
		}
	}
}

// Three tones next to each other can have another order in the dark: a coloured bar, a field in
// it, and what the field has around it. That is the same thing, unless they are in other places.
func TestAlikeKnowsTones(t *testing.T) {
	const side = 240
	bands := func(seed uint64, tones ...byte) *Picture {
		r, pix := rand.New(rand.NewPCG(seed, 1)), make([]byte, side*side*4)
		for y := 0; y < side; {
			high := 5 + r.IntN(20)
			for x := 0; x < side; {
				wide, tone := 3+r.IntN(5), tones[r.IntN(len(tones))]
				for v := y; v < min(side, y+high); v++ {
					for u := x; u < min(side, x+wide); u++ {
						copy(pix[(v*side+u)*4:], []byte{tone, tone, tone, 255})
					}
				}
				x += wide
			}
			y += high
		}
		return NewPicture(side, side, pix)
	}
	for seed := range uint64(5) {
		light, dark := bands(seed, 91, 255, 160), bands(seed, 91, 33, 200)
		if l := Alike(light, dark); l.Unlike != 0 || l.Drawn < 300 {
			t.Errorf("the same in other tones: %+v", l)
		}
		if l := Alike(light, bands(seed+9, 91, 33, 200)); l.Same() > .3 {
			t.Errorf("something else in those tones: %.2f is the same", l.Same())
		}
	}
}

// Two pictures of a window can differ in nothing but which of its buttons is chosen, or which
// card with some lines of text. The dark one belongs to the light one with the same button. If
// the chosen one has a colour, the other light picture is said to differ, and where.
func TestAlikeKnowsWhatIsChosen(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	night := NewPicture(dark.W, dark.H, slices.Clone(dark.Pix())) // the paper has a strong colour
	for i := 0; i < len(night.pix); i += 4 {
		night.pix[i], night.pix[i+2] = night.pix[i]/2, byte(min(255, int(night.pix[i+2])+80))
	}
	grey := func(v byte) color.NRGBA { return color.NRGBA{v, v, v, 255} }
	type look struct{ chosen, on, other, off color.NRGBA } // a button and its label
	for _, theme := range []struct {
		name        string
		light, dark look
		night       *Picture
	}{
		{"blue", look{color.NRGBA{0, 122, 255, 255}, grey(255), grey(225), grey(40)}, look{color.NRGBA{10, 132, 255, 255}, grey(255), grey(50), grey(230)}, dark},
		{"navy", look{color.NRGBA{0, 122, 255, 255}, grey(255), grey(225), grey(40)}, look{color.NRGBA{10, 132, 255, 255}, grey(255), color.NRGBA{25, 50, 130, 255}, grey(230)}, night},
		{"grey", look{grey(40), grey(255), grey(225), grey(40)}, look{grey(230), grey(30), grey(50), grey(230)}, dark},
	} {
		for _, gap := range []int{0, 4, 30} {
			for _, size := range []image.Point{{88, 28}, {88, 28 + 1}, {248, 140}, {248, 140 + 1}} { // the odd ones have text
				lines := size.Y % 2
				at := []image.Rectangle{image.Rect(41, light.H+20, 93, light.H+48), image.Rect(93+gap, light.H+20, 93+gap+size.X, light.H+20+size.Y)}
				with := func(p *Picture, is look, chosen int) *Picture {
					m := image.NewNRGBA(image.Rect(0, 0, p.W, p.H+180))
					draw.Draw(m, m.Rect, image.NewUniform(color.NRGBA{p.pix[(30*p.W+30)*4], p.pix[(30*p.W+30)*4+1], p.pix[(30*p.W+30)*4+2], 255}), image.Point{}, draw.Src)
					copy(m.Pix, p.pix)
					for i, r := range at {
						back, ink := is.other, is.off
						if i == chosen {
							back, ink = is.chosen, is.on
						}
						draw.Draw(m, r, image.NewUniform(back), image.Point{}, draw.Src)
						for y := r.Min.Y + 8; lines > 0 && y < r.Max.Y-16; y += 16 {
							for x := r.Min.X + 12; x < r.Max.X-12; x += 5 { // strokes, as of letters
								draw.Draw(m, image.Rect(x, y+x%3*2, x+2, y+12), image.NewUniform(ink), image.Point{}, draw.Src)
							}
						}
					}
					return NewPicture(m.Rect.Dx(), m.Rect.Dy(), m.Pix)
				}
				for chosen := range 2 {
					what := fmt.Sprintf("%s, %d apart, %v, number %d", theme.name, gap, size, chosen)
					d := with(theme.night, theme.dark, chosen)
					own, other := Alike(with(light, theme.light, chosen), d), Alike(with(light, theme.light, 1-chosen), d)
					if !own.Closer(other) || other.Closer(own) {
						t.Errorf("%s: its own is not closer: %+v, the other %+v", what, own, other)
					}
					if len(own.Places) != 0 {
						t.Errorf("%s: its own is said to differ at %v", what, own.Places)
					}
					for i, r := range at {
						if in := slices.ContainsFunc(other.Places, func(p image.Rectangle) bool { return r.Min.Add(r.Size().Div(2)).In(p) }); !in && theme.name == "blue" {
							t.Errorf("%s: of the other, that button %d differs is not said: %v", what, i, other.Places)
						}
					}
				}
			}
		}
	}
}

func BenchmarkAlike(b *testing.B) {
	l, d := dialog(b, "0.light"), dialog(b, "0.dark")
	b.SetBytes(int64(len(l.Pix())))
	for b.Loop() {
		Alike(l, d)
	}
}
