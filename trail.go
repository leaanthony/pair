package pair

import "slices"

// trailLength is how many images of a clip the next one can build on. It bounds memory
// for the encoder and for a player, however long the clip is.
const trailLength = 10

// trail lists the images of a clip that the next one can build on, in the order of the
// file.
type trail []mark

// mark is one image of a trail.
type mark struct {
	frame int
	wrong []int // how many of its pixels each image before it in the trail has wrong
}

// compare counts the pixels of want that each image of a trail has wrong.
func (l *lane) compare(t trail, want *plane) []int {
	out := make([]int, len(t))
	each(len(t), func(k int) { out[k] = wrong(l.planes[t[k].frame], want, 1<<62) })
	return out
}

// follow lists candidate recipes for an image of a clip. They build on the last image,
// where content may have moved, or on the older one that is most like the wanted one, as
// when a menu closes. A root, if offered, comes first.
func (l *lane) follow(t trail, wrong []int, want *plane) []recipe {
	all := rect{0, 0, want.w, want.h}
	last, near := len(t)-1, -1
	for k, n := range wrong[:last] {
		if n < want.w*want.h && (near < 0 || n <= wrong[near]) {
			near = k
		}
	}
	from := func(k int) (int, *plane, *plane) {
		canvas := newPlane(want.w, want.h)
		canvas.startFrom(l.planes[t[k].frame])
		return t[k].frame, l.planes[t[k].frame], canvas
	}
	base := []op{{code: opBase}}
	i, src, canvas := from(last)
	still := patches(canvas, want)
	area := 0
	for _, o := range still {
		area += o.r.w * o.r.h
	}
	var out []recipe
	if area > want.w*want.h/3 {
		whole := []op{{code: opPatch, r: all}}
		out = append(out, recipe{-1, whole}, recipe{i, whole})
	}
	if near >= 0 {
		j, _, canvas := from(near)
		out = append(out, recipe{j, slices.Concat(base, patches(canvas, want))})
	}
	out = append(out, recipe{i, slices.Concat(base, still)})
	if wrong[last] > 256 {
		if copies := findNear(canvas, src, want); len(copies) > 0 {
			out = append(out, recipe{i, slices.Concat(base, copies, patches(canvas, want))})
		}
	}
	return out
}

// findNear is findCopies for content that comes from near the wrong pixels, as most does
// that moves. It doesn't look at the rest of the picture.
func findNear(canvas, src, want *plane) []op {
	const margin = 32
	b, _ := bounds(canvas, want, rect{0, 0, want.w, want.h})
	x0, y0 := max(b.x-margin, 0), max(b.y-margin, 0)
	x1, y1 := min(b.x+b.w+margin, want.w), min(b.y+b.h+margin, want.h)
	if x0 >= src.w || y0 >= src.h {
		return nil
	}
	crop := func(p *plane) *plane {
		out := newPlane(min(x1, p.w)-x0, min(y1, p.h)-y0)
		for y := range out.h {
			copy(out.row(y, 0, out.w), p.row(y0+y, x0, x0+out.w))
		}
		return out
	}
	copies := findCopies(crop(canvas), crop(src), crop(want), new(voteCache))
	for i := range copies {
		o := &copies[i]
		o.sx, o.sy, o.r.x, o.r.y = o.sx+x0, o.sy+y0, o.r.x+x0, o.r.y+y0
		canvas.copyFrom(src, *o)
	}
	return copies
}

// spare picks the image of a trail that is missed least: the older of the two that are
// most alike.
func (t trail) spare() int {
	pick, least := 0, 1<<62
	for _, m := range t {
		for k, n := range m.wrong {
			if n < least {
				pick, least = k, n
			}
		}
	}
	return pick
}

// drop takes an image out of a trail.
func (l *lane) drop(t *trail, k int) {
	l.forget((*t)[k].frame)
	*t = slices.Delete(*t, k, k+1)
	for i := range (*t)[k:] {
		m := &(*t)[k+i]
		m.wrong = slices.Delete(m.wrong, k, k+1)
	}
}
