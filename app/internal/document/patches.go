package document

import (
	"cmp"
	"slices"
)

// patches is a picture taken apart into what has one colour. Such a thing is wide, and then others
// can lie on it, or it is a stroke of a letter or a line, or one step of something that fades.
type patches struct {
	w, h  int
	px    []uint32
	of    []int32 // the patch of each pixel
	all   []patch
	spans []span
	rows  map[int32]ground // what a marked row lies on: the others in the table
}

type patch struct {
	c     uint32
	n     int32 // how many pixels it has
	edge  int32 // and how many of their sides are at another patch
	at    int32 // its first pixel
	on    int32 // the wide one that it lies on, or -1
	by    int32 // another wide one that a stroke is next to, or -1
	root  int32 // the largest one that it fades to, or itself
	votes int32
	seen  int32  // how many of its pixels were worked out,
	is    uint32 // and what they are in the other theme
	done  bool   // that is known
	exact bool   // from a twin,
	hand  bool   // or as someone chose it
	blur  bool   // or as it is the soft edge of a stroke
	twin  int8   // the one that has the patch just like this, or -1
	dim   bool   // it is seen through a layer
	wide  bool
	soft  bool // it is a step of a shadow, or of something blurred
}

// span is a part of a row that belongs to one patch.
type span struct{ x0, x1, y, of int32 }

const (
	solid  = 8  // how many pixels a stroke has that is not just the soft edge of one
	softly = 5  // how far apart two steps are at most
	stroke = 80 // how many pixels something wide has at least
	reach  = 40 // how far something is from what it lies on
)

func apart(w, h int, px []uint32) *patches {
	f := &patches{w: w, h: h, px: px, of: make([]int32, len(px))}
	find := func(i int32) int32 { // the first span of a patch stands for it at first
		for f.spans[i].of != i {
			f.spans[i].of = f.spans[f.spans[i].of].of
			i = f.spans[i].of
		}
		return i
	}
	for y, above := 0, 0; y < h; y++ {
		row, first := px[y*w:(y+1)*w], len(f.spans)
		for x := 0; x < w; {
			at, c := x, row[x]
			for x++; x < w && row[x] == c; x++ {
			}
			i := int32(len(f.spans))
			f.spans = append(f.spans, span{int32(at), int32(x), int32(y), i})
			for above < first && int(f.spans[above].x1) <= at {
				above++
			}
			for j := above; j < first && int(f.spans[j].x0) < x; j++ {
				if px[(y-1)*w+int(f.spans[j].x0)] == c {
					if a, b := find(int32(j)), find(i); a != b {
						f.spans[max(a, b)].of = min(a, b)
					}
				}
			}
		}
		above = first
	}
	number := make([]int32, len(f.spans))
	for i, s := range f.spans {
		root := find(int32(i))
		at := s.y*int32(w) + s.x0
		if root == int32(i) {
			number[i] = int32(len(f.all))
			f.all = append(f.all, patch{c: px[at], at: at, on: -1, by: -1, root: number[i], twin: -1})
		}
		n := number[root]
		f.all[n].n += s.x1 - s.x0
		for j := at; j < at+s.x1-s.x0; j++ {
			f.of[j] = n
		}
	}
	for i, s := range f.spans {
		f.spans[i].of = f.of[s.y*int32(w)+s.x0]
	}
	f.sort()
	return f
}

// sort says of each patch what it is.
func (f *patches) sort() {
	find := func(i int32) int32 {
		for f.all[i].root != i {
			f.all[i].root = f.all[f.all[i].root].root
			i = f.all[i].root
		}
		return i
	}
	fades, ends := make([]int32, len(f.all)), make([]int32, len(f.all))
	meet := func(a, b int32) {
		f.all[a].edge++
		f.all[b].edge++
		if apartBy(f.all[a].c, f.all[b].c) > softly {
			ends[a]++
			ends[b]++
			return
		}
		fades[a]++
		fades[b]++
		if a, b = find(a), find(b); a != b {
			if f.all[a].n < f.all[b].n || f.all[a].n == f.all[b].n && a > b {
				a, b = b, a
			}
			f.all[b].root = a
		}
	}
	for i := 1; i < len(f.of); i++ {
		if i%f.w != 0 && f.of[i] != f.of[i-1] {
			meet(f.of[i], f.of[i-1])
		}
		if i >= f.w && f.of[i] != f.of[i-f.w] {
			meet(f.of[i], f.of[i-f.w])
		}
	}
	for i := range f.all {
		a := &f.all[i]
		a.root = find(int32(i))
		a.soft = a.root != int32(i) && fades[i] > 4*ends[i]
		a.wide = !a.soft && a.n >= stroke && 2*a.n >= 5*a.edge
	}
}

