package pair

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"slices"
	"sync"
)

// DefaultMaxPixels limits the size of an image.
const DefaultMaxPixels = 1 << 28

// File is an open PAIR file. Images are decoded when first asked for, reading
// only the parts of the file they need, and then kept until Release. It is safe
// for concurrent use.
type File struct {
	Modes  []string
	Images []string
	Space  *ColourSpace // what the pixel values mean; nil for sRGB

	mu      sync.Mutex
	h       *header
	r       io.ReaderAt
	prefix  []byte     // data after the header returned by the first ReadAt
	tables  [][]uint32 // per mode, padded so any coded number is a valid entry
	planes  []*plane
	models  []*pixelModel // coder state after each frame that has children
	parents []bool
}

// Open parses the header and keeps any following data in the initial read.
func Open(r io.ReaderAt) (*File, error) { return OpenLimit(r, DefaultMaxPixels) }

// OpenLimit is Open with a caller-chosen limit on image size.
func OpenLimit(r io.ReaderAt, maxPixels int) (*File, error) {
	b := make([]byte, 4096)
	n, err := r.ReadAt(b, 0)
	if err != nil && err != io.EOF {
		return nil, err
	}
	b = b[:n]
	size, err := headerSize(b)
	if err != nil {
		return nil, err
	}
	for len(b) < size { // grow with the data, not with what the header claims
		more := make([]byte, min(size-len(b), max(len(b), 1<<16)))
		if n, err := r.ReadAt(more, int64(len(b))); n < len(more) {
			if err == io.EOF {
				err = ErrFormat
			}
			return nil, err
		}
		b = append(b, more...)
	}
	h, err := parse(b, maxPixels)
	if err != nil {
		return nil, err
	}
	f := &File{Modes: h.modes, Images: h.images, Space: h.space, h: h, r: r}
	if len(b) > size {
		f.prefix = b[size:]
	}
	f.parents = make([]bool, len(h.frames))
	for _, fr := range h.frames {
		if fr.parent >= 0 {
			f.parents[fr.parent] = true
		}
	}
	f.Release()
	return f, nil
}

