package pair

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"slices"
	"sync"
	"sync/atomic"
)

// DefaultMaxPixels limits the size of an image.
const DefaultMaxPixels = 1 << 28

// File is an open PAIR file. Images are decoded when first asked for, reading
// only the parts of the file they need, and then kept until Release. For a file with
// many images, such as a long clip, Walk takes far less memory. A File is safe for
// concurrent use.
type File struct {
	Modes  []string
	Images []string
	Space  *ColourSpace // what the pixel values mean; nil for sRGB

	mu       sync.Mutex
	h        *header
	r        io.ReaderAt
	prefix   []byte     // data after the header returned by the first ReadAt
	tables   [][]uint32 // per mode, padded so any coded number is a valid entry
	planes   []*plane
	models   []*savedModel // coder state after each frame that has children
	children []int32       // how many frames build on each frame
}

// savedModel is coder state that some frames have still to continue from.
type savedModel struct {
	m       *pixelModel
	waiting atomic.Int32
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
	f.children = make([]int32, len(h.frames))
	for _, fr := range h.frames {
		if fr.parent >= 0 {
			f.children[fr.parent]++
		}
	}
	f.Release()
	return f, nil
}

// Decode opens a file held in memory and checks every image in it. It decodes
// several images at once if there are processors for it, and keeps them all until
// Release. To read a long clip, use Open and then Walk.
func Decode(b []byte) (*File, error) {
	f, err := Open(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if err := f.decode(); err != nil {
		return nil, err
	}
	return f, nil
}

// decode builds every frame and the colour tables. It takes no lock, so nothing
// else may use the file until it returns.
func (f *File) decode() error {
	// Jobs start in order, so a frame's parent is always done or under way.
	n := len(f.h.frames)
	errs := make([]error, n+1) // the last is for the colour tables
	done := make([]chan struct{}, n)
	for i := range done {
		done[i] = make(chan struct{})
	}
	each(n+1, func(i int) {
		if i == 0 {
			if !f.h.direct {
				_, errs[n] = f.table(0)
			}
			return
		}
		i--
		defer close(done[i])
		if p := f.h.frames[i].parent; p >= 0 {
			if <-done[p]; errs[p] != nil {
				errs[i] = errs[p]
				return
			}
		}
		errs[i] = f.build(i)
	})
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// Release forgets decoded images, freeing their memory.
func (f *File) Release() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.planes = make([]*plane, len(f.h.frames))
	f.models = make([]*savedModel, len(f.h.frames))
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
		if err := f.build(path[k]); err != nil {
			return nil, err
		}
	}
	return f.planes[i], nil
}

// build decodes frame j, whose parent must be decoded already.
func (f *File) build(j int) error {
	fr := &f.h.frames[j]
	data, err := f.read(fr.data)
	if err != nil {
		return err
	}
	children := f.children[j]
	saved := &savedModel{}
	var m *pixelModel
	var parent *plane
	if fr.parent < 0 {
		m = newPixelModel(f.h.direct, f.h.colours)
		saved.m = m
		saved.waiting.Store(children)
	} else {
		parent = f.planes[fr.parent]
		from := f.models[fr.parent]
		if slices.ContainsFunc(fr.ops, func(o op) bool { return o.code == opPatch }) {
			// A patch changes the model even when its data is empty. The last
			// frame to need a model can have it; the others need copies.
			if m = from.m; from.waiting.Load() > 1 {
				m = m.clone()
			}
			saved.m = m
			saved.waiting.Store(children)
		} else {
			// Share the model with everyone who still needs it.
			saved = from
			saved.waiting.Add(children)
		}
		if from.waiting.Add(-1) == 0 {
			from.m = nil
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
	if children > 0 {
		f.models[j] = saved
	}
	f.planes[j] = p
	return nil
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
	if !f.h.direct {
		t, err := f.table(mode)
		if err != nil {
			return nil, err
		}
		// The tables are padded, so every number in a plane has an entry.
		return expandBytes(p.pix, t), nil
	}
	return packedToBytes(p.pix), nil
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

// Walk decodes all images, in the order of the file and then of the modes, and calls do
// with the pixels of each, which are like those from RGBA. It keeps an image only while a
// later one builds on it, so even a long clip takes little memory. do may keep the
// pixels. If it returns an error, Walk stops and returns that.
func (f *File) Walk(do func(image, mode int, pix []byte) error) error {
	g := &File{Modes: f.Modes, Images: f.Images, h: f.h, r: f.r, prefix: f.prefix, children: f.children}
	g.Release()
	waiting := slices.Clone(f.children)
	for i, fr := range f.h.frames {
		if err := g.build(i); err != nil {
			return err
		}
		if p := fr.parent; p >= 0 {
			if waiting[p]--; waiting[p] == 0 {
				g.planes[p] = nil
			}
		}
		image, mode, end := i, 0, len(f.Modes)
		if f.h.direct {
			image, mode = i/end, i%end
			end = mode + 1
		}
		for ; mode < end; mode++ {
			pix, err := g.RGBA(image, mode)
			if err != nil {
				return err
			}
			if err := do(image, mode, pix); err != nil {
				return err
			}
		}
		if waiting[i] == 0 {
			g.planes[i] = nil
		}
	}
	return nil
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
