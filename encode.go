package pair

import (
	"errors"
	"runtime"
	"slices"
	"sync"
)

// Image is one picture. Pix holds 8-bit straight-alpha RGBA for every mode.
type Image struct {
	Name string
	W, H int
	Pix  [][]byte
}

// DefaultDepth is how many ancestors an image may need when Encode chooses.
const DefaultDepth = 4

// Encode packs images into one file. Every image needs one set of pixels per
// mode, and all of an image's modes share its size.
func Encode(modes []string, images []Image) ([]byte, error) {
	return EncodeDepth(modes, images, DefaultDepth)
}

// EncodeDepth is Encode with a limit on the ancestors any image may need.
// Lower limits make single images quicker to extract; 0 makes every image
// independent.
func EncodeDepth(modes []string, images []Image, depth int) ([]byte, error) {
	return EncodeSpace(nil, modes, images, depth)
}

// EncodeSpace is EncodeDepth for pixels in the given colour space. The file
// records the space, and the pixels are stored unchanged. MatchSpaces finds a
// space that suits a set of images.
func EncodeSpace(space *ColourSpace, modes []string, images []Image, depth int) ([]byte, error) {
	if space != nil && *space == *srgbSpace {
		space = nil
	}
	if len(modes) == 0 || len(modes) > maxModes || len(images) == 0 || len(images) > maxImages {
		return nil, errors.New("pair: need 1-16 modes and 1-16384 images")
	}
	h := header{modes: modes, space: space}
	var flat []*plane // image-major, one per mode
	for _, s := range modes {
		if len(s) > 1<<12 {
			return nil, errors.New("pair: mode name too long")
		}
	}
	for _, im := range images {
		if im.W <= 0 || im.H <= 0 || im.W > maxSide || im.H > maxSide || im.W*im.H > DefaultMaxPixels || len(im.Name) > 1<<12 || len(im.Pix) != len(modes) {
			return nil, errors.New("pair: bad size, name or mode count for image " + im.Name)
		}
		h.images = append(h.images, im.Name)
		for _, p := range im.Pix {
			if len(p) != im.W*im.H*4 {
				return nil, errors.New("pair: wrong pixel count for image " + im.Name)
			}
			flat = append(flat, &plane{im.W, im.H, bytesToPacked(p)})
		}
	}
	var best []byte
	if tables, planes := index(flat, len(modes)); planes != nil {
		n := len(tables[0])
		c := newEncoder()
		codeTables(c, tables, n)
		h.colours, h.coded = n, c.finish()
		best = encodeFrames(h, planes, depth)
		if n <= 2048 {
			return best, nil // flat artwork: colour numbers always win
		}
	}
	h.direct, h.coded = true, nil
	if b := encodeFrames(h, flat, depth); best == nil || len(b) < len(best) {
		best = b
	}
	return best, nil
}

// index gives every distinct combination of colours across the modes a number.
// It returns nil if there are too many combinations.
func index(flat []*plane, modes int) (tables [][]uint32, planes []*plane) {
	type key [maxModes]uint32
	ids := map[key]uint32{}
	var keys []key
	for i := 0; i < len(flat); i += modes {
		p := newPlane(flat[i].w, flat[i].h)
		var last key
		var lastID uint32
		have := false
		for j := range p.pix {
			var k key
			for m := 0; m < modes; m++ {
				k[m] = flat[i+m].pix[j]
			}
			if !have || k != last {
				id, ok := ids[k]
				if !ok {
					if len(keys) == maxColours {
						return nil, nil
					}
					id = uint32(len(keys))
					ids[k] = id
					keys = append(keys, k)
				}
				last, lastID, have = k, id, true
			}
			p.pix[j] = lastID
		}
		planes = append(planes, p)
	}
	// Sorting by colour makes neighbouring entries similar and cheap to store.
	order := make([]uint32, len(keys))
	for i := range order {
		order[i] = uint32(i)
	}
	slices.SortFunc(order, func(a, b uint32) int {
		for m := 0; m < modes; m++ {
			x, y := byteSwap(keys[a][m]), byteSwap(keys[b][m])
			if x < y {
				return -1
			} else if x > y {
				return 1
			}
		}
		return 0
	})
	rank := make([]uint32, len(keys))
	tables = make([][]uint32, modes)
	for m := range tables {
		tables[m] = make([]uint32, len(keys))
	}
	for i, o := range order {
		rank[o] = uint32(i)
		for m := range tables {
			tables[m][i] = keys[o][m]
		}
	}
	for _, p := range planes {
		expand(p.pix, p.pix, rank)
	}
	return tables, planes
}

