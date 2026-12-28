package pair

import (
	"cmp"
	"errors"
	"iter"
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
	// Load gives the pixels for one mode if Pix is nil. The encoder calls it when it
	// needs them, from several goroutines at once. That is usually once for each mode, but
	// up to three times in a long clip where much changes. It has to give the same pixels
	// every time, and nobody may change them. So the images of a clip need not all be in
	// memory: only the first is kept there, and a few others.
	Load func(mode int) ([]byte, error)
}

func (im *Image) pixels(mode int) ([]byte, error) {
	if im.Pix != nil {
		return im.Pix[mode], nil
	}
	return im.Load(mode)
}

// DefaultDepth is how many ancestors an image may need when Encode chooses.
const DefaultDepth = 4

// ErrStopped is what Encode returns when Progress has stopped it.
var ErrStopped = errors.New("pair: stopped")

// Encode packs images into one file. Every image needs one set of pixels per
// mode, and all of an image's modes share its size.
func Encode(modes []string, images []Image) ([]byte, error) {
	return Encoder{}.Encode(modes, images)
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
	if depth <= 0 {
		depth = -1
	}
	return Encoder{Space: space, Depth: depth}.Encode(modes, images)
}

// Encoder packs images like Encode, with more to say about how. The zero value does the
// same as Encode.
type Encoder struct {
	Space *ColourSpace // as in EncodeSpace
	// Depth is the limit that EncodeDepth takes, except that 0 means DefaultDepth, and -1
	// makes every image independent. There is no limit for the images of a clip after its
	// first, which build on each other.
	Depth int
	// Progress is told again and again how many of all images are done, at least once for
	// each of them. The number never gets less, and calls do not overlap. If one returns
	// false, Encode stops and returns ErrStopped.
	Progress func(done, all int) bool
}

// Encode packs images into one file.
func (e Encoder) Encode(modes []string, images []Image) ([]byte, error) {
	if e.Space != nil && *e.Space == *srgbSpace {
		e.Space = nil
	}
	if e.Depth == 0 {
		e.Depth = DefaultDepth
	}
	if len(modes) == 0 || len(modes) > maxModes || len(images) == 0 || len(images) > maxImages {
		return nil, errors.New("pair: need 1-16 modes and 1-16384 images")
	}
	h := header{modes: modes, space: e.Space}
	for _, s := range modes {
		if len(s) > 1<<12 {
			return nil, errors.New("pair: mode name too long")
		}
	}
	for _, im := range images {
		if im.W <= 0 || im.H <= 0 || im.W > maxSide || im.H > maxSide || im.W*im.H > DefaultMaxPixels || len(im.Name) > 1<<12 || len(im.Pix) != len(modes) && (im.Pix != nil || im.Load == nil) {
			return nil, errors.New("pair: bad size, name or mode count for image " + im.Name)
		}
		h.images = append(h.images, im.Name)
	}
	j := newJob(e, len(modes), images)
	if err := j.count(); err != nil {
		return nil, err
	}
	var lanes []*lane
	if j.tables != nil {
		h.colours = len(j.tables[0])
		lanes = append(lanes, newLane(j, h))
	}
	if h.colours == 0 || h.colours > 2048 { // colour numbers always win for flat artwork
		h.direct, h.colours = true, 0
		lanes = append(lanes, newLane(j, h))
	}
	// Store the pixels both ways and keep the smaller file.
	out := make([][]byte, len(lanes))
	if len(lanes) == 1 {
		j.steps[1] = 2 * len(images)
	}
	each(len(lanes), func(i int) {
		lanes[i].no = i
		out[i] = lanes[i].run()
	})
	if j.err != nil {
		return nil, j.err
	}
	var best []byte
	for i, b := range out {
		// One that is out can have come to its end before the other saw that.
		if b != nil && !j.race.out[i].Load() && (best == nil || len(b) < len(best)) {
			best = b
		}
	}
	return best, nil
}

