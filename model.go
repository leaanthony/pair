package pair

// This file holds the entropy coder and the pixel model. Encoding and decoding
// share nearly all of it, so that they cannot drift apart. The exceptions are
// readTree and the second half of flat, which only decode: they are faster with
// the coder's state in local variables.

const (
	probBits  = 22
	probLimit = 255
	tableBits = 16
)

// prob is an adaptive estimate that the next bit is 1. It learns quickly at
// first and settles as it sees more bits.
type prob uint32

var recip = func() (t [probLimit + 1]uint32) {
	for i := range t {
		t[i] = uint32(131072 / (2*i + 3))
	}
	return
}()

func initProbs(p []prob) {
	for i := range p {
		p[i] = 1 << (probBits - 1 + 8)
	}
}

// coder is a binary range coder (LZMA-style carry handling).
type coder struct {
	enc bool
	rng uint32

	// encoder
	low   uint64
	cache byte
	pend  int
	out   []byte
	stop  func() bool // asked now and then whether to give up

	// decoder
	code uint32
	in   []byte
	pos  int
}

func newEncoder() *coder { return &coder{enc: true, rng: 0xffffffff, pend: 1} }

func newDecoder(in []byte) *coder {
	c := &coder{rng: 0xffffffff, in: in}
	for i := 0; i < 4; i++ {
		c.code = c.code<<8 | uint32(c.next())
	}
	return c
}

// next returns the next input byte, or zero past the end.
func (c *coder) next() byte {
	var b byte
	if c.pos < len(c.in) {
		b = c.in[c.pos]
	}
	c.pos++
	return b
}

func (c *coder) shiftLow() {
	if uint32(c.low) < 0xff000000 || c.low>>32 != 0 {
		b, carry := c.cache, byte(c.low>>32)
		for ; c.pend > 0; c.pend-- {
			c.out = append(c.out, b+carry)
			b = 0xff
		}
		c.cache = byte(c.low >> 24)
	}
	c.pend++
	c.low = (c.low & 0x00ffffff) << 8
}

// sure returns the least bytes that finish can return.
func (c *coder) sure() int {
	n := len(c.out)
	for n > 1 && c.out[n-1] == 0 {
		n--
	}
	return max(n-1, 0)
}

func (c *coder) finish() []byte {
	for i := 0; i < 5; i++ {
		c.shiftLow()
	}
	// The first byte is always zero, and decoders read zeros past the end.
	out := c.out[1:]
	for len(out) > 0 && out[len(out)-1] == 0 {
		out = out[:len(out)-1]
	}
	return out
}

// raw codes one binary decision given q/32768, the chance of a 1. When
// encoding, b is the bit to write; when decoding, b is ignored. The coded bit
// is returned either way.
func (c *coder) raw(q, b uint32) uint32 {
	bound := (c.rng >> 15) * q
	if !c.enc {
		b = 0
		if c.code < bound {
			b = 1
		}
	}
	if b != 0 {
		c.rng = bound
	} else {
		if c.enc {
			c.low += uint64(bound)
		} else {
			c.code -= bound
		}
		c.rng -= bound
	}
	for c.rng < 1<<24 {
		c.rng <<= 8
		if c.enc {
			c.shiftLow()
		} else {
			c.code = c.code<<8 | uint32(c.next())
		}
	}
	return b
}

func (p *prob) learn(b uint32) {
	if b != 0 {
		p.up()
	} else {
		p.down()
	}
}

func (p *prob) up() {
	x := uint32(*p)
	n, v := x&255, x>>8
	x += uint32(uint64((1<<probBits)-1-v)*uint64(recip[n])>>16) << 8
	if n < probLimit {
		x++
	}
	*p = prob(x)
}

func (p *prob) down() {
	x := uint32(*p)
	n, v := x&255, x>>8
	x -= uint32(uint64(v)*uint64(recip[n])>>16) << 8
	if n < probLimit {
		x++
	}
	*p = prob(x)
}

