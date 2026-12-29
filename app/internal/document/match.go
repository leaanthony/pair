package document

import (
	"math"
	"math/bits"
	"slices"
	"unsafe"
)

// A clip can be recorded once in each theme. Nothing happens at the same moment both times,
// and a cursor blinks as it likes. Twins puts the second recording together again, so that
// it goes along with the first.

// MostMatched is how many pairs of pictures Twins can look at.
const MostMatched = 1 << 26

// Twins makes, for each of some pictures, the one that shows the same in the theme of some
// others, out of these. Both are in the order of time, and all of one size. Where there is
// nothing the same, it takes what is closest.
func Twins(these, those []*Picture) []*Picture {
	n, m := len(these), len(those)
	a, b := looksOf(these), looksOf(those)
	parts := changing(a, b, (these[0].W+tileSide-1)/tileSide)
	all := slices.Concat(parts...)
	with := inOrder(drawn(a, all), drawn(b, all))

	// Things that have nothing to do with each other, as there is something between them that
	// never changes, are each taken from the moment that is right for them.
	from := make([][]int, len(parts))
	for k, part := range parts {
		p, q := drawn(a, part), drawn(b, part)
		from[k] = make([]int, n)
		spread(n, func(i int) {
			at, least := with[i], int32(math.MaxInt32)
			for j := range m {
				far := int32(j - with[i])
				if off := 8*apart(p[i], q[j]) + max(far, -far); off < least { // better, or as good and nearer
					at, least = j, off
				}
			}
			from[k][i] = at
		})
	}

	type cell struct{ part, tile, at int }
	var cells []cell // by tile
	for k, part := range parts {
		for _, s := range part {
			cells = append(cells, cell{k, s.tile, s.part})
		}
	}
	slices.SortFunc(cells, func(a, b cell) int { return a.tile - b.tile })
	mixed := map[[along * along]*tile]*tile{}
	out := make([]*Picture, n)
	for i := range out {
		base := those[with[i]]
		tiles := slices.Clone(b[with[i]].tiles)
		for rest := cells; len(rest) > 0; {
			t := rest[0].tile
			var of [along * along]*tile // where each square of it is from
			first := b[from[rest[0].part][i]].tiles[t]
			for j := range of {
				of[j] = first
			}
			same := true
			for len(rest) > 0 && rest[0].tile == t {
				of[rest[0].at] = b[from[rest[0].part][i]].tiles[t]
				same = same && of[rest[0].at] == first
				rest = rest[1:]
			}
			if tiles[t] = first; !same {
				if mixed[of] == nil {
					r := square(base.W, base.H, t)
					mixed[of] = mix(of, r.Dx(), r.Dy())
				}
				tiles[t] = mixed[of]
			}
		}
		switch {
		case slices.Equal(tiles, b[with[i]].tiles):
			out[i] = base
		case i > 0 && slices.Equal(tiles, out[i-1].tiles):
			out[i] = out[i-1]
		default:
			out[i] = &Picture{W: base.W, H: base.H, Space: base.Space, Profile: base.Profile, tiles: tiles}
		}
	}
	return out
}

// mix is a tile of w × h with squares from several.
func mix(of [along * along]*tile, w, h int) *tile {
	var all, one pixels
	px, from := all[:w*h], one[:w*h]
	for i, t := range of {
		if i == 0 || of[i-1] != t {
			t.unpack(from, w)
		}
		x := i % along * patch
		for y := i / along * patch; y < min(h, (i/along+1)*patch) && x < w; y++ {
			copy(px[y*w+x:y*w+min(x+patch, w)], from[y*w+x:])
		}
	}
	return &tile{packTile(nil, px, w)}
}