// job is one call of Encode.
type job struct {
	Encoder
	modes  int
	images []Image
	clip   []int  // by image: which clip it is in, or -1
	later  []bool // by image: whether it is in a clip and not the first there
	clips  int
	ends   []int // by clip: its last image in the file

	// Any image can build on earlier ones, except on the later ones of a clip. So only the
	// others stay in memory: as colour numbers, or if there are too many colours for that,
	// as they are, for each mode. Of the later ones, it is just what changes.
	ids     []*plane
	pix     [][]*plane
	changes []*change
	colours palette
	tables  [][]uint32 // the colours of the numbers in each mode; nil if there are too many

	race    race
	stopped atomic.Bool
	mu      sync.Mutex
	steps   [2]int // how far each lane is: two steps for an image, one if it was read before
	read    int    // steps for reading the later images of clips
	err     error
}

func newJob(e Encoder, modes int, images []Image) *job {
	n := len(images)
	j := &job{Encoder: e, modes: modes, images: images, clip: make([]int, n), later: make([]bool, n), pix: make([][]*plane, n), ids: make([]*plane, n), changes: make([]*change, n)}
	j.colours.steps = make([]numbering, modes)
	names := make([]string, n)
	for i, im := range images {
		names[i], j.clip[i] = im.Name, -1
	}
	for k, c := range Clips(names) {
		for t, i := range c.Frames {
			j.clip[i], j.later[i] = k, t > 0
		}
		j.clips++
		j.ends = append(j.ends, slices.Max(c.Frames))
	}
	return j
}

// fail ends the job with an error, unless another one was first.
func (j *job) fail(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.err == nil {
		j.err = err
	}
	j.stopped.Store(true)
}

// step says how many steps a lane has done. It reports whether to go on.
func (j *job) step(lane, steps int) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.steps[lane] = max(j.steps[lane], steps)
	if done := (j.read + min(j.steps[0], j.steps[1])) / 2; j.err == nil && j.Progress != nil && !j.Progress(done, len(j.images)) {
		j.err = ErrStopped
		j.stopped.Store(true)
	}
	return j.err == nil
}

// load reads image i and gives a plane for each mode.
func (j *job) load(i int) ([]*plane, error) {
	im := &j.images[i]
	out := make([]*plane, j.modes)
	for m := range out {
		p, err := im.pixels(m)
		if err != nil {
			return nil, err
		}
		if len(p) != im.W*im.H*4 {
			return nil, errors.New("pair: wrong pixel count for image " + im.Name)
		}
		out[m] = &plane{im.W, im.H, packed(p)}
	}
	return out, nil
}

// ahead calls f with the place of every image, and gives what it returns in that order.
// It has the next images read meanwhile, as many as there are processors for, but not
// more than fit into 256 MB. It stops after an error.
func ahead[T any](images []Image, modes int, f func(i int) (T, error)) iter.Seq2[T, error] {
	n, size := len(images), 0
	for _, im := range images {
		size = max(size, im.W*im.H*modes)
	}
	most := max(2, min(runtime.GOMAXPROCS(0), 1<<26/max(size, 1)))
	type result struct {
		v   T
		err error
	}
	return func(yield func(T, error) bool) {
		var wg sync.WaitGroup
		defer wg.Wait()
		var queue []chan result
		for i, next := 0, 0; i < n; i++ {
			for ; next < min(i+most, n); next++ {
				at, c := next, make(chan result, 1)
				queue = append(queue, c)
				wg.Go(func() {
					v, err := f(at)
					c <- result{v, err}
				})
			}
			r := <-queue[0]
			queue = queue[1:]
			if !yield(r.v, r.err) || r.err != nil {
				return
			}
		}
	}
}

