package document

import (
	"math"
	"math/bits"
	"unsafe"
)

// A clip can be recorded once in each theme. Nothing happens at the same moment both times,
// and a cursor blinks as it likes. Match lays one recording along the other.

// MostMatched is how many pairs of pictures Match can look at.
const MostMatched = 1 << 26

// Match finds, for each of some pictures, the one among others that shows the same, or the
// closest to that. Both are in the order of time, so it never goes back. All pictures are of
// one size.
func Match(these, those []*Picture) []int {
	a, b := sketches(these, those)
	n, m := len(these), len(those)
	back := make([]uint16, n*m) // for picture i with j of the others, which one is best for i-1
	best, next := make([]int64, m), make([]int64, m)
	const some = 32 // rows at once
	costs := make([]int32, some*m)
	for from := 0; from < n; from += some {
		rows := min(some, n-from)
		spread(rows, func(k int) {
			for j := range m {
				costs[k*m+j] = apart(a[from+k], b[j])
			}
		})
		for k := range rows {
			at := 0
			for j := range m {
				if best[j] <= best[at] {
					at = j
				}
				next[j] = best[at] + int64(costs[k*m+j])
				back[(from+k)*m+j] = uint16(at)
			}
			best, next = next, best
		}
	}
	at := 0
	for j, v := range best {
		if v < best[at] {
			at = j
		}
	}
	out := make([]int, n)
	for i := n - 1; i >= 0; i-- {
		out[i] = at
		at = int(back[i*m+at])
	}
	return out
}

// A sketch is what can be compared of a picture in little time. It has the pattern of each
// small square: where something is drawn in it. In the other theme that is the same.
type sketch []uint64

const (
	patch = 16 // the side of such a square. Each bit is for 2 × 2 pixels
	along = tileSide / patch
	flat  = 8 // the contrast in it, of 255, up to which it has nothing
)

// apart is how much two sketches differ. Where a square is half full, it is not sure which
// half is drawn on the other.
func apart(a, b sketch) (n int32) {
	b = b[:len(a)]
	for i, p := range a {
		if q := b[i]; p != q {
			d := bits.OnesCount64(p ^ q)
			n += int32(min(d, 64-d))
		}
	}
	return n
}

// sketches are those of two rows of pictures, without the squares that never change in
// either. Those say nothing about which picture goes with which.
func sketches(these, those []*Picture) (a, b []sketch) {
	type marks [along * along]uint64 // of a tile
	type piece struct {
		*tile
		w, h int
	}
	known := map[piece]*marks{}
	var pieces []piece
	read := func(pics []*Picture) [][]*marks {
		rows := make([][]*marks, len(pics))
		var was []*tile
		for i, p := range pics {
			tiles := p.tiles
			if tiles == nil {
				tiles = (&Film{}).Add(p.W, p.H, p.Pix()).tiles
			}
			row := make([]*marks, len(tiles))
			for j, t := range tiles {
				if was != nil && was[j] == t {
					row[j] = rows[i-1][j]
					continue
				}
				r := square(p.W, p.H, j)
				at := piece{t, r.Dx(), r.Dy()}
				if known[at] == nil {
					known[at] = new(marks)
					pieces = append(pieces, at)
				}
				row[j] = known[at]
			}
			rows[i], was = row, tiles
		}
		return rows
	}
	first, second := read(these), read(those)
	out := make([]*marks, len(pieces))
	for i, p := range pieces {
		out[i] = known[p]
	}
	spread(len(pieces), func(i int) {
		p := pieces[i]
		var all pixels
		px := all[:p.w*p.h]
		p.unpack(px, p.w)
		for j := range out[i] {
			out[i][j] = pattern(px, p.w, p.h, j%along*patch, j/along*patch)
		}
	})
	type spot struct{ tile, part int }
	var spots []spot
	for i := range first[0] {
		var moves [along * along]bool
		for _, rows := range [][][]*marks{first, second} {
			was := rows[0][i]
			for _, row := range rows[1:] {
				if row[i] != was {
					for j := range moves {
						moves[j] = moves[j] || row[i][j] != was[j]
					}
				}
			}
		}
		for j, is := range moves {
			if is {
				spots = append(spots, spot{i, j})
			}
		}
	}
	draw := func(rows [][]*marks) []sketch {
		out := make([]sketch, len(rows))
		spread(len(rows), func(i int) {
			out[i] = make(sketch, len(spots))
			for k, at := range spots {
				out[i][k] = rows[i][at.tile][at.part]
			}
		})
		return out
	}
	return draw(first), draw(second)
}

// pattern is that of the square at x and y in a tile of w × h, or 0 if there is nothing in
// it. What is outside the picture is as the edge of it.
func pattern(px []uint32, w, h, x, y int) (p uint64) {
	if x >= w || y >= h {
		return 0
	}
	var v [64]float64
	low, high := 255., 0.
	for i := range v {
		for k := range 4 {
			c := &px[min(y+i/8*2+k/2, h-1)*w+min(x+i%8*2+k%2, w-1)]
			v[i] += brightness((*[4]byte)(unsafe.Pointer(c))[:]) / 4
		}
		low, high = min(low, v[i]), max(high, v[i])
	}
	contrast := high - low
	if contrast < flat {
		return 0
	}
	paper := 0 // which of them has more of the square
	for _, v := range v {
		if v < low+contrast*3/8 {
			paper++
		} else if v > high-contrast*3/8 {
			paper--
		}
	}
	back := low
	if paper < 0 {
		back = high
	}
	for i, v := range v { // a line of one pixel covers a half of what a bit is for
		if math.Abs(v-back) > contrast*3/8 {
			p |= 1 << i
		}
	}
	return p
}