// inOrder finds, for each sketch of the first, the closest one of the second, and never goes
// back.
func inOrder(a, b []sketch) []int {
	n, m := len(a), len(b)
	back := make([]uint16, n*m) // for i with j of the others, which one is best for i-1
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
// small square: where something is drawn in it. In the other theme that is the same. And it
// has the contrast, which is about the same, as things fade in and out.
type sketch struct {
	patterns  []uint64
	contrasts []uint8
}

const (
	patch = 16 // the side of such a square. Each bit is for 2 × 2 pixels
	along = tileSide / patch
	flat  = 8 // the contrast in it, of 255, up to which it has nothing
)

// apart is how much two sketches differ. Where a square is half full, it is not sure which
// half is drawn on the other.
func apart(a, b sketch) (n int32) {
	patterns, x, y := b.patterns[:len(a.patterns)], a.contrasts[:len(a.patterns)], b.contrasts[:len(a.patterns)]
	for i, p := range a.patterns {
		if q := patterns[i]; p != q {
			d := bits.OnesCount64(p ^ q)
			n += int32(min(d, 64-d))
		}
		d := int32(x[i]) - int32(y[i])
		n += max(d, -d) / 16
	}
	return n
}

// spot is one of the small squares: the tile, and which part of it.
type spot struct{ tile, part int }

func drawn(rows []looks, at []spot) []sketch {
	out := make([]sketch, len(rows))
	spread(len(rows), func(i int) {
		out[i] = sketch{make([]uint64, len(at)), make([]uint8, len(at))}
		for k, s := range at {
			m := rows[i].marks[s.tile]
			out[i].patterns[k], out[i].contrasts[k] = m.pattern[s.part], m.contrast[s.part]
		}
	})
	return out
}

// marks are what is to be known of the small squares of a tile: their pattern, the contrast
// in them, and a number for all that they have.
type marks struct {
	pattern, sum [along * along]uint64
	contrast     [along * along]uint8
}

// looks are the tiles of a picture, and what is known of them.
type looks struct {
	tiles []*tile
	marks []*marks
}

func looksOf(pics []*Picture) []looks {
	type piece struct {
		*tile
		w, h int
	}
	known := map[piece]*marks{}
	var pieces []piece
	rows := make([]looks, len(pics))
	for i, p := range pics {
		_, tiles := p.stored()
		if tiles == nil {
			tiles = (&Film{}).Add(p.W, p.H, p.Pix()).tiles
		}
		row := looks{tiles, make([]*marks, len(tiles))}
		for j, t := range tiles {
			if i > 0 && rows[i-1].tiles[j] == t {
				row.marks[j] = rows[i-1].marks[j]
				continue
			}
			r := square(p.W, p.H, j)
			at := piece{t, r.Dx(), r.Dy()}
			if known[at] == nil {
				known[at] = new(marks)
				pieces = append(pieces, at)
			}
			row.marks[j] = known[at]
		}
		rows[i] = row
	}
	out := make([]*marks, len(pieces))
	for i, p := range pieces {
		out[i] = known[p]
	}
	spread(len(pieces), func(i int) {
		p := pieces[i]
		var all pixels
		px := all[:p.w*p.h]
		p.unpack(px, p.w)
		for j := range along * along {
			out[i].read(j, px, p.w, p.h)
		}
	})
	return rows
}

// changing are the small squares that change in one of two rows of pictures, whose tiles are so
// many in a row. Those that touch are together.
func changing(a, b []looks, cols int) (parts [][]spot) {
	wide, high := cols*along, len(a[0].tiles)/cols*along
	moves := make([]bool, wide*high)
	for i := range a[0].marks {
		for _, rows := range [][]looks{a, b} {
			was := rows[0].marks[i]
			for _, row := range rows[1:] {
				if m := row.marks[i]; m != was {
					for j := range m.sum {
						if m.sum[j] != was.sum[j] {
							moves[(i/cols*along+j/along)*wide+i%cols*along+j%along] = true
						}
					}
				}
			}
		}
	}
	for from := range moves {
		if !moves[from] {
			continue
		}
		moves[from] = false
		var part []spot
		for next := []int{from}; len(next) > 0; {
			x, y := next[0]%wide, next[0]/wide
			next = next[1:]
			part = append(part, spot{y/along*cols + x/along, y%along*along + x%along})
			for v := max(0, y-1); v <= min(high-1, y+1); v++ {
				for u := max(0, x-1); u <= min(wide-1, x+1); u++ {
					if moves[v*wide+u] {
						moves[v*wide+u] = false
						next = append(next, v*wide+u)
					}
				}
			}
		}
		parts = append(parts, part)
	}
	return parts
}

// read looks at one small square of a tile of w × h. What is outside the picture is as the
// edge of it.
func (m *marks) read(at int, px []uint32, w, h int) {
	x, y := at%along*patch, at/along*patch
	if x >= w || y >= h {
		return
	}
	var raw [patch * patch]uint32
	n := 0
	for r := y; r < min(y+patch, h); r++ {
		n += copy(raw[n:], px[r*w+x:r*w+min(x+patch, w)])
	}
	m.sum[at] = hash(unsafe.Slice((*byte)(unsafe.Pointer(&raw)), n*4))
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
	m.contrast[at] = uint8(contrast)
	if contrast < flat {
		return
	}
	// A line of one pixel covers a half of what a bit is for, and it can be a cursor that fades
	// away beside a letter.
	limit := min(contrast*3/8, strong/2)
	paper := 0 // which of low and high has more of the square
	for _, v := range v {
		if v < low+limit {
			paper++
		} else if v > high-limit {
			paper--
		}
	}
	back := low
	if paper < 0 {
		back = high
	}
	for i, v := range v {
		if math.Abs(v-back) > limit {
			m.pattern[at] |= 1 << i
		}
	}
}
