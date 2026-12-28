package document

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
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
		with := &Picture{W: dark.W, H: dark.H, Pix: append([]byte(nil), dark.Pix...)}
		for y := bar.Min.Y; y < bar.Max.Y; y++ {
			for x := bar.Min.X; x < bar.Max.X; x++ {
				copy(with.Pix[(y*with.W+x)*4:], []byte{255, 255, 255, 255})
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
	if l := Alike(light, &Picture{W: 10, H: 10, Pix: make([]byte, 400)}); l.Same() != 0 {
		t.Errorf("a picture of another size: %+v", l)
	}
}

func BenchmarkAlike(b *testing.B) {
	l, d := dialog(b, "0.light"), dialog(b, "0.dark")
	b.SetBytes(int64(len(l.Pix)))
	for b.Loop() {
		Alike(l, d)
	}
}
