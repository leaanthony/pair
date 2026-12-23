// Package pair reads and writes PAIR files (Patched And Indexed Rasters): many
// similar images, in one or more colour modes, stored as one lossless file.
// docs/specification.md describes the format.
package pair

import (
	"errors"
	"hash/crc32"
)

const (
	version    = 1
	flagDirect = 1 << 0
	flagSpace  = 1 << 1

	maxSide    = 1 << 16
	maxModes   = 16
	maxImages  = 1 << 14
	maxColours = 1 << 16
	maxHeader  = 1 << 28
	maxBlock   = 1 << 30
)

// Operation codes. A decoder must reject codes it does not know: skipping one
// would silently produce the wrong picture.
const (
	opEnd   = 0 // finish this frame
	opCopy  = 1 // copy a rectangle from the parent frame
	opPatch = 2 // decode a rectangle of pixels
	opBase  = 3 // start from the parent frame
	opSize  = 4 // set this frame's size (otherwise same as the previous frame)
)

var (
	ErrFormat    = errors.New("pair: not a valid PAIR file")
	ErrChecksum  = errors.New("pair: checksum mismatch, the file is damaged")
	ErrVersion   = errors.New("pair: unsupported version")
	ErrOperation = errors.New("pair: unknown operation")
	ErrTooLarge  = errors.New("pair: images exceed the pixel limit")
)

// op is one step in building a frame. For opCopy, r is the target and sx, sy
// the source, which is always in the parent frame.
type op struct {
	code   byte
	sx, sy int
	r      rect
}

// block locates one coded stream, counted from the end of the header.
type block struct {
	off  int64
	size int
	crc  uint32
}

// frame is one node of the tree. It inherits pixels and coder state from its
// parent, so decoding it needs only its ancestors.
type frame struct {
	w, h   int
	parent int // -1 for a root
	ops    []op
	data   block
	coded  []byte // set when encoding
}

type header struct {
	direct  bool
	space   *ColourSpace // nil for sRGB
	modes   []string
	images  []string
	colours int
	table   block
	coded   []byte // colour tables, set when encoding
	frames  []frame
	size    int // header length in the file
}

func putSum(b []byte, s uint32) []byte {
	return append(b, byte(s), byte(s>>8), byte(s>>16), byte(s>>24))
}

func putUvarint(b []byte, v int) []byte {
	u := uint64(v)
	for u >= 0x80 {
		b = append(b, byte(u)|0x80)
		u >>= 7
	}
	return append(b, byte(u))
}

func putSigned(b []byte, v int) []byte {
	if v < 0 {
		return putUvarint(b, -v*2-1)
	}
	return putUvarint(b, v*2)
}

func (h *header) marshal() []byte {
	var flags byte
	if h.direct {
		flags |= flagDirect
	}
	if h.space != nil {
		flags |= flagSpace
	}
	b := []byte{flags}
	if h.space != nil {
		b = h.space.marshal(b)
	}
	b = putUvarint(b, len(h.modes))
	b = putUvarint(b, len(h.images))
	for _, list := range [][]string{h.modes, h.images} {
		for _, s := range list {
			b = putUvarint(b, len(s))
			b = append(b, s...)
		}
	}
	if !h.direct {
		b = putUvarint(b, h.colours)
		b = putUvarint(b, len(h.coded))
		b = putSum(b, crc32.ChecksumIEEE(h.coded))
	}
	w, ht := 0, 0
	for i, f := range h.frames {
		back := 0
		if f.parent >= 0 {
			back = i - f.parent
		}
		b = putUvarint(b, back)
		if f.w != w || f.h != ht {
			b = append(b, opSize)
			b = putUvarint(b, f.w)
			b = putUvarint(b, f.h)
			w, ht = f.w, f.h
		}
		for _, o := range f.ops {
			b = append(b, o.code)
			switch o.code {
			case opCopy:
				b = putUvarint(b, o.sx)
				b = putUvarint(b, o.sy)
				b = putSigned(b, o.r.x-o.sx)
				b = putSigned(b, o.r.y-o.sy)
				b = putUvarint(b, o.r.w)
				b = putUvarint(b, o.r.h)
			case opPatch:
				b = putUvarint(b, o.r.x)
				b = putUvarint(b, o.r.y)
				b = putUvarint(b, o.r.w)
				b = putUvarint(b, o.r.h)
			}
		}
		b = append(b, opEnd)
		b = putUvarint(b, len(f.coded))
		if len(f.coded) > 0 {
			b = putSum(b, crc32.ChecksumIEEE(f.coded))
		}
	}
	out := append([]byte("PAIR"), version)
	out = putUvarint(out, len(b)+4)
	out = append(out, b...)
	out = putSum(out, crc32.ChecksumIEEE(out))
	out = append(out, h.coded...)
	for _, f := range h.frames {
		out = append(out, f.coded...)
	}
	return out
}

type reader struct {
	b   []byte
	bad bool
}

func (r *reader) byte() byte {
	if len(r.b) == 0 {
		r.bad = true
		return 0
	}
	v := r.b[0]
	r.b = r.b[1:]
	return v
}

// uvarint reads a number no larger than limit.
func (r *reader) uvarint(limit int) int {
	v := 0
	for s := uint(0); s < 35; s += 7 {
		c := r.byte()
		v |= int(c&0x7f) << s
		if c < 0x80 {
			if v > limit || v < 0 {
				break
			}
			return v
		}
	}
	r.bad = true
	return 0
}