// near is the first wide patch in one direction, other than not, and how far that is.
func (f *patches) near(not int32, x, y, dx, dy, most int) (int32, int) {
	for d := 1; d <= most; d++ {
		if x, y = x+dx, y+dy; x < 0 || y < 0 || x >= f.w || y >= f.h {
			break
		}
		if a := f.of[y*f.w+x]; a != not && f.all[a].wide {
			return a, d
		}
	}
	return -1, 0
}

var ways = [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}

// nest finds what each wide patch lies on: the larger one that is around it.
func (f *patches) nest() {
	type vote struct {
		on int32
		n  int
	}
	votes := map[int32][]vote{}
	for _, s := range f.spans {
		if !f.all[s.of].wide {
			continue
		}
		x0, x1, middle, y := int(s.x0), int(s.x1)-1, int(s.x0+s.x1)/2, int(s.y)
		for i, x := range [4]int{x0, x1, middle, middle} {
			on, _ := f.near(s.of, x, y, ways[i][0], ways[i][1], 12)
			if on < 0 || f.all[on].n <= f.all[s.of].n {
				continue
			}
			all := votes[s.of]
			k := slices.IndexFunc(all, func(v vote) bool { return v.on == on })
			if k < 0 {
				k = len(all)
				all = append(all, vote{on, 0})
			}
			all[k].n++
			votes[s.of] = all
		}
	}
	for a, all := range votes {
		f.all[a].on = slices.MaxFunc(all, func(a, b vote) int { return cmp.Or(a.n-b.n, cmp.Compare(b.on, a.on)) }).on
	}
}

// line finds the rows of tables and of menus, which are one right above the other and just as wide.
// One that is marked has cut what they lie on in two. It lies on the colour that most of them have.
func (f *patches) line() {
	type box struct{ x0, x1, y0, y1, first int32 }
	at, order := map[int32]*box{}, []int32{}
	for _, s := range f.spans {
		if !f.all[s.of].wide {
			continue
		}
		b := at[s.of]
		if b == nil {
			b = &box{s.x0, s.x1, s.y, s.y, s.of}
			at[s.of], order = b, append(order, s.of)
		}
		b.x0, b.x1, b.y1 = min(b.x0, s.x0), max(b.x1, s.x1), s.y
	}
	const gap, bent = 4, 2
	first := func(i int32) int32 {
		for at[i].first != i {
			i = at[i].first
		}
		return i
	}
	for _, i := range order {
		b := at[i]
		next, _ := f.near(i, int(b.x0+b.x1)/2, int(b.y1), 0, 1, gap)
		if next < 0 {
			continue
		}
		if c := at[next]; c.y0 > b.y1 && max(b.x0, c.x0)-min(b.x0, c.x0) <= bent && max(b.x1, c.x1)-min(b.x1, c.x1) <= bent {
			at[first(next)].first = first(i)
		}
	}
	type column struct {
		first int32
		c     uint32
	}
	type rows struct {
		column
		n, size int32
	}
	all, most := map[column]rows{}, map[int32]rows{}
	for _, i := range order {
		k := column{first(i), f.all[i].c}
		r := rows{k, all[k].n + 1, all[k].size + f.all[i].n}
		if all[k] = r; r.n > 1 && r.size > most[k.first].size {
			most[k.first] = r
		}
	}
	f.rows = map[int32]ground{}
	for _, i := range order {
		if r := most[first(i)]; r.n > 1 && r.c != f.all[i].c {
			f.rows[i] = ground{was: r.c}
		}
	}
}

// place finds the wide patch that a pixel of a stroke lies on, and another one if the pixel is
// between the two.
func (f *patches) place(at int32) (on, by int32) {
	x, y := int(at)%f.w, int(at)/f.w
	var hit [4]int32
	var far [4]int
	on, by = -1, -1
	best := reach + 1
	for i, way := range ways {
		hit[i], far[i] = f.near(-1, x, y, way[0], way[1], reach)
		if a := hit[i]; a >= 0 && (far[i] < best || far[i] == best && f.all[a].n > f.all[on].n) {
			on, best = a, far[i]
		}
	}
	next := 4
	for i, a := range hit {
		if a >= 0 && best < 4 && far[i] < next && f.all[a].c != f.all[on].c {
			by, next = a, far[i]
		}
	}
	return on, by
}

// lay finds what the strokes lie on: what most of their rows are next to.
func (f *patches) lay() {
	const enough = 16
	for _, s := range f.spans {
		a := &f.all[s.of]
		if a.wide || a.soft || a.n < solid || a.votes >= enough {
			continue
		}
		switch on, by := f.place(s.y*int32(f.w) + s.x0); {
		case on < 0:
		case a.on == on:
			a.votes++
		case a.votes == 0:
			a.on, a.by, a.votes = on, by, 1
		default:
			a.votes--
		}
	}
}
