package pair

type rect struct{ x, y, w, h int }

func (r rect) inside(w, h int) bool {
	return r.x >= 0 && r.y >= 0 && r.w > 0 && r.h > 0 && r.x <= w-r.w && r.y <= h-r.h
}

// plane is one frame of colour numbers, or of packed RGBA in direct files.
type plane struct {
	w, h int
	pix  []uint32
}

func newPlane(w, h int) *plane { return &plane{w, h, make([]uint32, w*h)} }

func (p *plane) row(y, x0, x1 int) []uint32 { return p.pix[y*p.w+x0 : y*p.w+x1] }

// startFrom fills p with the overlapping top-left part of q.
func (p *plane) startFrom(q *plane) {
	if p.w == q.w && p.h == q.h {
		copy(p.pix, q.pix)
		return
	}
	w := min(p.w, q.w)
	for y := 0; y < min(p.h, q.h); y++ {
		copy(p.row(y, 0, w), q.row(y, 0, w))
	}
}

func (p *plane) copyFrom(q *plane, o op) {
	for y := 0; y < o.r.h; y++ {
		copy(p.row(o.r.y+y, o.r.x, o.r.x+o.r.w), q.row(o.sy+y, o.sx, o.sx+o.r.w))
	}
}
