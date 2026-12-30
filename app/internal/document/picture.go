package document

import (
	"bytes"
	"image"
	"image/png"
	"slices"
	"sync"
	"sync/atomic"
	"unsafe"
	"weak"

	"github.com/leaanthony/pair"
)

// Picture is one image in one mode. It never changes: an edit puts another in
// its place, so undo needs to keep no copies.
type Picture struct {
	W, H  int
	Space *pair.ColourSpace // nil for sRGB
	// Profile is set when the PNG had colour information that PAIR cannot use,
	// so its colours are taken as sRGB.
	Profile bool

	held  sync.Mutex         // for what follows
	pix   []byte             // RGBA, straight alpha, in Space
	tiles []*tile            // instead of that, for a picture from a Film or a folded one
	whole weak.Pointer[byte] // the tiles put together, for as long as someone has them

	bare    *Picture // what it is without the pointer that was drawn in it, if one was
	pointer Pointer
	guessed *guessed // how it was worked out, if it was

	file   atomic.Int64 // the size of the PNG it came from, or 0 if that is not known yet
	size   sync.Once
	opaque sync.Once
	solid  bool
}

// NewPicture has the picture be of pix: RGBA with straight alpha, which must not change
// any more.
func NewPicture(w, h int, pix []byte) *Picture { return &Picture{W: w, H: h, pix: pix[:w*h*4]} }

// Fold has the picture take little memory: what a screen shows gets by with some 2 % of it, and
// is put together again in a moment. Its pixels stay the same.
func (p *Picture) Fold() {
	if p.bare != nil {
		p.bare.Fold()
	}
	p.held.Lock()
	defer p.held.Unlock()
	if p.tiles != nil {
		return
	}
	cols, rows := (p.W+tileSide-1)/tileSide, (p.H+tileSide-1)/tileSide
	tiles := make([]*tile, cols*rows)
	var lost atomic.Bool
	spread(rows, func(row int) {
		var px, again pixels
		var out []byte
		for i := row * cols; i < (row+1)*cols; i++ {
			r := square(p.W, p.H, i)
			n := r.Dx() * r.Dy()
			cut(px.bytes(), p.pix, p.W, r)
			out = packTile(out[:0], px[:n], r.Dx())
			tiles[i] = &tile{bytes.Clone(out)}
			if tiles[i].unpack(again[:n], r.Dx()); !slices.Equal(px[:n], again[:n]) {
				lost.Store(true)
			}
		}
	})
	if lost.Load() { // that never happens, but nobody else has these pixels
		return
	}
	p.whole = weak.Make(&p.pix[0])
	p.pix, p.tiles = nil, tiles
}

// stored is what the picture is made of: pixels, or tiles.
func (p *Picture) stored() ([]byte, []*tile) {
	p.held.Lock()
	defer p.held.Unlock()
	return p.pix, p.tiles
}

// Pix are the picture's pixels, RGBA with straight alpha, in Space. They must not be
// changed.
func (p *Picture) Pix() []byte {
	p.held.Lock()
	defer p.held.Unlock()
	if p.tiles == nil {
		return p.pix
	}
	if at := p.whole.Value(); at != nil {
		return unsafe.Slice(at, p.W*p.H*4)
	}
	pix := make([]byte, p.W*p.H*4)
	cols := (p.W + tileSide - 1) / tileSide
	spread(len(p.tiles)/cols, func(row int) {
		var px pixels
		for i := row * cols; i < (row+1)*cols; i++ {
			r := square(p.W, p.H, i)
			p.tiles[i].unpack(px[:r.Dx()*r.Dy()], r.Dx())
			for from, y := px.bytes(), r.Min.Y; y < r.Max.Y; y++ {
				from = from[copy(pix[(y*p.W+r.Min.X)*4:(y*p.W+r.Max.X)*4], from):]
			}
		}
	})
	p.whole = weak.Make(&pix[0])
	return pix
}

// Equal says that two pictures have the same pixels.
func (p *Picture) Equal(q *Picture) bool {
	if p == q || p.W != q.W || p.H != q.H {
		return p == q
	}
	_, a := p.stored()
	_, b := q.stored()
	if a != nil && b != nil { // the same pixels always make the same tiles
		return slices.EqualFunc(a, b, func(s, t *tile) bool { return s == t || bytes.Equal(s.data, t.data) })
	}
	return bytes.Equal(p.Pix(), q.Pix())
}

