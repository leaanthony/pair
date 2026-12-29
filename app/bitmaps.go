package main

import (
	"image"
	"image/draw"
	"math"
	"runtime"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// bitmaps makes what the window draws out of the document's pictures, away from the UI
// thread, and forgets what has not been drawn for longest. It belongs to the UI thread.
type bitmaps struct {
	post  func(func())
	limit int // the most pixels to keep, beyond the last few drawn
	least int // how many of those there are
	kept  map[any]*kept
	clock int
	held  int
}

type kept struct {
	sheet *sheet // nil while it is being made
	used  int
}

func newBitmaps(post func(func()), least, limit int) *bitmaps {
	return &bitmaps{post: post, least: least, limit: limit, kept: map[any]*kept{}}
}

// making limits how many are made at once.
var making = make(chan struct{}, max(2, runtime.NumCPU()/2))

// get is the sheet of a key, or nil while make is making it.
func (b *bitmaps) get(key any, make func() image.Image) *sheet {
	b.clock++
	if k := b.kept[key]; k != nil {
		k.used = b.clock
		return k.sheet
	}
	k := &kept{used: b.clock}
	b.kept[key] = k
	go func() {
		making <- struct{}{}
		m, err := newSheet(make())
		<-making
		b.post(func() {
			if err != nil || b.kept[key] != k {
				return
			}
			k.sheet = m
			b.held += m.pixels
			b.trim()
		})
	}()
	return nil
}

func (b *bitmaps) trim() { b.leave(b.least, b.limit) }

// leave forgets those not drawn for longest, until there are no more than n, or no more than so
// many pixels.
func (b *bitmaps) leave(n, pixels int) {
	for b.held > pixels && len(b.kept) > n {
		var oldest any
		at := math.MaxInt
		for key, k := range b.kept {
			if k.sheet != nil && k.used < at {
				oldest, at = key, k.used
			}
		}
		if oldest == nil {
			return
		}
		b.held -= b.kept[oldest].sheet.pixels
		delete(b.kept, oldest)
	}
}

// full is a picture as it is.
func (b *bitmaps) full(p *document.Picture) *sheet {
	if p == nil {
		return nil
	}
	return b.get(p, func() image.Image {
		p.Opaque() // which is wanted when it is drawn, and takes a while
		return p.Show()
	})
}

// sheet is a picture ready to be drawn: at its own size, at half of that, and so on, for
// making it smaller takes longer than a frame has. What is too large for the GPU to take
// in one piece is in tiles.
type sheet struct {
	sizes  []sheetSize
	pixels int
}

type sheetSize struct {
	w, h  int
	tiles []tile
}

type tile struct {
	bitmap *ui.Bitmap
	holds  image.Rectangle
	shows  image.Rectangle // without the edges, which are of the tiles beside it
}

const (
	tileSide   = 4096 // any GPU takes that
	tileEdge   = 8    // what a tile holds of those beside it, to be smooth where they meet
	sheetLeast = 512  // nothing is made smaller than this
)

func newSheet(im image.Image) (*sheet, error) {
	at := image.NewRGBA(image.Rect(0, 0, im.Bounds().Dx(), im.Bounds().Dy())) // colours times alpha, which can be averaged
	draw.Draw(at, at.Rect, im, im.Bounds().Min, draw.Src)
	m := &sheet{}
	for {
		size := sheetSize{w: at.Rect.Dx(), h: at.Rect.Dy()}
		const step = tileSide - 2*tileEdge
		for y := 0; y < size.h; y += step {
			for x := 0; x < size.w; x += step {
				t := tile{shows: image.Rect(x, y, x+step, y+step).Intersect(at.Rect)}
				t.holds = t.shows.Inset(-tileEdge).Intersect(at.Rect)
				var err error
				if t.bitmap, err = ui.NewBitmap(at.SubImage(t.holds)); err != nil {
					return nil, err
				}
				size.tiles = append(size.tiles, t)
			}
		}
		m.sizes = append(m.sizes, size)
		m.pixels += size.w * size.h
		if max(size.w, size.h) <= sheetLeast {
			return m, nil
		}
		at = halved(at)
	}
}

// halved is a picture at half its size, each pixel the average of those it covers.
func halved(im *image.RGBA) *image.RGBA {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, max(1, w/2), max(1, h/2)))
	for y := range out.Rect.Dy() {
		y0, y1 := y*h/out.Rect.Dy(), (y+1)*h/out.Rect.Dy()
		for x := range out.Rect.Dx() {
			x0, x1 := x*w/out.Rect.Dx(), (x+1)*w/out.Rect.Dx()
			var sum [4]int
			for sy := y0; sy < y1; sy++ {
				for i := sy*im.Stride + x0*4; i < sy*im.Stride+x1*4; i += 4 {
					sum[0] += int(im.Pix[i])
					sum[1] += int(im.Pix[i+1])
					sum[2] += int(im.Pix[i+2])
					sum[3] += int(im.Pix[i+3])
				}
			}
			n, to := (y1-y0)*(x1-x0), out.Pix[y*out.Stride+x*4:]
			for c := range sum {
				to[c] = uint8((sum[c] + n/2) / n)
			}
		}
	}
	return out
}