// bit codes a decision using a single adaptive probability.
func (c *coder) bit(p *prob, b uint32) uint32 {
	b = c.raw(max(uint32(*p)>>(probBits-15+8), 1), b)
	p.learn(b)
	return b
}

// weights blends three probabilities in the logistic domain.
type weights [3]int32

func newWeights(n int) []weights {
	w := make([]weights, n)
	for i := range w {
		w[i] = weights{26000, 26000, 26000}
	}
	return w
}

const weightLimit = 1 << 18

// squash maps -2047..2047 to 1..4095 and stretch is its inverse. Both use whole
// numbers only, so every decoder gets the same answer.
func squash(d int32) int32 {
	if d > 2047 {
		return 4095
	}
	if d < -2047 {
		return 1
	}
	w := d & 127
	d = d>>7 + 16
	return (squashKnots[d]*(128-w) + squashKnots[d+1]*w + 64) >> 7
}

var squashKnots = [33]int32{1, 2, 3, 6, 10, 16, 27, 45, 73, 120, 194, 310, 488, 747, 1101, 1546, 2047, 2549, 2994, 3348, 3607, 3785, 3901, 3975, 4022, 4050, 4068, 4079, 4085, 4089, 4092, 4093, 4094}

// squashed is squash as a table, starting at -2047. Its last entry is for
// everything above 2047.
var squashed = func() (t [4096]int16) {
	for i := range t {
		t[i] = int16(squash(int32(i) - 2047))
	}
	return
}()

var stretch = func() (t [4096]int16) {
	pi := int32(0)
	for x := int32(-2047); x <= 2047; x++ {
		for v := squash(x); pi <= v; pi++ {
			t[pi] = int16(x)
		}
	}
	for ; pi < 4096; pi++ {
		t[pi] = 2047
	}
	return
}()

// mix codes a decision using a learned blend of three probabilities.
func (c *coder) mix(w *weights, p0, p1, p2 *prob, b uint32) uint32 {
	s0, s1, s2 := int32(stretch[*p0>>18&4095]), int32(stretch[*p1>>18&4095]), int32(stretch[*p2>>18&4095])
	d := (s0*w[0] + s1*w[1] + s2*w[2]) >> 16
	q := int32(squashed[uint32(min(max(d, -2047), 2048)+2047)&4095])
	bound := (c.rng >> 15) * (uint32(q) << 3)
	if !c.enc {
		b = 0
		if c.code < bound {
			b = 1
		}
	}
	var e int32
	if b != 0 {
		c.rng = bound
		e = (4096 - q) * 10
		p0.up()
		p1.up()
		p2.up()
	} else {
		if c.enc {
			c.low += uint64(bound)
		} else {
			c.code -= bound
		}
		c.rng -= bound
		e = q * -10
		p0.down()
		p1.down()
		p2.down()
	}
	w[0] = min(max(w[0]+(s0*e+0x8000)>>16, -weightLimit), weightLimit)
	w[1] = min(max(w[1]+(s1*e+0x8000)>>16, -weightLimit), weightLimit)
	w[2] = min(max(w[2]+(s2*e+0x8000)>>16, -weightLimit), weightLimit)
	for c.rng < 1<<24 {
		c.rng <<= 8
		if c.enc {
			c.shiftLow()
		} else {
			c.code = c.code<<8 | uint32(c.next())
		}
	}
	return b
}

const hashBits = 18

func hash2(a, b uint32) uint32 {
	h := a*0x9E3779B1 ^ b*0x85EBCA77
	return (h ^ h>>15) * 0x2C1B3C6D
}

