// Package speccheck is a second PAIR decoder, written from
// docs/specification.md alone. It shares no code with the pair package and
// favours closeness to the text over speed. If the two disagree, either the
// specification or the implementation is wrong.
package speccheck

import (
	"errors"
	"hash/crc32"
	"math/bits"
)

// Image is one decoded picture, with RGBA bytes for each mode.
type Image struct {
	Name string
	W, H int
	Pix  [][]byte
	SRGB [][]byte // converted pixels, if the file has a colour space
}

type probability struct{ p, n int64 }

func newSet(n int) []probability {
	s := make([]probability, n)
	for i := range s {
		s[i].p = 1 << 21
	}
	return s
}

func (q *probability) learn(bit int64) {
	r := 131072 / (2*q.n + 3)
	if bit == 1 {
		q.p += ((1<<22 - 1 - q.p) * r) >> 16
	} else {
		q.p -= (q.p * r) >> 16
	}
	q.n = min(q.n+1, 255)
}

type weightSet [3]int64

func newWeightSets(n int) []weightSet {
	s := make([]weightSet, n)
	for i := range s {
		s[i] = weightSet{26000, 26000, 26000}
	}
	return s
}

var knots = []int64{1, 2, 3, 6, 10, 16, 27, 45, 73, 120, 194, 310, 488, 747, 1101, 1546,
	2047, 2549, 2994, 3348, 3607, 3785, 3901, 3975, 4022, 4050, 4068,
	4079, 4085, 4089, 4092, 4093, 4094}

func squash(d int64) int64 {
	if d > 2047 {
		return 4095
	}
	if d < -2047 {
		return 1
	}
	f, i := d&127, d>>7+16
	return (knots[i]*(128-f) + knots[i+1]*f + 64) >> 7
}

var stretchTable = func() (t [4096]int64) {
	for p := range t {
		t[p] = 2047
		for x := int64(-2047); x <= 2047; x++ {
			if squash(x) >= int64(p) {
				t[p] = x
				break
			}
		}
	}
	return
}()

func hash2(a, b uint32) uint32 {
	h := a*0x9E3779B1 ^ b*0x85EBCA77
	return ((h ^ h>>15) * 0x2C1B3C6D) >> 14
}

type stream struct {
	in         []byte
	rng, code_ uint64
}

func newStream(in []byte) *stream {
	s := &stream{in: in, rng: 0xFFFFFFFF}
	for range 4 {
		s.code_ = s.code_*256 + s.next()
	}
	return s
}

func (s *stream) next() uint64 {
	if len(s.in) == 0 {
		return 0
	}
	b := s.in[0]
	s.in = s.in[1:]
	return uint64(b)
}

func (s *stream) decode(q int64) (bit int64) {
	bound := (s.rng >> 15) * uint64(q)
	if s.code_ < bound {
		bit, s.rng = 1, bound
	} else {
		s.code_ -= bound
		s.rng -= bound
	}
	for s.rng < 1<<24 {
		s.rng *= 256
		s.code_ = s.code_*256 + s.next()
	}
	return bit
}

func (s *stream) plain(p *probability) int64 {
	bit := s.decode(max(p.p>>7, 1))
	p.learn(bit)
	return bit
}

func (s *stream) mixed(w *weightSet, ps ...*probability) int64 {
	var in [3]int64
	sum := int64(0)
	for i, p := range ps {
		in[i] = stretchTable[p.p>>10]
		sum += in[i] * w[i]
	}
	m := squash(sum >> 16)
	bit := s.decode(m * 8)
	e := (bit*4096 - m) * 10
	for i, p := range ps {
		w[i] = min(max(w[i]+(in[i]*e+32768)>>16, -262144), 262144)
		p.learn(bit)
	}
	return bit
}

func (s *stream) tree(n int, w []weightSet, w0 int, t, h []probability, c1, c2 uint32) uint32 {
	m := uint32(1)
	for i := range n {
		m = 2*m + uint32(s.mixed(&w[w0+i], &t[m], &h[hash2(c1, m)], &h[hash2(c2, m)]))
	}
	return m - 1<<n
}