// near is the size to draw over so many pixels of the screen: the smallest that has at
// least one for each.
func (m *sheet) near(w, h float64) *sheetSize {
	n := 0
	if by := min(float64(m.sizes[0].w)/w, float64(m.sizes[0].h)/h); by >= 2 {
		n = min(int(math.Log2(by)), len(m.sizes)-1)
	}
	return &m.sizes[n]
}

// bands are the pictures that a small picture of an image shows: the first few modes.
type bands [4]*document.Picture

type smallKey struct {
	bands bands
	n     int
	w, h  int
}

// small is a small picture of an image, w by h, with a band of each mode.
func (b *bitmaps) small(pics []*document.Picture, w, h int) *sheet {
	k := smallKey{n: min(len(pics), len(bands{})), w: max(1, w), h: max(1, h)}
	copy(k.bands[:], pics)
	return b.get(k, func() image.Image { return smallOf(k.bands[:k.n], k.w, k.h) })
}

// smallOf cuts the modes on a slant, side by side. A mode with no picture is clear.
func smallOf(pics []*document.Picture, w, h int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	n := float64(len(pics))
	for i, p := range pics {
		if p == nil {
			continue
		}
		s := shrink(p, w, h)
		for y := range h {
			for x := range w {
				// Along the slant, a pixel is this much of the way over the picture; the
				// edges are a pixel wide, so that they are smooth.
				t := ((float64(x)+.5)/float64(w)*2 + (float64(y)+.5)/float64(h)) / 3 * n
				soft := n / float64(w)
				a := clamp01((t-float64(i))/soft+.5) * clamp01((float64(i+1)-t)/soft+.5)
				if i == 0 {
					a = clamp01((float64(i+1)-t)/soft + .5)
				} else if i == len(pics)-1 {
					a = clamp01((t-float64(i))/soft + .5)
				}
				if a == 0 {
					continue
				}
				at := (y*w + x) * 4
				from, under := s[at:at+4], out.Pix[at:at+4]
				// The bands meet without overlapping, so they add up.
				fa, ua := a*float64(from[3]), float64(under[3])
				if sum := fa + ua; sum > 0 {
					for c := range 3 {
						under[c] = uint8((float64(from[c])*fa+float64(under[c])*ua)/sum + .5)
					}
					under[3] = uint8(min(255, sum+.5))
				}
			}
		}
	}
	return out
}

// shrink is a picture at w by h in sRGB, each pixel the average of what it covers. It
// looks at no more than 64 of those, which is plenty at this size.
func shrink(p *document.Picture, w, h int) []byte {
	out, pix := make([]byte, w*h*4), p.Pix()
	for y := range h {
		y0 := y * p.H / h
		y1 := max(y0+1, (y+1)*p.H/h)
		for x := range w {
			x0 := x * p.W / w
			x1 := max(x0+1, (x+1)*p.W/w)
			var sum [4]int
			n := 0
			for sy := y0; sy < y1; sy += max(1, (y1-y0)/8) {
				for sx := x0; sx < x1; sx += max(1, (x1-x0)/8) {
					q := pix[(sy*p.W+sx)*4:]
					a := int(q[3])
					sum[0] += int(q[0]) * a
					sum[1] += int(q[1]) * a
					sum[2] += int(q[2]) * a
					sum[3] += a
					n++
				}
			}
			if at := out[(y*w+x)*4:]; sum[3] > 0 {
				at[0], at[1], at[2] = byte((sum[0]+sum[3]/2)/sum[3]), byte((sum[1]+sum[3]/2)/sum[3]), byte((sum[2]+sum[3]/2)/sum[3])
				at[3] = byte((sum[3] + n/2) / n)
			}
		}
	}
	if p.Space != nil {
		p.Space.ToSRGB(out)
	}
	return out
}