// mixTree codes an n-bit value under two hashed contexts plus none.
func (c *coder) mixTree(w []weights, t []prob, h *[1 << hashBits]prob, n uint, c1, c2, v uint32) uint32 {
	c1, c2 = c1*0x9E3779B1, c2*0x9E3779B1
	if !c.enc {
		return c.readTree(w[:n], t, h, c1, c2)
	}
	m := uint32(1)
	v <<= 32 - n
	for i := range w[:n] {
		k := m * 0x85EBCA77
		h1, h2 := c1^k, c2^k
		h1, h2 = (h1^h1>>15)*0x2C1B3C6D>>(32-hashBits), (h2^h2>>15)*0x2C1B3C6D>>(32-hashBits)
		m = m<<1 | c.mix(&w[i], &t[m], &h[h1], &h[h2], v>>31)
		v <<= 1
	}
	return m - 1<<n
}

// colourModel codes RGBA values as differences from a prediction. Red and blue
// are coded relative to the green difference, which is cheap for greys.
type colourModel struct {
	t [4 * 4 * 256]prob
	h *[1 << hashBits]prob
	w []weights
}

func newColourModel() *colourModel {
	m := &colourModel{h: new([1 << hashBits]prob), w: newWeights(32)}
	initProbs(m.t[:])
	initProbs(m.h[:])
	return m
}

func (m *colourModel) code(c *coder, pred, v uint32, ctx int, c1, c2 uint32) uint32 {
	res := func(ch int, d, c1, c2 uint32) uint32 {
		o := (ch*4 + ctx) * 256
		k := uint32(ch) << 28
		return c.mixTree(m.w[ch*8:], m.t[o:o+256], m.h, 8, c1^k, c2^k^1<<31, d&255)
	}
	const r, g, b, a = 0, 8, 16, 24
	dg := res(0, v>>g-pred>>g, c1, c2)
	dr := res(1, v>>r-pred>>r-dg, c1, dg) + dg
	db := res(2, v>>b-pred>>b-dg, dg, (dr-dg)&255) + dg
	da := res(3, v>>a-pred>>a, 0, 0)
	return (pred>>r+dr)&255 | (pred>>g+dg)&255<<g | (pred>>b+db)&255<<b | (pred>>a+da)&255<<a
}

// tableModel codes the colour tables. Channels run in order within an entry,
// each first tested against the channel before it, since greys are common.
type tableModel struct {
	same [64]prob
	t    [8 * 256]prob
	h    *[1 << hashBits]prob
	w    []weights
}

func newTableModel() *tableModel {
	m := &tableModel{h: new([1 << hashBits]prob), w: newWeights(64)}
	initProbs(m.same[:])
	initProbs(m.t[:])
	initProbs(m.h[:])
	return m
}

func (m *tableModel) code(c *coder, prev, v uint32, second bool, lead uint32) uint32 {
	var out, last, before uint32
	grey := uint32(0)
	for ch := uint32(0); ch < 4; ch++ {
		s := ch * 8
		pv, x := prev>>s&255, v>>s&255
		k := ch | b2u(second)<<2
		if ch == 1 || ch == 2 {
			pg := b2u(pv == prev>>(s-8)&255)
			if c.bit(&m.same[k|grey<<3|pg<<4], b2u(x == out>>(s-8)&255)) != 0 {
				grey = 1
				out |= out >> (s - 8) & 255 << s
				before, last = last, (out>>s-pv)&255
				continue
			}
			grey = 0
		}
		d := c.mixTree(m.w[k*8:], m.t[k*256:], m.h, 8, k<<28|last<<8|1, k<<28|before<<16|lead<<8|2, x-pv&255)
		out |= (pv + d) & 255 << s
		before, last = last, d
	}
	return out
}

type guess struct {
	v    uint32
	conf uint32
}

// pixelModel codes pixels as a series of guesses ("same as the reference",
// "same as last time these neighbours appeared", "same as left", "same as
// above") followed by a literal value if every guess is wrong. It keeps what it
// learned from one patch to the next.
type pixelModel struct {
	direct bool
	bits   uint
	ref    [128]prob
	wide   [64]prob
	near   [64]prob
	left   [32]prob
	up     [32]prob
	lit    []prob
	hash   *[1 << hashBits]prob
	w      []weights
	colour *colourModel
	tw, tn *[1 << tableBits]guess
}