func byteSwap(v uint32) uint32 { return v<<24 | v>>8&255<<16 | v>>16&255<<8 | v>>24 }

func (m *pixelModel) clone() *pixelModel {
	n := *m
	n.lit, n.hash, n.w = slices.Clone(m.lit), slices.Clone(m.hash), slices.Clone(m.w)
	n.tw, n.tn = slices.Clone(m.tw), slices.Clone(m.tn)
	if m.colour != nil {
		k := *m.colour
		k.h, k.w = slices.Clone(k.h), slices.Clone(k.w)
		n.colour = &k
	}
	return &n
}

// recentFrames is how far back the encoder looks for a parent. It also bounds
// memory, because every possible parent keeps its coder state.
const recentFrames = 48

// recipe is one candidate way to build a frame.
type recipe struct {
	parent int
	ops    []op
}

// encodeFrames tries a few ways to build each frame and keeps the smallest.
func encodeFrames(h header, planes []*plane, depth int) []byte {
	depths := make([]int, len(planes))
	models := make([]*pixelModel, len(planes)) // state after each possible parent
	var cache voteCache
	var able []int // frames that may become parents
	for i, want := range planes {
		plans := plan(planes, i, able, depths, &cache)
		type result struct {
			m     *pixelModel
			coded []byte
			size  int
		}
		res := make([]result, len(plans))
		encode := func(k int) {
			p := plans[k]
			var m *pixelModel
			canvas, inter := newPlane(want.w, want.h), false
			if p.parent < 0 {
				m = newPixelModel(h.direct, h.colours)
			} else {
				m = models[p.parent].clone()
			}
			c := newEncoder()
			size := 0 // includes a rough header cost for each operation
			for _, o := range p.ops {
				switch o.code {
				case opBase:
					canvas.startFrom(planes[p.parent])
					inter = true
					size++
				case opCopy:
					canvas.copyFrom(planes[p.parent], o)
					inter = true
					size += 11
				case opPatch:
					m.patch(c, canvas, want.pix, o.r, inter)
					size += 8
				}
			}
			b := c.finish()
			res[k] = result{m, b, size + len(b)}
		}
		// There are at most four candidates. Use the caller for one share of
		// the work, and avoid spawning workers on a single scheduler slot.
		workers := min(len(plans), runtime.GOMAXPROCS(0), runtime.NumCPU())
		if workers == 1 {
			for k := range plans {
				encode(k)
			}
		} else {
			work := func(start int) {
				for k := start; k < len(plans); k += workers {
					encode(k)
				}
			}
			var wg sync.WaitGroup
			for k := 1; k < workers; k++ {
				wg.Go(func() { work(k) })
			}
			work(0)
			wg.Wait()
		}
		// A root can be read on its own, so it wins unless it costs over 5% more.
		pick := 0
		for k := range res {
			if res[k].size < res[pick].size {
				pick = k
			}
		}
		if plans[0].parent < 0 && res[0].size*20 <= res[pick].size*21 {
			pick = 0
		}
		p := plans[pick]
		if p.parent >= 0 {
			depths[i] = depths[p.parent] + 1
		}
		h.frames = append(h.frames, frame{w: want.w, h: want.h, parent: p.parent, ops: p.ops, coded: res[pick].coded})
		if depths[i] < depth {
			models[i] = res[pick].m
			able = append(able, i)
			if len(able) > recentFrames {
				// Drop the oldest, but keep roots longest: they suit everyone.
				drop := slices.IndexFunc(able, func(j int) bool { return depths[j] > 0 })
				if drop < 0 {
					drop = 0
				}
				models[able[drop]] = nil
				able = slices.Delete(able, drop, drop+1)
			}
		}
	}
	return h.marshal()
}

