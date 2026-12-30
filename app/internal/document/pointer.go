package document

import (
	"image"
	"math"
	"slices"
	"sync"
)

// The pictures of a recording don't have the mouse pointer in them. Where it was is known
// beside them, and an arrow is drawn there, which is the same in light and in dark.

// Pointer is where the mouse pointer is in a picture.
type Pointer struct {
	X, Y  int
	Scale float64 // how many pixels the screen has for one, in each direction. 0 is for no pointer
}

// place is where it is drawn.
func (at Pointer) place() (*image.NRGBA, image.Rectangle) {
	a := arrow(min(max(at.Scale, .5), 8))
	return a, a.Rect.Add(image.Pt(at.X, at.Y))
}

// Shows says that some of it is within a picture of w × h.
func (at Pointer) Shows(w, h int) bool {
	if at.Scale == 0 {
		return false
	}
	_, place := at.place()
	return place.Overlaps(image.Rect(0, 0, w, h))
}

// Pointed is the picture with a pointer drawn in it.
func (p *Picture) Pointed(at Pointer) *Picture {
	p = p.Bare()
	if !at.Shows(p.W, p.H) {
		return p
	}
	a, place := at.place()
	seen := place.Intersect(image.Rect(0, 0, p.W, p.H))
	q := &Picture{W: p.W, H: p.H, Space: p.Space, Profile: p.Profile, bare: p, pointer: at}
	pix, tiles := p.stored()
	if tiles == nil {
		q.pix = slices.Clone(pix)
		over(q.pix, image.Rect(0, 0, p.W, p.H), a, place)
		return q
	}
	q.tiles = slices.Clone(tiles)
	cols := (p.W + tileSide - 1) / tileSide
	for y := seen.Min.Y / tileSide; y <= (seen.Max.Y-1)/tileSide; y++ {
		for x := seen.Min.X / tileSide; x <= (seen.Max.X-1)/tileSide; x++ {
			i := y*cols + x
			r := square(p.W, p.H, i)
			var all pixels
			px := all[:r.Dx()*r.Dy()]
			tiles[i].unpack(px, r.Dx())
			over(all.bytes(), r, a, place)
			q.tiles[i] = &tile{packTile(nil, px, r.Dx())}
		}
	}
	return q
}

// Bare is the picture without the pointer that was drawn in it.
func (p *Picture) Bare() *Picture {
	if p.bare != nil {
		return p.bare
	}
	return p
}

// Pointer is the one that was drawn in the picture. Its scale is 0 if there is none.
func (p *Picture) Pointer() Pointer { return p.pointer }

// HasPointer says that a pointer is drawn in the clip, which can still go.
func (c *Clip) HasPointer() bool {
	return slices.ContainsFunc(c.Frames, func(f Frame) bool {
		return slices.ContainsFunc(f.Pics, func(p *Picture) bool { return p != nil && p.bare != nil })
	})
}

// Bare is the clip without its pointer.
func (c *Clip) Bare() (*Clip, error) {
	frames := slices.Clone(c.Frames)
	for i := range frames {
		frames[i].Pics = slices.Clone(frames[i].Pics)
		for m, p := range frames[i].Pics {
			if p != nil {
				frames[i].Pics[m] = p.Bare()
			}
		}
	}
	return NewClip(frames, c.End, c.Plays)
}

// over draws the arrow at a place in pixels that are those of r.
func over(pix []byte, r image.Rectangle, a *image.NRGBA, place image.Rectangle) {
	seen := place.Intersect(r)
	for y := seen.Min.Y; y < seen.Max.Y; y++ {
		for x := seen.Min.X; x < seen.Max.X; x++ {
			s := a.Pix[a.PixOffset(x-place.Min.X+a.Rect.Min.X, y-place.Min.Y+a.Rect.Min.Y):]
			d := pix[((y-r.Min.Y)*r.Dx()+x-r.Min.X)*4:]
			switch s[3] {
			case 0:
			case 255:
				copy(d[:4], s[:4])
			default:
				on, under := float64(s[3])/255, float64(d[3])/255*(1-float64(s[3])/255)
				for i := range 3 {
					d[i] = byte((float64(s[i])*on+float64(d[i])*under)/(on+under) + .5)
				}
				d[3] = byte((on+under)*255 + .5)
			}
		}
	}
}

var arrows struct {
	sync.Mutex
	made map[float64]*image.NRGBA
}

// arrow is black with a white edge. What it points with is at 0, 0.
func arrow(scale float64) *image.NRGBA {
	arrows.Lock()
	defer arrows.Unlock()
	if a := arrows.made[scale]; a != nil {
		return a
	}
	shape := [][2]float64{{0, 0}, {0, 16}, {3.7, 12.4}, {6.2, 18.2}, {8.9, 17.1}, {6.4, 11.4}, {11.4, 11.4}}
	const edge, fine = 1.1, 4 // each pixel is looked at in 4 × 4 places
	low, high := func(v float64) int { return int(math.Floor(v * scale)) }, func(v float64) int { return int(math.Ceil(v * scale)) }
	a := image.NewNRGBA(image.Rect(low(-edge), low(-edge), high(11.4+edge), high(18.2+edge)))
	for y := a.Rect.Min.Y; y < a.Rect.Max.Y; y++ {
		for x := a.Rect.Min.X; x < a.Rect.Max.X; x++ {
			all, black := 0, 0
			for i := range fine * fine {
				inside, off := within(shape, (float64(x)+(float64(i%fine)+.5)/fine)/scale, (float64(y)+(float64(i/fine)+.5)/fine)/scale)
				if inside {
					black++
				}
				if inside || off <= edge {
					all++
				}
			}
			if all > 0 {
				grey := byte(255 * (all - black) / all)
				copy(a.Pix[a.PixOffset(x, y):], []byte{grey, grey, grey, byte(255 * all / (fine * fine))})
			}
		}
	}
	if arrows.made == nil {
		arrows.made = map[float64]*image.NRGBA{}
	}
	arrows.made[scale] = a
	return a
}

// within says whether a point is in a shape, and how far it is from the edge of it.
func within(shape [][2]float64, x, y float64) (inside bool, off float64) {
	off = math.Inf(1)
	for i, a := range shape {
		b := shape[(i+1)%len(shape)]
		if (a[1] > y) != (b[1] > y) && x < a[0]+(y-a[1])/(b[1]-a[1])*(b[0]-a[0]) {
			inside = !inside
		}
		dx, dy := b[0]-a[0], b[1]-a[1]
		t := min(max(((x-a[0])*dx+(y-a[1])*dy)/(dx*dx+dy*dy), 0), 1)
		off = min(off, math.Hypot(x-a[0]-t*dx, y-a[1]-t*dy))
	}
	return inside, off
}
