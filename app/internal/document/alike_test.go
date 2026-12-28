package document

import (
	"fmt"
	"image"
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

func BenchmarkAlike(b *testing.B) {
	l, d := dialog(b, "0.light"), dialog(b, "0.dark")
	b.SetBytes(int64(len(l.Pix())))
	for b.Loop() {
		Alike(l, d)
	}
}