// PNGSize is the size of the PNG the picture came from. If it came from a PAIR
// file, it is the size of the PNG it would make.
func (p *Picture) PNGSize() int64 {
	p.size.Do(func() {
		if p.file.Load() == 0 {
			var n counter
			_ = png.Encode(&n, p.raw())
			p.file.Store(int64(n))
		}
	})
	return p.file.Load()
}

// KnownPNGSize is PNGSize if that has been worked out, which takes time, or else 0.
func (p *Picture) KnownPNGSize() int64 { return p.file.Load() }

type counter int64

func (c *counter) Write(b []byte) (int, error) { *c += counter(len(b)); return len(b), nil }

// Opaque says that no pixel lets anything through.
func (p *Picture) Opaque() bool {
	p.opaque.Do(func() {
		p.solid = true
		pix := p.Pix()
		for i := 3; i < len(pix); i += 4 {
			if pix[i] != 255 {
				p.solid = false
				return
			}
		}
	})
	return p.solid
}

func (p *Picture) raw() *image.NRGBA {
	return &image.NRGBA{Pix: p.Pix(), Stride: p.W * 4, Rect: image.Rect(0, 0, p.W, p.H)}
}

// Show is the picture in sRGB, for a screen. The stored values stay as they are.
func (p *Picture) Show() *image.NRGBA {
	if p.Space == nil {
		return p.raw()
	}
	im := p.raw()
	im.Pix = slices.Clone(im.Pix)
	p.Space.ToSRGB(im.Pix)
	return im
}

// Film makes the pictures of a clip, one after another. What a picture has in common
// with those before it takes no more room.
type Film struct {
	W, H  int // of all of them, once there is one
	Size  int // how many bytes the pictures take together
	last  *Picture
	pix   []byte // of the last, whole
	known map[uint64][]*tile
}

// square is where a tile goes in a picture of w × h.
func square(w, h, i int) image.Rectangle {
	cols := (w + tileSide - 1) / tileSide
	x, y := i%cols*tileSide, i/cols*tileSide
	return image.Rect(x, y, min(x+tileSide, w), min(y+tileSide, h))
}

// Add makes the next picture, of the film's size, from pix, which it does not keep. If
// that is the same as the last one, it gives that again.
func (f *Film) Add(w, h int, pix []byte) *Picture {
	if f.last == nil {
		f.W, f.H, f.known = w, h, map[uint64][]*tile{}
	}
	if w != f.W || h != f.H {
		panic("document: the pictures of a film have one size")
	}
	cols, rows := (w+tileSide-1)/tileSide, (h+tileSide-1)/tileSide
	p := &Picture{W: w, H: h, tiles: make([]*tile, cols*rows)}
	spread(rows, func(row int) {
		var px pixels
		var out []byte
		for i := row * cols; i < (row+1)*cols; i++ {
			r := square(w, h, i)
			if f.last != nil && alike(pix, f.pix, w, r) {
				p.tiles[i] = f.last.tiles[i]
				continue
			}
			cut(px.bytes(), pix, w, r)
			out = packTile(out[:0], px[:r.Dx()*r.Dy()], r.Dx())
			p.tiles[i] = &tile{bytes.Clone(out)}
		}
	})
	if f.last != nil && slices.Equal(p.tiles, f.last.tiles) {
		return f.last
	}
	f.Size += len(p.tiles) * 8
	for i, t := range p.tiles {
		if f.last == nil || f.last.tiles[i] != t {
			p.tiles[i] = f.tile(t)
		}
	}
	if f.last = p; f.pix == nil {
		f.pix = make([]byte, w*h*4)
	}
	copy(f.pix, pix)
	return p
}

// tile finds one that is like t, or else takes that.
func (f *Film) tile(t *tile) *tile {
	sum := hash(t.data)
	for _, k := range f.known[sum] {
		if bytes.Equal(k.data, t.data) {
			return k
		}
	}
	f.known[sum] = append(f.known[sum], t)
	f.Size += t.size()
	return t
}

// cut copies a part of a picture that is w wide.
func cut(to, pix []byte, w int, r image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		to = to[copy(to, pix[(y*w+r.Min.X)*4:(y*w+r.Max.X)*4]):]
	}
}

// alike says that two pictures that are w wide have the same in a part.
func alike(a, b []byte, w int, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		from, to := (y*w+r.Min.X)*4, (y*w+r.Max.X)*4
		if !bytes.Equal(a[from:to], b[from:to]) {
			return false
		}
	}
	return true
}
