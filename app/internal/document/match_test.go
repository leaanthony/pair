package document

import (
	"bytes"
	"slices"
	"testing"
	"time"
)

// typing is a window in which n letters have been typed, with a cursor behind them that is
// there or not, and a button that is on or not. Dark has other colours, and a line that light
// has not.
func typing(w, h, n int, cursor, on, dark bool) []byte {
	pix := make([]byte, w*h*4)
	paper, ink, lit := [3]byte{250, 250, 252}, [3]byte{30, 30, 34}, [3]byte{40, 90, 220}
	if dark {
		paper, ink = [3]byte{28, 28, 32}, [3]byte{235, 235, 240}
	}
	fill := func(x0, y0, x1, y1 int, c [3]byte) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				copy(pix[(y*w+x)*4:], []byte{c[0], c[1], c[2], 255})
			}
		}
	}
	fill(0, 0, w, h, paper)
	if dark {
		fill(0, 30, w, 31, [3]byte{60, 60, 66})
	}
	for i := range n { // each letter is another one
		x, y := 12+i%30*9, 44+i/30*20
		for b := range 12 {
			if (i*7+5)*(b+3)%5 < 3 {
				fill(x+b%3*2, y+b/3*3, x+b%3*2+2, y+b/3*3+3, ink)
			}
		}
	}
	if cursor {
		x, y := 12+n%30*9, 44+n/30*20
		fill(x, y-2, x+2, y+14, ink)
	}
	if on {
		fill(w-60, h-30, w-12, h-10, lit)
	}
	return pix
}

// In the second recording everything comes at another moment, and a cursor and a button go
// their own ways. Each picture of the first still gets its exact twin.
func TestTwins(t *testing.T) {
	const w, h = 300, 200
	type look struct {
		n          int
		cursor, on bool
	}
	take := func(dark bool, looks []look) (pics []*Picture) {
		f := &Film{}
		for _, l := range looks {
			if p := f.Add(w, h, typing(w, h, l.n, l.cursor, l.on, dark)); len(pics) == 0 || pics[len(pics)-1] != p {
				pics = append(pics, p)
			}
		}
		return pics
	}
	var first, second []look
	for n := range 40 {
		first = append(first, look{n, true, n%6 < 3})
		if n%4 == 0 {
			first = append(first, look{n, false, n%6 < 3}, look{n, true, n%6 < 3})
		}
		if n%5 > 1 { // the cursor is seldom away here
			second = append(second, look{n, true, n%9 < 3}, look{n, true, n%9 > 2})
			continue
		}
		second = append(second, look{n, false, n%9 < 3}, look{n, true, n%9 < 3})
	}
	these := take(false, first)
	got := Twins(these, take(true, second))
	wrong := 0
	for i, p := range got {
		l := first[i]
		if !bytes.Equal(p.Pix(), typing(w, h, l.n, l.cursor, l.on, true)) {
			t.Logf("picture %d, %+v, is not as in the other theme: %v", i, l, Alike(these[i], p).Places)
			wrong++
		}
	}
	// A cursor that was never away while a letter was the last one can't be known.
	missing := 0
	for _, l := range first {
		if !slices.ContainsFunc(second, func(s look) bool { return s.n == l.n && s.cursor == l.cursor }) {
			missing++
		}
	}
	if wrong > missing {
		t.Errorf("%d are not right, and only %d can't be", wrong, missing)
	}
	if missing == 0 || missing > 8 {
		t.Errorf("%d can't be right", missing)
	}

	// What is missing the second time has the closest there is, and a still is as good.
	still := func(l look, dark bool) *Picture { return NewPicture(w, h, typing(w, h, l.n, l.cursor, l.on, dark)) }
	a, b, c := look{3, true, false}, look{9, true, false}, look{9, true, true}
	pics := []*Picture{still(a, true), still(c, true)}
	got = Twins([]*Picture{still(a, false), still(b, false), still(c, false)}, pics)
	if got[0] != pics[0] || got[2] != pics[1] || !bytes.Equal(got[1].Pix(), typing(w, h, 9, true, false, true)) {
		t.Error("the button is not off as in the first picture, with the letters of the last")
	}
}

// What is changed in two halves of one tile is taken from two pictures.
func TestTwinsInOneTile(t *testing.T) {
	const w, h = 64, 64
	make := func(left, right int, dark bool) *Picture {
		pix := scene(w, h, 0, dark)
		for i, n := range []int{left, right} {
			for y := range 8 {
				for x := range 6 {
					v := byte(120)
					if dark {
						v = 180
					}
					copy(pix[((y+4+n*4)*w+x+4+i*48)*4:], []byte{v, v, 90, 255})
				}
			}
		}
		return NewPicture(w, h, pix)
	}
	got := Twins([]*Picture{make(0, 0, false), make(1, 0, false), make(1, 1, false)}, []*Picture{make(0, 1, true), make(1, 0, true)})
	for i, want := range []*Picture{make(0, 0, true), make(1, 0, true), make(1, 1, true)} {
		if !got[i].Equal(want) {
			t.Errorf("picture %d is not put together right", i)
		}
	}
}

func BenchmarkTwins(b *testing.B) {
	const w, h, n = 1200, 800, 400
	rolls := func(k int, dark bool) []byte { // everything in it moves
		pix := scene(w, h+n*3, 0, dark)
		return pix[k*3*w*4:][:w*h*4]
	}
	for name, look := range map[string]func(k int, dark bool) []byte{
		"a bar": func(k int, dark bool) []byte { return scene(w, h, k, dark) }, "all of it": rolls,
	} {
		var pics [2][]*Picture
		for i := range pics {
			f := &Film{}
			for k := range n {
				pics[i] = append(pics[i], f.Add(w, h, look(k, i == 1)))
			}
		}
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				start := time.Now()
				Twins(pics[0], pics[1])
				b.ReportMetric(float64(time.Since(start).Milliseconds()), "ms")
			}
		})
	}
}
