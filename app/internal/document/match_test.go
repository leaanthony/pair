package document

import (
	"fmt"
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

// In the second recording everything comes at another moment, and some of it never. Each
// picture of the first still finds the one that shows the same.
func TestMatch(t *testing.T) {
	const w, h = 300, 200
	type look struct {
		n          int
		cursor, on bool
	}
	take := func(dark bool, looks []look) (pics []*Picture) {
		f := &Film{}
		for _, l := range looks {
			pics = append(pics, f.Add(w, h, typing(w, h, l.n, l.cursor, l.on, dark)))
		}
		return pics
	}
	var first, second []look
	for n := range 40 {
		first = append(first, look{n, true, n > 20})
		if n%4 == 0 {
			first = append(first, look{n, false, n > 20}, look{n, true, n > 20})
		}
		if n%3 == 1 { // it blinks at other times, and more often
			second = append(second, look{n, false, n > 20}, look{n, true, n > 20}, look{n, false, n > 20})
		}
		second = append(second, look{n, true, n > 20})
		if n%4 == 0 {
			second = append(second, look{n, false, n > 20}, look{n, true, n > 20}, look{n, false, n > 20}, look{n, true, n > 20})
		}
		if n == 20 { // and the button is late
			second = append(second, look{n, false, true})
		}
	}
	at := Match(take(false, first), take(true, second))
	for i, j := range at {
		if second[j] != first[i] {
			t.Errorf("picture %d, %+v, goes with %d, %+v", i, first[i], j, second[j])
		}
	}
	if !slices.IsSorted(at) {
		t.Errorf("it goes back: %v", at)
	}

	// What is missing the second time has the closest there is.
	few := slices.DeleteFunc(slices.Clone(second), func(l look) bool { return l.n == 10 })
	for i, j := range Match(take(false, first), take(true, few)) {
		if want := first[i].n; few[j].n != want && (want != 10 || few[j].n != 9 && few[j].n != 11) {
			t.Errorf("picture %d with %d letters goes with %d", i, want, few[j].n)
		}
	}
	// Still pictures are none of a film, and can be compared as well.
	still := func(l look, dark bool) *Picture { return NewPicture(w, h, typing(w, h, l.n, l.cursor, l.on, dark)) }
	got := Match([]*Picture{still(first[0], false), still(first[9], false)}, []*Picture{still(first[0], true), still(first[5], true), still(first[9], true)})
	if fmt.Sprint(got) != "[0 2]" {
		t.Errorf("the stills go with %v", got)
	}
}

func BenchmarkMatch(b *testing.B) {
	const w, h, n = 1200, 800, 400
	var pics [2][]*Picture
	for i := range pics {
		f := &Film{}
		for k := range n {
			pics[i] = append(pics[i], f.Add(w, h, scene(w, h, k, i == 1)))
		}
	}
	for b.Loop() {
		start := time.Now()
		Match(pics[0], pics[1])
		b.ReportMetric(float64(time.Since(start).Milliseconds()), "ms")
	}
}
