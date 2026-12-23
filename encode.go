package pair

import (
	"cmp"
	"errors"
	"math/bits"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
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
	tables, planes := index(flat, len(modes))
	h.direct = planes == nil
	if h.direct {
		return encodeFrames(h, flat, nil, depth, new(race), 0), nil
	}
	n := len(tables[0])
	h.colours = n
	if n <= 2048 {
		return encodeFrames(h, planes, tables, depth, new(race), 0), nil // flat artwork: colour numbers always win
	}
	// Store the pixels both ways and keep the smaller file.
	d := h
	d.direct, d.colours = true, 0
	var out [2][]byte
	var r race
	each(2, func(i int) {
		if i == 0 {
			out[0] = encodeFrames(h, planes, tables, depth, &r, 0)
		} else {
			out[1] = encodeFrames(d, flat, nil, depth, &r, 1)
		}
	})
	if out[0] == nil || out[1] != nil && len(out[1]) < len(out[0]) {
		return out[1], nil
	}
	return out[0], nil
}

// race lets two encoders of the same images stop early once they cannot win.
// It holds the size of each finished file. The first wins a draw.
type race struct{ done [2]atomic.Int64 }

func (r *race) lost(lane, size int) bool {
	other := r.done[1-lane].Load()
	return other > 0 && int64(size) >= other+int64(1-lane)
}

// each calls f(0) to f(n-1). They start in that order, and several run at once if
// there are processors for it.
func each(n int, f func(i int)) {
	workers := min(n, runtime.GOMAXPROCS(0), runtime.NumCPU())
	if workers <= 1 {
		for i := range n {
			f(i)
		}
		return
	}
	var next atomic.Int64
	work := func() {
		for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
			f(i)
		}
	}
	var wg sync.WaitGroup
	for range workers - 1 {
		wg.Go(work)
	}
	work()
	wg.Wait()
}

// hashSeed helps to choose places in the hash tables below. It is different in
// every process, so nobody can make a picture that crowds a table and takes
// minutes to pack. It does not change what the tables find, or the file.
var hashSeed = rand.Uint64() | 1

// numbering gives each distinct pair of numbers a number, in order of arrival.
type numbering struct {
	pairs []uint64
	slots []uint32 // open hash table of numbers plus one; zero is empty
	shift uint
}

func (t *numbering) find(pair uint64) uint32 {
	if len(t.pairs)*2 >= len(t.slots) {
		t.slots = make([]uint32, max(1<<10, len(t.slots)*2))
		t.shift = uint(64 - bits.TrailingZeros(uint(len(t.slots))))
		for i, p := range t.pairs {
			*t.slot(p) = uint32(i + 1)
		}
	}
	s := t.slot(pair)
	if *s == 0 {
		t.pairs = append(t.pairs, pair)
		*s = uint32(len(t.pairs))
	}
	return *s - 1
}

// slot returns where a pair is, or the empty slot where it belongs.
func (t *numbering) slot(pair uint64) *uint32 {
	mask := uint64(len(t.slots) - 1)
	for i := pair * hashSeed >> t.shift; ; i++ {
		s := &t.slots[i&mask]
		if *s == 0 || t.pairs[*s-1] == pair {
			return s
		}
	}
}