func (r *reader) signed(limit int) int {
	v := r.uvarint(2 * limit)
	if v&1 != 0 {
		return -(v + 1) / 2
	}
	return v / 2
}

func (r *reader) strings(n int) []string {
	var out []string
	for i := 0; i < n && !r.bad; i++ {
		k := r.uvarint(1 << 12)
		if k > len(r.b) {
			r.bad = true
			break
		}
		out = append(out, string(r.b[:k]))
		r.b = r.b[k:]
	}
	return out
}

func (r *reader) sum() uint32 {
	return uint32(r.byte()) | uint32(r.byte())<<8 | uint32(r.byte())<<16 | uint32(r.byte())<<24
}

// headerSize returns the full header length, given at least the first 10 bytes.
func headerSize(b []byte) (int, error) {
	if len(b) < 10 || string(b[:4]) != "PAIR" {
		return 0, ErrFormat
	}
	if b[4] != version {
		return 0, ErrVersion
	}
	r := &reader{b: b[5:10]}
	n := r.uvarint(maxHeader)
	if r.bad || n < 8 {
		return 0, ErrFormat
	}
	return 10 - len(r.b) + n, nil
}

// parse reads and fully validates the header, so frames can be built without
// further bounds checks. maxPixels limits each image together with its
// ancestors, since those are what one extraction has to build.
func parse(b []byte, maxPixels int) (*header, error) {
	size, err := headerSize(b)
	if err != nil {
		return nil, err
	}
	if len(b) < size {
		return nil, ErrFormat
	}
	n := size - 4
	if crc32.ChecksumIEEE(b[:n]) != (&reader{b: b[n:size]}).sum() {
		return nil, ErrChecksum
	}
	r := &reader{b: b[5:n]}
	r.uvarint(maxHeader)
	flags := r.byte()
	if flags&^(flagDirect|flagSpace) != 0 {
		return nil, ErrFormat
	}
	h := &header{direct: flags&flagDirect != 0, size: size}
	if flags&flagSpace != 0 {
		h.space = r.space()
	}
	nm, ni := r.uvarint(maxModes), r.uvarint(maxImages)
	if r.bad || nm == 0 || ni == 0 {
		return nil, ErrFormat
	}
	h.modes, h.images = r.strings(nm), r.strings(ni)
	count := ni
	off := int64(0)
	if h.direct {
		count *= nm
	} else {
		if h.colours = r.uvarint(maxColours); h.colours == 0 {
			return nil, ErrFormat
		}
		h.table = block{0, r.uvarint(maxBlock), r.sum()}
		off = int64(h.table.size)
	}
	w, ht := 0, 0
	work := make([]int, 0, min(count, 1024)) // pixels touched from the root to each frame
	for i := 0; i < count; i++ {
		f := frame{parent: -1}
		cost := 0
		if back := r.uvarint(i); back > 0 {
			f.parent = i - back
			cost = work[f.parent]
		}
		for first := true; ; first = false {
			o := op{code: r.byte()}
			if r.bad {
				return nil, ErrFormat
			}
			if o.code == opSize {
				if !first {
					return nil, ErrFormat
				}
				w, ht = r.uvarint(maxSide), r.uvarint(maxSide)
				continue
			}
			if o.code == opEnd {
				break
			}
			if o.code <= opBase && o.code != opPatch && f.parent < 0 {
				return nil, ErrFormat
			}
			switch o.code {
			case opBase:
				if len(f.ops) > 0 {
					return nil, ErrFormat
				}
			case opCopy:
				o.sx, o.sy = r.uvarint(maxSide), r.uvarint(maxSide)
				o.r.x, o.r.y = o.sx+r.signed(maxSide), o.sy+r.signed(maxSide)
				o.r.w, o.r.h = r.uvarint(maxSide), r.uvarint(maxSide)
				q := h.frames[f.parent]
				if !(rect{o.sx, o.sy, o.r.w, o.r.h}).inside(q.w, q.h) || !o.r.inside(w, ht) {
					return nil, ErrFormat
				}
			case opPatch:
				o.r = rect{r.uvarint(maxSide), r.uvarint(maxSide), r.uvarint(maxSide), r.uvarint(maxSide)}
				if !o.r.inside(w, ht) {
					return nil, ErrFormat
				}
			default:
				return nil, ErrOperation
			}
			// Repainting counts too, or a tiny file could keep a decoder busy.
			if cost += o.r.w * o.r.h; cost > 4*maxPixels {
				return nil, ErrTooLarge
			}
			f.ops = append(f.ops, o)
		}
		if w == 0 || ht == 0 {
			return nil, ErrFormat
		}
		if cost += w * ht; w*ht > maxPixels || cost > 4*maxPixels {
			return nil, ErrTooLarge
		}
		f.w, f.h = w, ht
		f.data = block{off: off, size: r.uvarint(maxBlock)}
		if f.data.size > 0 {
			f.data.crc = r.sum()
		}
		off += int64(f.data.size)
		if h.direct && i%nm > 0 {
			if g := h.frames[i-1]; f.w != g.w || f.h != g.h {
				return nil, ErrFormat
			}
		}
		work = append(work, cost)
		h.frames = append(h.frames, f)
	}
	if r.bad || len(r.b) != 0 {
		return nil, ErrFormat
	}
	return h, nil
}