// Decode opens a file held in memory and checks every image in it.
func Decode(b []byte) (*File, error) {
	f, err := Open(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	for i := range f.h.frames {
		if _, err := f.frame(i); err != nil {
			return nil, err
		}
	}
	if !f.h.direct {
		if _, err := f.table(0); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// Release forgets decoded images, freeing their memory.
func (f *File) Release() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.planes = make([]*plane, len(f.h.frames))
	f.models = make([]*pixelModel, len(f.h.frames))
}

func (f *File) read(b block) ([]byte, error) {
	if b.size == 0 {
		return nil, nil
	}
	// Reading in steps keeps a false length from claiming memory.
	buf := make([]byte, 0, min(b.size, 1<<20))
	if b.off < int64(len(f.prefix)) {
		prefix := f.prefix[b.off:]
		buf = append(buf, prefix[:min(len(prefix), b.size)]...)
	}
	for len(buf) < b.size {
		from := len(buf)
		buf = append(buf, make([]byte, min(b.size-from, max(from, 1<<20)))...)
		if n, err := f.r.ReadAt(buf[from:], int64(f.h.size)+b.off+int64(from)); n < len(buf)-from {
			if err == io.EOF {
				err = ErrFormat
			}
			return nil, err
		}
	}
	if crc32.ChecksumIEEE(buf) != b.crc {
		return nil, ErrChecksum
	}
	return buf, nil
}

// frame decodes frame i and whichever ancestors are not decoded yet.
func (f *File) frame(i int) (*plane, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var path []int
	for j := i; j >= 0 && f.planes[j] == nil; j = f.h.frames[j].parent {
		path = append(path, j)
	}
	for k := len(path) - 1; k >= 0; k-- {
		j := path[k]
		fr := &f.h.frames[j]
		data, err := f.read(fr.data)
		if err != nil {
			return nil, err
		}
		var m *pixelModel
		var parent *plane
		if fr.parent < 0 {
			m = newPixelModel(f.h.direct, f.h.colours)
		} else {
			parent = f.planes[fr.parent]
			m = f.models[fr.parent]
			// A patch changes the model even when its data is empty.
			if slices.ContainsFunc(fr.ops, func(o op) bool { return o.code == opPatch }) {
				m = m.clone()
			}
		}
		c := newDecoder(data)
		p := newPlane(fr.w, fr.h)
		inter := false
		for _, o := range fr.ops {
			switch o.code {
			case opBase:
				p.startFrom(parent)
				inter = true
			case opCopy:
				p.copyFrom(parent, o)
				inter = true
			case opPatch:
				m.patch(c, p, nil, o.r, inter)
			}
		}
		if f.parents[j] {
			f.models[j] = m
		}
		f.planes[j] = p
	}
	return f.planes[i], nil
}

func (f *File) table(mode int) ([]uint32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tables == nil {
		data, err := f.read(f.h.table)
		if err != nil {
			return nil, err
		}
		size := 1
		for size < f.h.colours {
			size *= 2
		}
		t := make([][]uint32, len(f.Modes))
		for i := range t {
			t[i] = make([]uint32, size)
		}
		codeTables(newDecoder(data), t, f.h.colours)
		f.tables = t
	}
	return f.tables[mode], nil
}

func codeTables(c *coder, t [][]uint32, colours int) {
	m := newTableModel()
	prev := make([]uint32, len(t))
	for i := 0; i < colours; i++ {
		var lead uint32
		for k := range t {
			v := m.code(c, prev[k], t[k][i], k > 0, lead)
			if k == 0 {
				lead = (v - prev[0]) & 255
			}
			t[k][i], prev[k] = v, v
		}
	}
}

func (h *header) frameOf(image, mode int) int {
	if h.direct {
		return image*len(h.modes) + mode
	}
	return image
}

// Find returns the number of the image with the given name, or -1.
func (f *File) Find(name string) int {
	for i, s := range f.Images {
		if s == name {
			return i
		}
	}
	return -1
}

// Size returns an image's dimensions without decoding it.
func (f *File) Size(image int) (w, h int) {
	p := f.h.frames[f.h.frameOf(image, 0)]
	return p.w, p.h
}

// RGBA extracts one image in one mode as 8-bit RGBA with straight alpha. The
// values are the stored ones, in the colour space f.Space.
func (f *File) RGBA(image, mode int) ([]byte, error) {
	if image < 0 || image >= len(f.Images) || mode < 0 || mode >= len(f.Modes) {
		return nil, errors.New("pair: no such image or mode")
	}
	p, err := f.frame(f.h.frameOf(image, mode))
	if err != nil {
		return nil, err
	}
	px := p.pix
	if !f.h.direct {
		t, err := f.table(mode)
		if err != nil {
			return nil, err
		}
		// Expand directly into the caller's copy, avoiding a full-size
		// intermediate plane for each indexed image.
		out := make([]byte, len(px)*4)
		for i, id := range px {
			binary.LittleEndian.PutUint32(out[4*i:], t[id])
		}
		return out, nil
	}
	return packedToBytes(px), nil
}

func packedToBytes(px []uint32) []byte {
	out := make([]byte, len(px)*4)
	for i, v := range px {
		binary.LittleEndian.PutUint32(out[4*i:], v)
	}
	return out
}

func bytesToPacked(b []byte) []uint32 {
	out := make([]uint32, len(b)/4)
	for i := range out {
		o := b[i*4 : i*4+4 : i*4+4]
		out[i] = uint32(o[0]) | uint32(o[1])<<8 | uint32(o[2])<<16 | uint32(o[3])<<24
	}
	return out
}

// Info describes how a file is built.
type Info struct {
	Direct     bool
	Colours    int
	Header     int // bytes
	TableBytes int
	Frames     []FrameInfo
}

// FrameInfo describes one frame. PathBytes is all the image data needed to
// extract it alone, beyond the header and colour tables.
type FrameInfo struct {
	W, H                 int
	Parent, Depth        int
	Copies, Patches      int
	PatchPixels          int
	DataBytes, PathBytes int
}

// Info reports the file's structure without decoding any pixels.
func (f *File) Info() Info {
	h := f.h
	n := Info{Direct: h.direct, Colours: h.colours, Header: h.size, TableBytes: h.table.size}
	for _, f := range h.frames {
		i := FrameInfo{W: f.w, H: f.h, Parent: f.parent, DataBytes: f.data.size, PathBytes: f.data.size}
		if f.parent >= 0 {
			i.Depth = n.Frames[f.parent].Depth + 1
			i.PathBytes += n.Frames[f.parent].PathBytes
		}
		for _, o := range f.ops {
			switch o.code {
			case opCopy:
				i.Copies++
			case opPatch:
				i.Patches++
				i.PatchPixels += o.r.w * o.r.h
			}
		}
		n.Frames = append(n.Frames, i)
	}
	return n
}
