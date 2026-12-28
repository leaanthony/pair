package document

import (
	"math/rand/v2"
	"slices"
	"testing"
	"weak"
)

// Any square comes back as it was, whatever is in it, and the same one is always packed the
// same way.
func TestTile(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	grey := func(v uint32) uint32 { return v | v<<8 | v<<16 | 0xff000000 }
	for name, at := range map[string]func(x, y int) uint32{
		"nothing":            func(x, y int) uint32 { return 0 },
		"one colour":         func(x, y int) uint32 { return 0xff336699 },
		"two halves":         func(x, y int) uint32 { return []uint32{0xff336699, 0x80ffffff}[x/20&1] },
		"across":             func(x, y int) uint32 { return grey(uint32(x * 4)) },
		"down":               func(x, y int) uint32 { return grey(uint32(y * 4)) },
		"both":               func(x, y int) uint32 { return 0xff000000 | uint32(x*3)<<16 | uint32(y*4)<<8 | uint32(x+y) },
		"small steps":        func(x, y int) uint32 { return grey(uint32(128 + r.IntN(4))) },
		"larger steps":       func(x, y int) uint32 { return grey(uint32(100+r.IntN(40))) ^ uint32(r.IntN(8))<<16 },
		"few colours":        func(x, y int) uint32 { return []uint32{0, 0xffffffff, 0xff000000, 0xff0000ff}[r.IntN(4)] },
		"noise":              func(x, y int) uint32 { return r.Uint32() },
		"noise, seen thrice": func(x, y int) uint32 { return uint32(r.IntN(3)) * 0x3b9ac9ff },
		"text": func(x, y int) uint32 {
			return grey([]uint32{250, 250, 250, 20, 120}[(x*7+y/9*5)%31%5*min(1, y%9/3)])
		},
	} {
		for _, size := range [][2]int{{64, 64}, {1, 1}, {1, 64}, {64, 1}, {37, 64}, {64, 5}, {2, 3}} {
			w, h := size[0], size[1]
			px := make([]uint32, w*h)
			for i := range px {
				px[i] = at(i%w, i/w)
			}
			data := packTile(nil, px, w)
			if !slices.Equal(data, packTile([]byte{1, 2, 3}, px, w)[3:]) {
				t.Errorf("%s, %d × %d: it is packed in two ways", name, w, h)
			}
			got := make([]uint32, w*h)
			for i := range got {
				got[i] = 0x12345678 // what was there before does not matter
			}
			(&tile{data}).unpack(got, w)
			if !slices.Equal(got, px) {
				t.Errorf("%s, %d × %d: it does not come back", name, w, h)
			}
			if size == [2]int{64, 64} {
				t.Logf("%-20s %5d bytes", name, len(data))
			}
			if len(data) > 5*w*h {
				t.Errorf("%s, %d × %d: %d bytes", name, w, h, len(data))
			}
		}
	}
}

func BenchmarkFilm(b *testing.B) {
	const w, h = 2400, 1600
	var pages [8][]byte
	for i := range pages {
		pages[i] = scene(w, h, i, i%2 == 1)
	}
	b.Run("add", func(b *testing.B) {
		b.SetBytes(w * h * 4)
		for b.Loop() {
			f := &Film{}
			for _, p := range pages[:4] {
				f.Add(w, h, p)
			}
			b.ReportMetric(float64(f.Size)/4, "B/picture")
		}
		b.ReportMetric(float64(b.Elapsed().Milliseconds())/float64(b.N)/4, "ms/picture")
	})
	b.Run("pix", func(b *testing.B) {
		f := &Film{}
		p := f.Add(w, h, pages[0])
		b.SetBytes(w * h * 4)
		for b.Loop() {
			p.held.pix = weak.Pointer[byte]{}
			p.Pix()
		}
	})
}