// plan lists candidate recipes for frame i. A root, if offered, comes first.
func plan(planes []*plane, i int, able, depths []int, cache *voteCache) []recipe {
	want := planes[i]
	whole := []op{{code: opPatch, r: rect{0, 0, want.w, want.h}}}
	if len(able) == 0 {
		return []recipe{{-1, whole}}
	}
	// Start from the frame that already has the most pixels right, leaning
	// towards those nearer a root.
	ref, least, score := -1, 0, int(^uint(0)>>1)
	for k := len(able) - 1; k >= 0; k-- {
		j := able[k]
		q := planes[j]
		w, h := min(q.w, want.w), min(q.h, want.h)
		d := want.w*want.h - w*h
		for y := 0; y < h && d < score; y++ {
			d += diffCount(q.row(y, 0, w), want.row(y, 0, w))
		}
		if s := d + d*depths[j]/10 + 64*depths[j]; s < score {
			ref, least, score = j, d, s
		}
	}
	base := op{code: opBase}
	canvas := newPlane(want.w, want.h)
	canvas.startFrom(planes[ref])
	var out []recipe
	if least > want.w*want.h/4 {
		out = append(out, recipe{-1, whole}, recipe{ref, whole})
	}
	out = append(out, recipe{ref, append([]op{base}, patches(canvas, want)...)})
	if least > 256 {
		if copies := findCopies(canvas, planes[ref], want, cache); len(copies) > 0 {
			out = append(out, recipe{ref, append(append([]op{base}, copies...), patches(canvas, want)...)})
		}
	}
	return out
}

// bounds returns the smallest rectangle inside r holding every wrong pixel.
func bounds(a, b *plane, r rect) (rect, bool) {
	x0, x1, y0, y1 := r.x+r.w, r.x, -1, 0
	for y := r.y; y < r.y+r.h; y++ {
		p, q := a.row(y, r.x, r.x+r.w), b.row(y, r.x, r.x+r.w)
		if diffCount(p, q) == 0 {
			continue
		}
		if y0 < 0 {
			y0 = y
		}
		y1 = y + 1
		i, j := 0, r.w-1
		for p[i] == q[i] {
			i++
		}
		for p[j] == q[j] {
			j--
		}
		x0, x1 = min(x0, r.x+i), max(x1, r.x+j+1)
	}
	if y0 < 0 {
		return rect{}, false
	}
	return rect{x0, y0, x1 - x0, y1 - y0}, true
}

// patches covers every wrong pixel with a few rectangles.
func patches(have, want *plane) []op {
	const gapY, gapX = 16, 64
	var out []op
	add := func(y0, y1 int) {
		b, ok := bounds(have, want, rect{0, y0, want.w, y1 - y0})
		if !ok {
			return
		}
		used := make([]bool, b.w)
		for y := b.y; y < b.y+b.h; y++ {
			p, q := have.row(y, b.x, b.x+b.w), want.row(y, b.x, b.x+b.w)
			for x := range p {
				if p[x] != q[x] {
					used[x] = true
				}
			}
		}
		start, last := 0, 0
		for x := 1; x <= b.w; x++ {
			if x < b.w && !used[x] {
				continue
			}
			if x == b.w || x-last > gapX {
				r, _ := bounds(have, want, rect{b.x + start, b.y, last + 1 - start, b.h})
				out = append(out, op{code: opPatch, r: r})
				start = x
			}
			last = x
		}
	}
	first, last := -1, 0
	for y := 0; y < want.h; y++ {
		if diffCount(have.row(y, 0, want.w), want.row(y, 0, want.w)) == 0 {
			continue
		}
		if first >= 0 && y-last > gapY {
			add(first, last+1)
			first = y
		} else if first < 0 {
			first = y
		}
		last = y
	}
	if first >= 0 {
		add(first, last+1)
	}
	return out
}

type shift struct{ dx, dy int }

// findCopies looks for content that moved between src and want, and applies
// each move it finds to canvas.
func findCopies(canvas, src, want *plane, cache *voteCache) []op {
	var out []op
	for len(out) < 8 {
		area, ok := bounds(canvas, want, rect{0, 0, want.w, want.h})
		if !ok {
			break
		}
		var best op
		gain := 0
		for _, s := range vote(canvas, src, want, area, cache) {
			if r, g := bestRect(canvas, src, want, area, s); g > gain {
				gain = g
				best = op{code: opCopy, sx: r.x - s.dx, sy: r.y - s.dy, r: r}
			}
		}
		if gain < 128 {
			break
		}
		canvas.copyFrom(src, best)
		out = append(out, best)
	}
	return out
}

// Source planes never change. Keep only the most recent index so repeated
// searches for moves can reuse it without retaining one map per frame.
type voteCache struct {
	src  *plane
	seen map[uint32]int32
}