// count goes through all images for the first time and numbers their colours.
func (j *job) count() error {
	var full atomic.Bool // too many colours
	var last []*plane    // the image before
	var ids *plane       // and its numbers
	room := maxChanges
	i := 0
	for pix, err := range ahead(j.images, j.modes, func(i int) ([]*plane, error) {
		if j.later[i] && full.Load() {
			return nil, nil
		}
		return j.load(i)
	}) {
		if err != nil {
			return err
		}
		if !full.Load() {
			before := ids
			ids = j.colours.number(pix, last, ids)
			full.Store(ids == nil)
			if j.later[i] && ids != nil && room > 0 {
				j.changes[i] = newChange(before, ids)
				room -= len(j.changes[i].runs)
			}
		}
		if j.later[i] {
			j.read++
		} else {
			j.pix[i], j.ids[i] = pix, ids
		}
		last = pix
		i++
		if !j.step(0, 0) {
			return j.err
		}
	}
	if full.Load() {
		clear(j.ids)
		clear(j.changes)
		return nil
	}
	clear(j.pix)
	j.tables = j.colours.tables()
	for _, p := range j.ids {
		if p != nil {
			expand(p.pix, p.pix, j.colours.rank)
		}
	}
	return nil
}

// frames gives what a lane has to encode for each image: its colour numbers, or its
// colours in each mode.
func (l *lane) frames() iter.Seq2[[]*plane, error] {
	return func(yield func([]*plane, error) bool) {
		var ids *plane // of the image before
		i := -1
		for set, err := range ahead(l.images, l.modes, func(i int) ([]*plane, error) {
			if l.pix[i] != nil || l.ids[i] != nil || l.changes[i] != nil {
				return l.pix[i], nil
			}
			return l.load(i)
		}) {
			i++
			if err != nil {
				yield(nil, err)
				return
			}
			if l.ids[i] != nil {
				ids = l.ids[i]
			} else if l.changes[i] != nil {
				ids = l.changes[i].apply(ids, l.colours.rank)
			} else if !l.h.direct {
				if ids = l.colours.number(set, nil, nil); ids == nil {
					yield(nil, errors.New("pair: the pixels have changed for image "+l.images[i].Name))
					return
				}
			}
			if !l.h.direct {
				set = []*plane{ids}
			} else if set == nil {
				for m := range l.modes {
					set = append(set, l.shade(ids, m))
				}
			}
			if !yield(set, nil) {
				return
			}
		}
	}
}

// shade gives the colours of an image in one mode, from its colour numbers.
func (j *job) shade(ids *plane, mode int) *plane {
	p := newPlane(ids.w, ids.h)
	expand(p.pix, ids.pix, j.tables[mode])
	return p
}

// maxChanges is how many numbers of 16 bits the encoder keeps to know the later images
// of clips again. The ones after that are read again.
var maxChanges = 1 << 26

// change is what differs in an image from the one before it in the file.
type change struct {
	w, h  int
	where []op
	runs  []uint16 // the pixels there, row by row: a colour number and how often it comes
}

func newChange(last, p *plane) *change {
	have := last
	if last == nil || last.w != p.w || last.h != p.h {
		have = newPlane(p.w, p.h)
		for i := range have.pix {
			have.pix[i] = 1 << 31 // no colour has this number
		}
		if last != nil {
			have.startFrom(last)
		}
	}
	c := &change{w: p.w, h: p.h, where: patches(have, p)}
	for _, o := range c.where {
		for y := range o.r.h {
			row := p.row(o.r.y+y, o.r.x, o.r.x+o.r.w)
			for len(row) > 0 {
				n := 1
				for n < len(row) && row[n] == row[0] && n < 1<<16-1 {
					n++
				}
				c.runs = append(c.runs, uint16(row[0]), uint16(n))
				row = row[n:]
			}
		}
	}
	return c
}

// apply gives the image again, from the one before it. Its colours have other numbers
// now, by rank.
func (c *change) apply(last *plane, rank []uint32) *plane {
	p := newPlane(c.w, c.h)
	if last != nil {
		p.startFrom(last)
	}
	runs := c.runs
	for _, o := range c.where {
		for y := range o.r.h {
			row := p.row(o.r.y+y, o.r.x, o.r.x+o.r.w)
			for len(row) > 0 {
				v, n := rank[runs[0]], runs[1]
				for i := range row[:n] {
					row[i] = v
				}
				row, runs = row[n:], runs[2:]
			}
		}
	}
	return p
}

// race lets two encoders of the same images stop early once they cannot win.
type race struct {
	done [2]atomic.Int64 // the size of each finished file; the first wins a draw
	out  [2]atomic.Bool
	mu   sync.Mutex
	laps [2][]int // the size after each image, if there are clips
}