// index gives every distinct combination of colours across the modes a number.
// It returns nil if there are too many combinations.
func index(flat []*plane, modes int) (tables [][]uint32, planes []*plane) {
	// Number the combinations for the first mode, then pair those numbers with
	// the colours of the next mode, and so on.
	steps := make([]numbering, modes)
	for i := 0; i < len(flat); i += modes {
		p := newPlane(flat[i].w, flat[i].h)
		// Rows that repeat the image before keep its numbers.
		repeats := make([]bool, p.h)
		if i > 0 && flat[i-modes].w == p.w {
			q := planes[len(planes)-1]
			for y := range min(p.h, q.h) {
				repeats[y] = true
				for m := 0; m < modes && repeats[y]; m++ {
					repeats[y] = diffCount(flat[i+m].row(y, 0, p.w), flat[i+m-modes].row(y, 0, p.w)) == 0
				}
				if repeats[y] {
					copy(p.row(y, 0, p.w), q.row(y, 0, p.w))
				}
			}
		}
		for y0, y1 := 0, 0; y0 < p.h; y0 = y1 {
			for y1 = y0 + 1; y1 < p.h && repeats[y1] == repeats[y0]; y1++ {
			}
			if repeats[y0] {
				continue
			}
			for m := range steps {
				t, ids := &steps[m], p.pix[y0*p.w:y1*p.w]
				pix := flat[i+m].pix[y0*p.w : y1*p.w]
				for j := 0; j < len(ids); {
					a, b := ids[j], pix[j]
					id := t.find(uint64(a)<<32 | uint64(b))
					if id == maxColours {
						return nil, nil
					}
					for ; j < len(ids) && ids[j] == a && pix[j] == b; j++ {
						ids[j] = id
					}
				}
			}
		}
		planes = append(planes, p)
	}
	n := len(steps[modes-1].pairs)
	colours := make([]uint32, n*modes) // by number, then mode
	for i := range n {
		id := uint32(i)
		for m := modes - 1; m >= 0; m-- {
			pair := steps[m].pairs[id]
			colours[i*modes+m], id = uint32(pair), uint32(pair>>32)
		}
	}
	// Sorting by colour makes neighbouring entries similar and cheap to store.
	type entry struct {
		key uint64 // colours in the first two modes
		id  uint32
	}
	order := make([]entry, n)
	for i := range order {
		c := colours[i*modes:][:modes]
		k := uint64(byteSwap(c[0])) << 32
		if modes > 1 {
			k |= uint64(byteSwap(c[1]))
		}
		order[i] = entry{k, uint32(i)}
	}
	slices.SortFunc(order, func(a, b entry) int {
		if a.key != b.key || modes <= 2 {
			return cmp.Compare(a.key, b.key)
		}
		for m := 2; m < modes; m++ {
			if c := cmp.Compare(byteSwap(colours[int(a.id)*modes+m]), byteSwap(colours[int(b.id)*modes+m])); c != 0 {
				return c
			}
		}
		return 0
	})
	rank := make([]uint32, n)
	tables = make([][]uint32, modes)
	for m := range tables {
		tables[m] = make([]uint32, n)
	}
	for i, o := range order {
		rank[o.id] = uint32(i)
		for m := range tables {
			tables[m][i] = colours[int(o.id)*modes+m]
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
	hash, tw, tn := *m.hash, *m.tw, *m.tn
	n.lit, n.w = slices.Clone(m.lit), slices.Clone(m.w)
	n.hash, n.tw, n.tn = &hash, &tw, &tn
	if m.colour != nil {
		k := *m.colour
		h := *k.h
		k.h, k.w = &h, slices.Clone(k.w)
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

// encodeFrames tries a few ways to build each frame and keeps the smallest. It
// returns nil if the file cannot win the race.
func encodeFrames(h header, planes []*plane, tables [][]uint32, depth int, r *race, lane int) []byte {
	h.frames = make([]frame, len(planes))
	var size atomic.Int64 // of the finished parts
	table := func() {
		if tables != nil {
			c := newEncoder()
			codeTables(c, tables, h.colours)
			h.coded = c.finish()
			size.Add(int64(len(h.coded)))
		}
	}
	lost := false
	if depth <= 0 {
		// Every frame stands alone.
		each(len(planes)+1, func(i int) {
			if i == len(planes) {
				table()
				return
			}
			want := planes[i]
			p := recipe{-1, []op{{code: opPatch, r: rect{0, 0, want.w, want.h}}}}
			_, coded, _ := p.encode(&h, planes, nil, want, nil)
			h.frames[i] = frame{w: want.w, h: want.h, parent: -1, ops: p.ops, coded: coded}
			size.Add(int64(len(coded)))
		})
	} else {
		each(2, func(i int) {
			if i == 1 {
				table()
			} else {
				lost = !chain(&h, planes, depth, &size, r, lane)
			}
		})
	}
	if lost || r.lost(lane, int(size.Load())) {
		return nil
	}
	b := h.marshal()
	r.done[lane].Store(int64(len(b)))
	return b
}

// encode builds want from this recipe. It gives up, returning a nil model, when
// stop says so. It is given the least that the data and the whole frame can take.
func (p recipe) encode(h *header, planes []*plane, models []*pixelModel, want *plane, stop func(data, size int) bool) (*pixelModel, []byte, int) {
	var m *pixelModel
	canvas, inter := newPlane(want.w, want.h), false
	if p.parent < 0 {
		m = newPixelModel(h.direct, h.colours)
	} else {
		m = models[p.parent].clone()
	}
	c := newEncoder()
	size := 0 // includes a rough header cost for each operation
	if stop != nil {
		c.stop = func() bool { n := c.sure(); return stop(n, size+n) }
	}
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
			if !m.patch(c, canvas, want.pix, o.r, inter) {
				return nil, nil, 0
			}
			size += 8
		}
	}
	b := c.finish()
	return m, b, size + len(b)
}

// chain encodes frames that may build on each other. It reports whether it
// finished, rather than losing the race.
func chain(h *header, planes []*plane, depth int, done *atomic.Int64, r *race, lane int) bool {
	depths := make([]int, len(planes))
	models := make([]*pixelModel, len(planes)) // state after each possible parent
	var cache voteCache
	var able []int // frames that may become parents
	for i, want := range planes {
		plans := plan(planes, i, able, depths, &cache)
		type result struct {
			m     *pixelModel // nil if it gave up
			coded []byte
			size  int64
		}
		const never = 1 << 40 // larger than any frame
		res := make([]result, len(plans))
		var least atomic.Int64 // size of the smallest finished candidate
		least.Store(never)
		before := int(done.Load())
		// The last recipes are usually quickest and smallest. Finishing them
		// early lets the others stop as soon as they are too large to win.
		each(len(plans), func(k int) {
			k = len(plans) - 1 - k
			m, coded, size := plans[k].encode(h, planes, models, want, func(data, size int) bool {
				if len(plans) == 1 {
					return r.lost(lane, before+data)
				}
				if k == 0 && plans[0].parent < 0 {
					return int64(size)*20 > least.Load()*21 // see below
				}
				return int64(size) > least.Load()
			})
			got := result{m, coded, int64(size)}
			if m == nil {
				got.size = never
			}
			res[k] = got
			for old := least.Load(); got.size < old && !least.CompareAndSwap(old, got.size); old = least.Load() {
			}
		})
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
		if res[pick].m == nil {
			return false
		}
		p := plans[pick]
		if p.parent >= 0 {
			depths[i] = depths[p.parent] + 1
		}
		h.frames[i] = frame{w: want.w, h: want.h, parent: p.parent, ops: p.ops, coded: res[pick].coded}
		done.Add(int64(len(res[pick].coded)))
		if r.lost(lane, int(done.Load())) {
			return false
		}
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
	return true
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
		shifts := vote(canvas, src, want, area, cache)
		var found [6]struct {
			r    rect
			gain int
		}
		each(len(shifts), func(i int) { found[i].r, found[i].gain = bestRect(canvas, src, want, area, shifts[i]) })
		for i, s := range shifts {
			if r := found[i].r; found[i].gain > gain {
				gain = found[i].gain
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

const voteWidth, voteHeight = 8, 4

// windows hashes every 8x4 window of a plane. The hash rolls along each row, so
// a window takes a few steps instead of one for each of its pixels.
type windows struct {
	p    *plane
	rows [voteHeight]windowRow
	out  []window
}

type windowRow struct {
	y    int
	hash []uint64 // of the 8 pixels from each position
	end  []int32  // where the run of equal pixels at each position ends
}

type window struct {
	hash uint64
	x    int
}

const (
	voteRow    = 0x9E3779B97F4A7C15
	voteColumn = 0xC2B2AE3D27D4EB4F
	voteFinal  = 0xD6E8FEB86659FD93
)

// voteLeave is voteRow to the power of voteWidth.
var voteLeave = func() uint64 {
	v := uint64(1)
	for range voteWidth {
		v *= voteRow
	}
	return v
}()

func (s *windows) use(p *plane) {
	s.p = p
	for i := range s.rows {
		r := &s.rows[i]
		r.y = -1
		if len(r.hash) < p.w {
			r.hash, r.end = make([]uint64, p.w), make([]int32, p.w)
		}
	}
}

func (s *windows) row(y int) *windowRow {
	r := &s.rows[y%voteHeight]
	if r.y == y {
		return r
	}
	r.y = y
	px := s.p.row(y, 0, s.p.w)
	ends, end, next := r.end[:len(px)], int32(len(px)), px[len(px)-1]
	for x := len(px) - 1; x >= 0; x-- {
		if px[x] != next {
			end, next = int32(x+1), px[x]
		}
		ends[x] = end
	}
	h := uint64(0)
	for _, v := range px[:voteWidth] {
		h = h*voteRow + uint64(v)
	}
	r.hash[0] = h
	in, hash := px[voteWidth:], r.hash[1:]
	hash, px = hash[:len(in)], px[:len(in)]
	for x, v := range in {
		h = h*voteRow + uint64(v) - uint64(px[x])*voteLeave
		hash[x] = h
	}
	return r
}

// scan lists the windows with their top row at y that are not all one value.
func (s *windows) scan(y int) []window {
	s.out = s.out[:0]
	p, n := s.p, s.p.w-voteWidth+1
	if n <= 0 {
		return nil
	}
	a, b, c, d := s.row(y), s.row(y+1), s.row(y+2), s.row(y+3)
	for x := 0; x < n; x++ {
		if v := p.pix[y*p.w+x]; v == p.pix[(y+1)*p.w+x] && v == p.pix[(y+2)*p.w+x] && v == p.pix[(y+3)*p.w+x] {
			if end := int(min(a.end[x], b.end[x], c.end[x], d.end[x])); end >= x+voteWidth {
				x = end - voteWidth // every window up to here is flat too
				continue
			}
		}
		h := ((a.hash[x]*voteColumn+b.hash[x])*voteColumn+c.hash[x])*voteColumn + d.hash[x]
		s.out = append(s.out, window{(h ^ h>>32) * voteFinal, x})
	}
	return s.out
}

// places records where each window was seen. A slot holds 35 bits of the hash
// above 29 bits of position plus one; all ones means several positions.
type places struct {
	slots []uint64
	used  int
	shift uint
}

const several = 1<<29 - 1

func (t *places) reset() {
	clear(t.slots)
	t.used = 0
}

func (t *places) slot(hash uint64) *uint64 {
	mask := uint64(len(t.slots) - 1)
	for i := hash * hashSeed >> t.shift; ; i++ {
		if s := &t.slots[i&mask]; *s == 0 || *s&^several == hash {
			return s
		}
	}
}

func (t *places) add(hash uint64, at int) {
	if t.used*2 >= len(t.slots) {
		old := t.slots
		t.slots = make([]uint64, max(1<<12, len(old)*2))
		t.shift = uint(64 - bits.TrailingZeros(uint(len(t.slots))))
		for _, v := range old {
			if v != 0 {
				*t.slot(v &^ several) = v
			}
		}
	}
	hash &^= several
	if s := t.slot(hash); *s == 0 {
		*s = hash | uint64(at+1)
		t.used++
	} else {
		*s |= several
	}
}

// find returns the only position of a window, or -1.
func (t *places) find(hash uint64) int {
	if at := *t.slot(hash &^ several) & several; at != several {
		return int(at) - 1
	}
	return -1
}

// move says that the windows from x0 up to x1 all appear once in the source, at
// the same distance.
type move struct {
	x0, x1 int
	by     shift
}

// voteCache keeps what was learned about the last source and wanted planes,
// because the search for moves looks at them several times.
type voteCache struct {
	src, want *plane
	seen      places
	from, to  windows
	rows      [][2]int // by row of want: which moves start there; zero if not known yet
	moves     []move
}

func (cache *voteCache) use(src, want *plane) {
	if cache.src == src && cache.want == want {
		return
	}
	if cache.src != src {
		cache.src = src
		cache.seen.reset()
		cache.from.use(src)
		for y := 0; y+voteHeight <= src.h; y++ {
			for _, w := range cache.from.scan(y) {
				cache.seen.add(w.hash, y*src.w+w.x)
			}
		}
	}
	cache.want = want
	cache.to.use(want)
	cache.moves = append(cache.moves[:0], move{}) // so that no list starts at zero
	cache.rows = append(cache.rows[:0], make([][2]int, want.h)...)
}

func (cache *voteCache) row(y int) []move {
	r := &cache.rows[y]
	if r[0] == 0 {
		r[0] = len(cache.moves)
		if cache.seen.used > 0 {
			for _, w := range cache.to.scan(y) {
				at := cache.seen.find(w.hash)
				if at < 0 {
					continue
				}
				by := shift{w.x - at%cache.src.w, y - at/cache.src.w}
				if n := len(cache.moves); n > r[0] && cache.moves[n-1].x1 == w.x && cache.moves[n-1].by == by {
					cache.moves[n-1].x1++
				} else {
					cache.moves = append(cache.moves, move{w.x, w.x + 1, by})
				}
			}
		}
		r[1] = len(cache.moves)
	}
	return cache.moves[r[0]:r[1]]
}

// vote finds likely moves: small textured blocks that occur exactly once in
// src and turn up elsewhere in want all vote for how far they travelled.
func vote(canvas, src, want *plane, area rect, cache *voteCache) []shift {
	cache.use(src, want)
	votes := map[shift]int{}
	for y := area.y; y+voteHeight <= area.y+area.h; y += 2 {
		for _, m := range cache.row(y) {
			x0, x1 := max(m.x0, area.x), min(m.x1, area.x+area.w-voteWidth+1)
			if x0 >= x1 || m.by == (shift{}) {
				continue
			}
			if n := diffCount(canvas.row(y, x0, x1), want.row(y, x0, x1)); n > 0 {
				votes[m.by] += n
			}
		}
	}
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
			w, p, q = w[:len(cols)], p[:len(cols)], q[:len(cols)]
			for i := range cols {
				cols[i] += int(b2u(p[i] != w[i])) - int(b2u(q[i] != w[i]))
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