func newPixelModel(direct bool, colours int) *pixelModel {
	m := &pixelModel{direct: direct, tw: new([1 << tableBits]guess), tn: new([1 << tableBits]guess)}
	initProbs(m.ref[:])
	initProbs(m.wide[:])
	initProbs(m.near[:])
	initProbs(m.left[:])
	initProbs(m.up[:])
	m.hash = new([1 << hashBits]prob)
	initProbs(m.hash[:])
	m.w = newWeights(8*8 + 24)
	if direct {
		m.colour = newColourModel()
	} else {
		for 1<<m.bits < colours {
			m.bits++
		}
		m.lit = make([]prob, 1<<m.bits)
		initProbs(m.lit)
	}
	return m
}

func b2u(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

func (g *guess) learn(v uint32) {
	if g.v == v {
		if g.conf < 7 {
			g.conf++
		}
	} else if g.conf > 1 {
		g.conf >>= 1
	} else {
		g.v, g.conf = v, 0
	}
}

// med is the median edge predictor from LOCO-I, applied to each channel.
func med(w, n, nw uint32) uint32 {
	var out uint32
	for s := uint(0); s < 32; s += 8 {
		a, b, c := w>>s&255, n>>s&255, nw>>s&255
		lo, hi := min(a, b), max(a, b)
		p := a + b - c
		if c >= hi {
			p = lo
		} else if c <= lo {
			p = hi
		}
		out |= (p & 255) << s
	}
	return out
}

func spread(a, b uint32) int {
	d := int(a>>8&255) - int(b>>8&255)
	if d < 0 {
		d = -d
	}
	return d
}

// patch codes rectangle r of canvas f. When inter is set, the pixels already
// on the canvas are used as a guess. When encoding, src holds the wanted image;
// the canvas is updated to match it either way.
// It reports whether it finished, rather than being told to stop.
func (m *pixelModel) patch(c *coder, f *plane, src []uint32, r rect, inter bool) bool {
	// A two-pixel margin on each side removes edge checks from the main loop.
	const pad = 2
	stride := r.w + 2*pad
	hits := make([]uint8, 2*stride)
	n2, n1, cur := make([]uint32, stride), make([]uint32, stride), make([]uint32, stride)
	load := func(dst []uint32, y, from, to int) {
		for i := from; i < to; i++ {
			x := r.x - pad + i
			dst[i] = 0
			if y >= 0 && x >= 0 && x < f.w {
				dst[i] = f.pix[y*f.w+x]
			}
		}
	}
	load(n2, r.y-2, 0, stride)
	load(n1, r.y-1, 0, stride)
	for y := 0; y < r.h; y++ {
		if c.stop != nil && c.stop() {
			return false
		}
		hn, hc := hits[:stride], hits[stride:]
		if y&1 == 1 {
			hn, hc = hc, hn
		}
		load(cur, r.y+y, 0, pad)
		load(cur, r.y+y, pad+r.w, stride)
		row := f.pix[(r.y+y)*f.w+r.x:][:r.w]
		var want []uint32
		if c.enc {
			want = src[(r.y+y)*f.w+r.x:][:r.w]
		}
		missed := false
		for x := 0; x < len(row); x++ {
			i := x + pad
			W, WW := cur[i-1], cur[i-2]
			N, NW, NE, NN := n1[i], n1[i-1], n1[i+1], n2[i]
			var v uint32
			if c.enc {
				v = want[x]
			}
			hw, hs := contexts(W, WW, N, NW, NE, NN)
			tw, tn := &m.tw[hw], &m.tn[hs]
			shape := b2u(W == N) | b2u(N == NW)<<1 | b2u(N == NE)<<2
			if shape == 7 && W == WW && !inter && !missed && tw.v == W && tw.conf == 7 && tn.v == W && tn.conf == 7 {
				// While the neighbours stay the same, so do the contexts. Such
				// runs are common in interfaces and need no lookups.
				s := run{W: W, NN: NN, ne: n1[i+1:], nn: n2[i:], cur: cur[i:], hits: hc[i:], row: row[x:]}
				if c.enc {
					s.want = want[x:]
				}
				var k int
				k, missed = c.flat(&m.wide[7<<3|1<<1|1<<2], &s)
				x += k - 1 // go round again for the pixel that ended the run
				continue
			}
			hc[i] = 0
			// around records which guesses worked for the pixels next door.
			around := uint32(hc[i-1]>>1) | uint32(hn[i]>>1)<<3 | uint32(hn[i+1]>>1)<<6
			var R uint32
			done := false
			if inter {
				R = row[x]
				k := uint32(hc[i-1]&1) | uint32(hn[i]&1)<<1 | uint32(hn[i+1]&1)<<2 | uint32(hn[i-1]&1)<<3 | b2u(R == tw.v)<<4 | b2u(R == W)<<5 | b2u(R == N)<<6
				if c.bit(&m.ref[k], b2u(v == R)) != 0 {
					v, done = R, true
					hc[i] = 1 | 1<<1
				}
			}
			a := tw.v
			tried := false
			if !done && !(inter && a == R) {
				tried = true
				p := &m.wide[tw.conf<<3|b2u(a == W)<<1|b2u(a == N)<<2|b2u(inter)]
				// Flat areas are nearly free, so they skip the blend for speed.
				if missed {
					missed = false
				} else if flat := shape == 7 && a == W && tw.conf == 7; flat && c.bit(p, b2u(v == a)) != 0 || !flat && m.flag(c, 1, p, a, around, shape, W, v) {
					v, done = a, true
					hc[i] = 2 << 1
				}
			}
			b := tn.v
			skip := func(q uint32) bool { return inter && q == R || tried && q == a }
			if !done && !skip(b) {
				if m.flag(c, 2, &m.near[tn.conf<<3|b2u(b == W)<<1|b2u(b == N)<<2|b2u(tried)], b, around, shape, W, v) {
					v, done = b, true
					hc[i] = 3 << 1
				}
			}
			if !done && !skip(W) && W != b {
				if m.flag(c, 3, &m.left[shape|b2u(W == WW)<<3], W, around, shape, W, v) {
					v, done = W, true
					hc[i] = 4 << 1
				}
			}
			if !done && !skip(N) && N != b && N != W {
				if m.flag(c, 4, &m.up[shape|b2u(N == NN)<<3], N, around, shape, W, v) {
					v, done = N, true
					hc[i] = 5 << 1
				}
			}
			if !done {
				if m.direct {
					g := spread(W, NW) + spread(N, NW)
					k := 0
					for _, t := range [3]int{3, 12, 40} {
						if g >= t {
							k++
						}
					}
					v = m.colour.code(c, med(W, N, NW), v, k, (W>>8-NW>>8)&255<<8|(N>>8-NW>>8)&255, (N>>8-W>>8)&255<<8|(NE>>8-N>>8)&255)
				} else {
					v = c.mixTree(m.w[64:], m.lit, m.hash, m.bits, W|5<<28, N|6<<28, v)
				}
			}
			tw.learn(v)
			tn.learn(v)
			row[x], cur[i] = v, v
		}
		n2, n1, cur = n1, cur, n2
	}
	return true
}

func contexts(W, WW, N, NW, NE, NN uint32) (hw, hs uint32) {
	hs = W*0x9E3779B1 ^ N*0x85EBCA77 ^ NE*0x27D4EB2F
	hw = hs ^ NW*0xC2B2AE3D ^ WW*0x165667B1 ^ NN*0xD3A2646D
	hw = (hw ^ hw>>15) * 0x2C1B3C6D >> (32 - tableBits)
	hs = (hs ^ hs>>15) * 0x2C1B3C6D >> (32 - tableBits)
	return
}

// run is the rest of a row, from a pixel whose neighbours are all W but for NN.
type run struct {
	W, NN       uint32
	ne, nn, cur []uint32
	hits        []uint8
	row, want   []uint32
}

// flat codes pixels while the neighbours stay the same, using one probability.
// It returns how many matched W, and whether it stopped after coding a miss.
func (c *coder) flat(p *prob, s *run) (int, bool) {
	const hit = 2 << 1
	W, NN, n := s.W, s.NN, len(s.row)
	row, ne, nn, cur, hits := s.row, s.ne[:n], s.nn[:n], s.cur[:n], s.hits[:n]
	if c.enc {
		want := s.want[:n]
		for k := range row {
			if ne[k] != W || nn[k] != NN {
				return k, false
			}
			if c.bit(p, b2u(want[k] == W)) == 0 {
				return k, true
			}
			row[k], cur[k], hits[k] = W, W, hit
		}
		return n, false
	}
	rng, code, pv, pn := c.rng, c.code, uint32(*p)>>8, uint32(*p)&255
	k, miss := 0, false
	for ; k < n && ne[k] == W && nn[k] == NN; k++ {
		bound := (rng >> 15) * max(pv>>(probBits-15), 1)
		r := uint64(recip[pn&255])
		if pn < probLimit {
			pn++
		}
		if code < bound {
			rng = bound
			pv += uint32(uint64((1<<probBits)-1-pv) * r >> 16)
		} else {
			code -= bound
			rng -= bound
			pv -= uint32(uint64(pv) * r >> 16)
			miss = true
		}
		for rng < 1<<24 {
			rng <<= 8
			code = code<<8 | uint32(c.next())
		}
		if miss {
			break
		}
		row[k], cur[k], hits[k] = W, W, hit
	}
	c.rng, c.code, *p = rng, code, prob(pv<<8|pn)
	return k, miss
}

// flag codes "is this guess right?" for guess kind g with value q.
func (m *pixelModel) flag(c *coder, g uint32, p *prob, q, around, shape, W, v uint32) bool {
	k := g << 28
	h1 := &m.hash[hash2(k|around, shape)>>(32-hashBits)]
	h2 := &m.hash[hash2(k|1<<27|q, W)>>(32-hashBits)]
	return c.mix(&m.w[g*8+shape], p, h1, h2, b2u(v == q)) != 0
}

// readTree is the decoding half of mixTree, with the coder's state in registers.
func (c *coder) readTree(w []weights, t []prob, h *[1 << hashBits]prob, c1, c2 uint32) uint32 {
	rng, code := c.rng, c.code
	m := uint32(1)
	for i := range w {
		k := m * 0x85EBCA77
		h1, h2 := c1^k, c2^k
		h1, h2 = (h1^h1>>15)*0x2C1B3C6D>>(32-hashBits), (h2^h2>>15)*0x2C1B3C6D>>(32-hashBits)
		w, p0, p1, p2 := &w[i], &t[m], &h[h1], &h[h2]
		s0, s1, s2 := int32(stretch[*p0>>18&4095]), int32(stretch[*p1>>18&4095]), int32(stretch[*p2>>18&4095])
		d := (s0*w[0] + s1*w[1] + s2*w[2]) >> 16
		q := int32(squashed[uint32(min(max(d, -2047), 2048)+2047)&4095])
		bound := (rng >> 15) * (uint32(q) << 3)
		var e int32
		if code < bound {
			rng = bound
			m = m<<1 | 1
			e = (4096 - q) * 10
			p0.up()
			p1.up()
			p2.up()
		} else {
			code -= bound
			rng -= bound
			m <<= 1
			e = q * -10
			p0.down()
			p1.down()
			p2.down()
		}
		w[0] = min(max(w[0]+(s0*e+0x8000)>>16, -weightLimit), weightLimit)
		w[1] = min(max(w[1]+(s1*e+0x8000)>>16, -weightLimit), weightLimit)
		w[2] = min(max(w[2]+(s2*e+0x8000)>>16, -weightLimit), weightLimit)
		for rng < 1<<24 {
			rng <<= 8
			code = code<<8 | uint32(c.next())
		}
	}
	c.rng, c.code = rng, code
	return m - 1<<len(w)
}