func is(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

func decodeTables(block []byte, colours, modes int) [][]uint32 {
	s := newStream(block)
	same, h, w := newSet(64), newSet(1<<18), newWeightSets(64)
	t := newSet(8 * 256)
	out := make([][]uint32, modes)
	for m := range out {
		out[m] = make([]uint32, colours)
	}
	for e := range colours {
		lead := uint32(0)
		for mode := range modes {
			var last, before, grey uint32
			var ch [4]uint32
			var prev [4]uint32
			for c := range prev {
				if e > 0 {
					prev[c] = out[mode][e-1] >> (8 * c) & 255
				}
			}
			for c := range ch {
				k := uint32(c) + 4*is(mode > 0)
				pv := prev[c]
				var d uint32
				if c == 1 || c == 2 {
					pg := is(prev[c] == prev[c-1])
					grey = uint32(s.plain(&same[k+8*grey+16*pg]))
				}
				if (c == 1 || c == 2) && grey == 1 {
					ch[c] = ch[c-1]
					d = (ch[c] - pv) & 255
				} else {
					d = s.tree(8, w, int(8*k), t[256*k:], h, k<<28|last<<8|1, k<<28|before<<16|lead<<8|2)
					ch[c] = (pv + d) & 255
				}
				before, last = last, d
			}
			if mode == 0 {
				lead = (ch[0] - prev[0]) & 255
			}
			out[mode][e] = ch[0] | ch[1]<<8 | ch[2]<<16 | ch[3]<<24
		}
	}
	return out
}

type memory struct{ value, confidence uint32 }

func (m *memory) learn(v uint32) {
	switch {
	case m.value == v:
		m.confidence = min(m.confidence+1, 7)
	case m.confidence > 1:
		m.confidence /= 2
	default:
		*m = memory{v, 0}
	}
}

type state struct {
	bits                              int
	direct                            bool
	ref, wide, near, left, up, lit, h []probability
	w                                 []weightSet
	a, b                              []memory
	dt, dh                            []probability
	dw                                []weightSet
}

func newState(direct bool, colours int) *state {
	st := &state{direct: direct, ref: newSet(128), wide: newSet(64), near: newSet(64), left: newSet(32), up: newSet(32),
		h: newSet(1 << 18), w: newWeightSets(88), a: make([]memory, 65536), b: make([]memory, 65536)}
	if direct {
		st.dt, st.dh, st.dw = newSet(16*256), newSet(1<<18), newWeightSets(32)
	} else {
		st.bits = bits.Len(uint(colours - 1))
		st.lit = newSet(1 << st.bits)
	}
	return st
}

func (st *state) copy() *state {
	c := *st
	for _, s := range []*[]probability{&c.ref, &c.wide, &c.near, &c.left, &c.up, &c.lit, &c.h, &c.dt, &c.dh} {
		*s = append([]probability(nil), *s...)
	}
	c.w, c.dw = append([]weightSet(nil), c.w...), append([]weightSet(nil), c.dw...)
	c.a, c.b = append([]memory(nil), c.a...), append([]memory(nil), c.b...)
	return &c
}

type frame struct {
	w, h int
	pix  []uint32
	st   *state
}

func (f *frame) at(x, y int) uint32 {
	if x < 0 || y < 0 || x >= f.w || y >= f.h {
		return 0
	}
	return f.pix[y*f.w+x]
}

func (st *state) patch(s *stream, f *frame, px, py, pw, ph int, interB bool) {
	outcomes := make([]uint32, pw*ph)
	o := func(x, y int) uint32 {
		if x < px || y < py || x >= px+pw || y >= py+ph {
			return 0
		}
		return outcomes[(y-py)*pw+x-px]
	}
	inter := is(interB)
	for y := py; y < py+ph; y++ {
		for x := px; x < px+pw; x++ {
			W, WW, N, NN, NW, NE := f.at(x-1, y), f.at(x-2, y), f.at(x, y-1), f.at(x, y-2), f.at(x-1, y-1), f.at(x+1, y-1)
			hx := W*0x9E3779B1 ^ N*0x85EBCA77 ^ NE*0x27D4EB2F
			hy := hx ^ NW*0xC2B2AE3D ^ WW*0x165667B1 ^ NN*0xD3A2646D
			ea := &st.a[(hy^hy>>15)*0x2C1B3C6D>>16]
			eb := &st.b[(hx^hx>>15)*0x2C1B3C6D>>16]
			a, ca, b, cb := ea.value, ea.confidence, eb.value, eb.confidence
			shape := is(W == N) + 2*is(N == NW) + 4*is(N == NE)
			around := o(x-1, y)>>1 | o(x, y-1)>>1<<3 | o(x+1, y-1)>>1<<6
			guess := func(g uint32, p *probability, q uint32) bool {
				return s.mixed(&st.w[8*g+shape], p, &st.h[hash2(g<<28|around, shape)], &st.h[hash2(g<<28|1<<27|q, W)]) == 1
			}
			R := f.at(x, y)
			var v, out, tried uint32
			ruledOut := func(q uint32) bool { return inter == 1 && q == R || tried == 1 && q == a }
			second := func() bool {
				if inter == 1 && a == R {
					return false
				}
				tried = 1
				p := &st.wide[8*ca+2*is(a == W)+4*is(a == N)+inter]
				if shape == 7 && a == W && ca == 7 {
					return s.plain(p) == 1
				}
				return guess(1, p, a)
			}
			first := func() bool {
				i := o(x-1, y)&1 + 2*(o(x, y-1)&1) + 4*(o(x+1, y-1)&1) + 8*(o(x-1, y-1)&1) +
					16*is(R == a) + 32*is(R == W) + 64*is(R == N)
				return s.plain(&st.ref[i]) == 1
			}
			switch {
			case inter == 1 && first():
				v, out = R, 3
			case second():
				v, out = a, 4
			case !ruledOut(b) && guess(2, &st.near[8*cb+2*is(b == W)+4*is(b == N)+tried], b):
				v, out = b, 6
			case !ruledOut(W) && W != b && guess(3, &st.left[shape+8*is(W == WW)], W):
				v, out = W, 8
			case !ruledOut(N) && N != b && N != W && guess(4, &st.up[shape+8*is(N == NN)], N):
				v, out = N, 10
			case st.direct:
				v = st.literal(s, W, N, NW, NE)
			default:
				v = s.tree(st.bits, st.w, 64, st.lit, st.h, W|5<<28, N|6<<28)
			}
			outcomes[(y-py)*pw+x-px] = out
			f.pix[y*f.w+x] = v
			ea.learn(v)
			eb.learn(v)
		}
	}
}

func (st *state) literal(s *stream, W, N, NW, NE uint32) uint32 {
	g := func(p uint32) int { return int(p >> 8 & 255) }
	abs := func(v int) int { return max(v, -v) }
	ctx := uint32(3)
	switch v := abs(g(W)-g(NW)) + abs(g(N)-g(NW)); {
	case v < 3:
		ctx = 0
	case v < 12:
		ctx = 1
	case v < 40:
		ctx = 2
	}
	diff := func(p, q uint32) uint32 { return uint32(g(p)-g(q)) & 255 }
	res := func(ch, c1, c2 uint32) uint32 {
		return s.tree(8, st.dw, int(8*ch), st.dt[256*(4*ch+ctx):], st.dh, c1^ch<<28, c2^ch<<28^1<<31)
	}
	p1, p2 := diff(W, NW)<<8|diff(N, NW), diff(N, W)<<8|diff(NE, N)
	green := res(0, p1, p2)
	r := res(1, p1, green)
	blue := (res(2, green, r) + green) & 255
	alpha := res(3, 0, 0)
	out := uint32(0)
	for ch, d := range []uint32{(r + green) & 255, green, blue, alpha} {
		w, n, nw := W>>(8*ch)&255, N>>(8*ch)&255, NW>>(8*ch)&255
		p := w + n - nw
		if nw >= max(w, n) {
			p = min(w, n)
		} else if nw <= min(w, n) {
			p = max(w, n)
		}
		out |= (p + d) & 255 << (8 * ch)
	}
	return out
}

type headerReader struct{ b []byte }

func (r *headerReader) byte() byte { v := r.b[0]; r.b = r.b[1:]; return v }

func (r *headerReader) uv() int {
	v := 0
	for shift := 0; ; shift += 7 {
		b := r.byte()
		v |= int(b&127) << shift
		if b < 128 {
			return v
		}
	}
}

func (r *headerReader) sv() int {
	if v := r.uv(); v%2 == 1 {
		return -(v + 1) / 2
	} else {
		return v / 2
	}
}

func (r *headerReader) crc() uint32 {
	return uint32(r.byte()) | uint32(r.byte())<<8 | uint32(r.byte())<<16 | uint32(r.byte())<<24
}

func (r *headerReader) text() string {
	n := r.uv()
	s := string(r.b[:n])
	r.b = r.b[n:]
	return s
}

// Decode decodes every image. It is meant for well-formed files and panics on
// some damaged ones.
func Decode(file []byte) (modes []string, images []Image, err error) {
	if string(file[:4]) != "PAIR" || file[4] != 1 {
		return nil, nil, errors.New("not a version 1 PAIR file")
	}
	r := &headerReader{file[5:]}
	left := r.uv()
	end := len(file) - len(r.b) + left
	sum := headerReader{file[end-4 : end]}
	if crc32.ChecksumIEEE(file[:end-4]) != sum.crc() {
		return nil, nil, errors.New("header checksum")
	}
	r.b = r.b[:left-4]
	body := file[end:]
	take := func(size int, crc uint32) []byte {
		b := body[:size]
		body = body[size:]
		if size > 0 && crc32.ChecksumIEEE(b) != crc {
			err = errors.New("block checksum")
		}
		return b
	}
	flags := r.byte()
	direct := flags&1 != 0
	var toSRGB func(uint32) uint32
	if flags&2 != 0 {
		toSRGB = r.colourSpace()
	}
	nModes, nImages := r.uv(), r.uv()
	for range nModes {
		modes = append(modes, r.text())
	}
	for range nImages {
		images = append(images, Image{Name: r.text()})
	}
	colours, count := 0, nImages
	var tables [][]uint32
	if direct {
		count *= nModes
	} else {
		colours = r.uv()
		size := r.uv()
		tables = decodeTables(take(size, r.crc()), colours, nModes)
	}
	var frames []*frame
	w, h := 0, 0
	for i := range count {
		var parent *frame
		st := newState(direct, colours)
		if back := r.uv(); back > 0 {
			parent = frames[i-back]
			st = parent.st.copy()
		}
		// The block's size follows the operations, so note patches for later.
		var steps [][]int
		for code := r.byte(); code != 0; code = r.byte() {
			switch code {
			case 1:
				steps = append(steps, []int{1, r.uv(), r.uv(), r.sv(), r.sv(), r.uv(), r.uv()})
			case 2:
				steps = append(steps, []int{2, r.uv(), r.uv(), r.uv(), r.uv()})
			case 3:
				steps = append(steps, []int{3})
			case 4:
				w, h = r.uv(), r.uv()
			default:
				return nil, nil, errors.New("unknown operation")
			}
		}
		size, crc := r.uv(), uint32(0)
		if size > 0 {
			crc = r.crc()
		}
		s := newStream(take(size, crc))
		f := &frame{w: w, h: h, pix: make([]uint32, w*h), st: st}
		inter := false
		for _, o := range steps {
			switch o[0] {
			case 1:
				for y := range o[6] {
					for x := range o[5] {
						f.pix[(o[2]+o[4]+y)*w+o[1]+o[3]+x] = parent.at(o[1]+x, o[2]+y)
					}
				}
				inter = true
			case 2:
				st.patch(s, f, o[1], o[2], o[3], o[4], inter)
			case 3:
				for y := range min(h, parent.h) {
					for x := range min(w, parent.w) {
						f.pix[y*w+x] = parent.at(x, y)
					}
				}
				inter = true
			}
		}
		frames = append(frames, f)
	}
	if len(r.b) != 0 || len(body) != 0 {
		return nil, nil, errors.New("bytes left over")
	}
	for i := range images {
		for m := range nModes {
			f := frames[i]
			if direct {
				f = frames[i*nModes+m]
			}
			images[i].W, images[i].H = f.w, f.h
			p := make([]byte, 0, 4*len(f.pix))
			for _, v := range f.pix {
				if !direct {
					v = tables[m][v]
				}
				p = append(p, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
			}
			images[i].Pix = append(images[i].Pix, p)
			if toSRGB != nil {
				q := make([]byte, 0, len(p))
				for k := 0; k < len(p); k += 4 {
					v := toSRGB(uint32(p[k]) | uint32(p[k+1])<<8 | uint32(p[k+2])<<16 | uint32(p[k+3])<<24)
					q = append(q, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
				}
				images[i].SRGB = append(images[i].SRGB, q)
			}
		}
	}
	return modes, images, err
}