const voteWidth, voteHeight = 8, 4

func voteHash(p *plane, x, y int) (uint32, bool) {
	h, first, flat := uint32(0), p.pix[y*p.w+x], true
	for j := 0; j < voteHeight; j++ {
		for _, v := range p.row(y+j, x, x+voteWidth) {
			h = (h ^ v) * 0x9E3779B1
			h ^= h >> 15
			flat = flat && v == first
		}
	}
	return h, !flat
}

func (cache *voteCache) index(src *plane) map[uint32]int32 {
	if cache.src == src {
		return cache.seen
	}
	seen := make(map[uint32]int32)
	cache.src, cache.seen = src, seen
	for y := 0; y+voteHeight <= src.h; y++ {
		for x := 0; x+voteWidth <= src.w; x++ {
			h, ok := voteHash(src, x, y)
			if !ok {
				// The window is flat. It stays flat as long as each new
				// column matches, so skip those windows without hashing.
				v := src.pix[y*src.w+x]
				for x+voteWidth < src.w {
					i := y*src.w + x + voteWidth
					if src.pix[i] != v || src.pix[i+src.w] != v ||
						src.pix[i+2*src.w] != v || src.pix[i+3*src.w] != v {
						break
					}
					x++
				}
				continue
			}
			if _, dup := seen[h]; dup {
				seen[h] = -1
			} else {
				seen[h] = int32(y*src.w + x)
			}
		}
	}
	return seen
}

// vote finds likely moves: small textured blocks that occur exactly once in
// src and turn up elsewhere in want all vote for how far they travelled.
func vote(canvas, src, want *plane, area rect, cache *voteCache) []shift {
	seen := cache.index(src)
	votes := map[shift]int{}
	for y := area.y; y+voteHeight <= area.y+area.h; y += 2 {
		for x := area.x; x+voteWidth <= area.x+area.w; x++ {
			if i := y*want.w + x; canvas.pix[i] == want.pix[i] {
				continue
			}
			if h, ok := voteHash(want, x, y); ok {
				if at, found := seen[h]; found && at >= 0 {
					votes[shift{x - int(at)%src.w, y - int(at)/src.w}]++
				}
			}
		}
	}
	delete(votes, shift{})
	var top []shift
	for s := range votes {
		top = append(top, s)
	}
	slices.SortFunc(top, func(a, b shift) int {
		if d := votes[b] - votes[a]; d != 0 {
			return d
		}
		if a.dy != b.dy {
			return a.dy - b.dy
		}
		return a.dx - b.dx
	})
	return top[:min(len(top), 6)]
}

// bestRect finds the rectangle where applying the move fixes the most pixels,
// net of any it breaks.
func bestRect(canvas, src, want *plane, area rect, s shift) (rect, int) {
	x0, x1 := max(area.x, s.dx), min(area.x+area.w, src.w+s.dx)
	y0, y1 := max(area.y, s.dy), min(area.y+area.h, src.h+s.dy)
	if x0 >= x1 || y0 >= y1 {
		return rect{}, 0
	}
	gain := 0
	for range 3 {
		rows := make([]int, y1-y0)
		for i := range rows {
			y := y0 + i
			w := want.row(y, x0, x1)
			rows[i] = diffCount(canvas.row(y, x0, x1), w) - diffCount(src.row(y-s.dy, x0-s.dx, x1-s.dx), w)
		}
		a, b, g := bestRun(rows)
		if g <= gain {
			break
		}
		y0, y1 = y0+a, y0+b
		cols := make([]int, x1-x0)
		for y := y0; y < y1; y++ {
			w, p, q := want.row(y, x0, x1), canvas.row(y, x0, x1), src.row(y-s.dy, x0-s.dx, x1-s.dx)
			for i := range cols {
				if p[i] != w[i] {
					cols[i]++
				}
				if q[i] != w[i] {
					cols[i]--
				}
			}
		}
		a, b, gain = bestRun(cols)
		x0, x1 = x0+a, x0+b
	}
	return rect{x0, y0, x1 - x0, y1 - y0}, gain
}

// bestRun returns the consecutive run with the largest sum.
func bestRun(v []int) (from, to, sum int) {
	cur, start := 0, 0
	for i, x := range v {
		if cur <= 0 {
			cur, start = 0, i
		}
		if cur += x; cur > sum {
			from, to, sum = start, i+1, cur
		}
	}
	return
}