func (r *race) lost(lane, size int) bool {
	other := r.done[1-lane].Load()
	return r.out[lane].Load() || !r.out[1-lane].Load() && other > 0 && int64(size) >= other+int64(1-lane)
}

// lap notes a size after the next image. A clip can be long, so a lane gives up when it
// is far behind and has fallen back further since the first image.
func (r *race) lap(lane, size int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.laps[lane] = append(r.laps[lane], size)
	i := len(r.laps[lane]) - 1
	if i < 3 || i >= len(r.laps[1-lane]) {
		return // too early, or the other lane looks when it gets here
	}
	for a := range r.laps {
		mine, other := r.laps[a], r.laps[1-a]
		if mine[i]*4 > other[i]*5 && mine[i]-mine[0] > other[i]-other[0] && !r.out[1-a].Load() {
			r.out[a].Store(true)
		}
	}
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
	pairs  []uint64
	slots  []uint32 // open hash table of numbers plus one; zero is empty
	shift  uint
	closed bool // no pair may be added
}

// find gives the number of a pair, or maxColours if it is new and too late.
func (t *numbering) find(pair uint64) uint32 {
	if !t.closed && len(t.pairs)*2 >= len(t.slots) {
		t.slots = make([]uint32, max(1<<10, len(t.slots)*2))
		t.shift = uint(64 - bits.TrailingZeros(uint(len(t.slots))))
		for i, p := range t.pairs {
			*t.slot(p) = uint32(i + 1)
		}
	}
	s := t.slot(pair)
	if *s == 0 {
		if t.closed {
			return maxColours
		}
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

// palette gives every distinct combination of colours across the modes a number.
type palette struct {
	// The first step numbers the colours in the first mode. The next one pairs those
	// numbers with the colours in the second mode, and so on.
	steps []numbering
	rank  []uint32 // the numbers in the file, by those that number gave before tables
}

// number gives the colour numbers of an image, which come from its planes for each
// mode. Rows that repeat the image before it keep the numbers from there. It returns nil
// if there are too many combinations, or if one is new after tables.
func (t *palette) number(pix, last []*plane, ids *plane) *plane {
	p := newPlane(pix[0].w, pix[0].h)
	repeats := make([]bool, p.h)
	if last != nil && last[0].w == p.w {
		for y := range min(p.h, ids.h) {
			repeats[y] = true
			for m := 0; m < len(pix) && repeats[y]; m++ {
				repeats[y] = diffCount(pix[m].row(y, 0, p.w), last[m].row(y, 0, p.w)) == 0
			}
			if repeats[y] {
				copy(p.row(y, 0, p.w), ids.row(y, 0, p.w))
			}
		}
	}
	for y0, y1 := 0, 0; y0 < p.h; y0 = y1 {
		for y1 = y0 + 1; y1 < p.h && repeats[y1] == repeats[y0]; y1++ {
		}
		if repeats[y0] {
			continue
		}
		ids := p.pix[y0*p.w : y1*p.w]
		for m := range t.steps {
			t, pix := &t.steps[m], pix[m].pix[y0*p.w:y1*p.w]
			for j := 0; j < len(ids); {
				a, b := ids[j], pix[j]
				id := t.find(uint64(a)<<32 | uint64(b))
				if id == maxColours {
					return nil
				}
				for ; j < len(ids) && ids[j] == a && pix[j] == b; j++ {
					ids[j] = id
				}
			}
		}
		if t.rank != nil {
			expand(ids, ids, t.rank)
		}
	}
	return p
}

// tables ends the numbering and gives the colours for each mode.
func (t *palette) tables() [][]uint32 {
	modes := len(t.steps)
	n := len(t.steps[modes-1].pairs)
	colours := make([]uint32, n*modes) // by number, then mode
	for i := range n {
		id := uint32(i)
		for m := modes - 1; m >= 0; m-- {
			pair := t.steps[m].pairs[id]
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
	t.rank = make([]uint32, n)
	out := make([][]uint32, modes)
	for m := range out {
		out[m] = make([]uint32, n)
		t.steps[m].closed = true
	}
	for i, o := range order {
		t.rank[o.id] = uint32(i)
		for m := range out {
			out[m][i] = colours[int(o.id)*modes+m]
		}
	}
	return out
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

// workLimit is how many pixels a decoder may have to touch for one frame, with all of
// its ancestors. Decoders refuse files that need more.
var workLimit = 4 * DefaultMaxPixels

// recipe is one candidate way to build a frame.
type recipe struct {
	parent int
	ops    []op
}

// lane encodes all images in one of the two ways, with colour numbers or without.
type lane struct {
	*job
	no   int
	h    header
	size atomic.Int64 // of the finished parts

	// By frame. The first two are nil if nothing can build on it any more.
	planes []*plane
	models []*pixelModel // the coder's state after it
	uses   []int         // how many of the lists below have it
	depths []int
	work   []int // pixels to touch for it and its ancestors

	able   []int   // frames that any image can build on
	trails []trail // by clip, then mode: frames that the clip's next image can build on
	cache  voteCache
}

func newLane(j *job, h header) *lane {
	n, sets := len(j.images), j.clips
	if h.direct {
		n, sets = n*j.modes, sets*j.modes
	}
	h.frames = make([]frame, n)
	return &lane{job: j, h: h, planes: make([]*plane, n), models: make([]*pixelModel, n), uses: make([]int, n), depths: make([]int, n), work: make([]int, n), trails: make([]trail, sets)}
}

// run gives the file, or nil if it cannot win the race or the job has ended.
func (l *lane) run() []byte {
	table := func() {
		if !l.h.direct {
			c := newEncoder()
			t := make([][]uint32, l.modes) // as codeTables writes to it
			for m := range t {
				t[m] = slices.Clone(l.tables[m])
			}
			codeTables(c, t, l.h.colours)
			l.h.coded = c.finish()
			l.size.Add(int64(len(l.h.coded)))
		}
	}
	lost := false
	if l.clips > 0 {
		table() // before the first lap
		lost = !l.chain()
	} else if l.Depth < 0 {
		lost = !l.alone(table)
	} else {
		each(2, func(i int) {
			if i == 1 {
				table()
			} else {
				lost = !l.chain()
			}
		})
	}
	if lost || l.stopped.Load() || l.race.lost(l.no, int(l.size.Load())) {
		l.step(l.no, 2*len(l.images)-l.read)
		return nil
	}
	b := l.h.marshal()
	l.race.done[l.no].Store(int64(len(b)))
	return b
}

// alone encodes every frame as a root.
func (l *lane) alone(table func()) bool {
	per := len(l.planes) / len(l.images)
	var done atomic.Int64
	each(len(l.planes)+1, func(i int) {
		if i == len(l.planes) {
			table()
			return
		}
		if l.stopped.Load() {
			return
		}
		want := l.ids[i/per]
		if want == nil {
			want = l.pix[i/per][i%per]
		} else if l.h.direct {
			want = l.shade(want, i%per)
		}
		p := recipe{-1, []op{{code: opPatch, r: rect{0, 0, want.w, want.h}}}}
		_, coded, _ := p.encode(&l.h, nil, nil, want, nil)
		l.h.frames[i] = frame{w: want.w, h: want.h, parent: -1, ops: p.ops, coded: coded}
		l.size.Add(int64(len(coded)))
		l.step(l.no, 2*int(done.Add(1))/per)
	})
	return true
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
// finished, rather than losing the race or being stopped.
func (l *lane) chain() bool {
	i, steps := 0, 0
	for set, err := range l.frames() {
		if err != nil {
			l.fail(err)
			return false
		}
		for mode, want := range set {
			if !l.frame(i, mode, want) {
				return false
			}
		}
		if l.clips > 0 {
			l.race.lap(l.no, int(l.size.Load()))
		}
		if steps++; !l.later[i] {
			steps++
		}
		if i++; !l.step(l.no, steps) {
			return false
		}
	}
	return true
}

// frame encodes one frame in a few ways and keeps the smallest. It reports whether to
// go on.
func (l *lane) frame(image, mode int, want *plane) bool {
	i, k, size := image, l.clip[image], want.w*want.h
	if l.h.direct {
		i, k = i*l.modes+mode, k*l.modes+mode
	}
	var t *trail // of the clip that the image is in
	var wrong []int
	if k >= 0 {
		t = &l.trails[k]
		if n := len(*t); n > 0 && l.work[(*t)[n-1].frame]+3*size > workLimit {
			// Go back to images that are not as far from a root.
			for n--; n >= 0; n-- {
				if l.work[(*t)[n].frame] > workLimit/2 {
					l.drop(t, n)
				}
			}
		}
		wrong = l.compare(*t, want)
	}
	l.planes[i] = want
	var plans []recipe
	if l.later[image] && len(*t) > 0 {
		plans = l.follow(*t, wrong, want)
	} else {
		plans = plan(l.planes, i, l.able, l.depths, &l.cache)
	}
	plans = slices.DeleteFunc(plans, func(p recipe) bool { return l.reach(p, want) > workLimit })
	if len(plans) == 0 {
		plans = []recipe{{-1, []op{{code: opPatch, r: rect{0, 0, want.w, want.h}}}}}
	}
	type result struct {
		m     *pixelModel // nil if it gave up
		coded []byte
		size  int64
	}
	const never = 1 << 40 // larger than any frame
	res := make([]result, len(plans))
	var least atomic.Int64 // size of the smallest finished candidate
	least.Store(never)
	before := int(l.size.Load())
	// The last recipes are usually quickest and smallest. Finishing them
	// early lets the others stop as soon as they are too large to win.
	each(len(plans), func(k int) {
		k = len(plans) - 1 - k
		m, coded, size := plans[k].encode(&l.h, l.planes, l.models, want, func(data, size int) bool {
			if l.stopped.Load() {
				return true
			}
			if len(plans) == 1 {
				return l.race.lost(l.no, before+data)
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
		l.depths[i] = l.depths[p.parent] + 1
	}
	l.work[i] = l.reach(p, want)
	l.h.frames[i] = frame{w: want.w, h: want.h, parent: p.parent, ops: p.ops, coded: res[pick].coded}
	l.size.Add(int64(len(res[pick].coded)))
	if l.race.lost(l.no, int(l.size.Load())) {
		return false
	}
	l.models[i] = res[pick].m
	l.uses[i] = 1 // until the end of this function
	if !l.later[image] && l.depths[i] < l.Depth {
		l.able = append(l.able, i)
		l.uses[i]++
		if len(l.able) > recentFrames {
			// Drop the oldest, but keep roots longest: they suit everyone.
			drop := slices.IndexFunc(l.able, func(j int) bool { return l.depths[j] > 0 })
			if drop < 0 {
				drop = 0
			}
			l.forget(l.able[drop])
			l.able = slices.Delete(l.able, drop, drop+1)
		}
	}
	if t != nil {
		*t = append(*t, mark{i, wrong})
		l.uses[i]++
		if len(*t) > trailLength {
			l.drop(t, t.spare())
		}
		for image == l.ends[l.clip[image]] && len(*t) > 0 {
			l.drop(t, 0)
		}
	}
	l.forget(i)
	return true
}

// forget says that one list less has a frame.
func (l *lane) forget(i int) {
	if l.uses[i]--; l.uses[i] == 0 {
		l.planes[i], l.models[i] = nil, nil
	}
}

// reach counts the pixels that a decoder touches to get a frame with this recipe.
func (l *lane) reach(p recipe, want *plane) int {
	n := want.w * want.h
	if p.parent >= 0 {
		n += l.work[p.parent]
	}
	for _, o := range p.ops {
		n += o.r.w * o.r.h
	}
	return n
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
		d := wrong(planes[j], want, score)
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

// wrong counts the pixels of want that q doesn't have. It stops when there are too many.
func wrong(q, want *plane, most int) int {
	w, h := min(q.w, want.w), min(q.h, want.h)
	d := want.w*want.h - w*h
	for y := 0; y < h && d < most; y++ {
		d += diffCount(q.row(y, 0, w), want.row(y, 0, w))
	}
	return d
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
