package document

import (
	"cmp"
	"math"
	"slices"
	"sync"
	"unsafe"
)

// Guess works out what a recording looks like in the theme that it was not made in. It knows
// pictures of the same window in both: one from before the recording, and one from after it. What
// is still as it was in one of these is exact. All else goes by what its colour became there, and
// by what it lies on. A colour that was not there is guessed, and that can be wrong. So someone can
// change it.
type Guess struct {
	*known
	changed map[spot]uint32
}

// Twin is a picture as in the recording, and the same in the other theme.
type Twin struct{ From, To *Picture }

// known is what the twins tell.
type known struct {
	twins   []Twin
	page    ground              // what there is most of
	areas   map[uint32][]uint32 // what something wide became, the most common first,
	laid    map[laid]uint32     // and what it became on another wide one
	strokes map[laid]uint32     // what a stroke became on that,
	inks    map[ground][]ink    // and the most common strokes there that are no soft edges
	pixels  map[uint32]uint32   // what most pixels of a colour became,
	common  []ground            // and the most common of these
	closest sync.Map
}

// ground is what something lies on: its colour, and what that is in the other theme.
type ground struct{ was, is uint32 }

// laid is a colour that lies on something.
type laid struct {
	on ground
	c  uint32
}

type ink struct {
	ground
	n    int
	hand bool // someone chose it
}

// spot is where a colour is: on which other one, which is 0 if there is none, and as what.
type spot struct {
	on, was uint32
	as      Part
}

// Part is what in a picture has a colour.
type Part byte

const (
	Area   Part = iota
	Stroke      // of a letter, of an icon, or a line
	Layer       // over all of a picture that came before, which is seen through it
)

const (
	mostTwins = 2
	mostInks  = 16
	mostNear  = 4096
	stays     = 24 // how far a colour is from what it became, if that is as good as the same
	online    = 14 // how far a soft edge is from the line between its two colours at most
)

// NewGuess learns from pictures that were taken in both themes.
func NewGuess(twins ...Twin) *Guess {
	g := &known{twins: twins[:min(len(twins), mostTwins)], areas: map[uint32][]uint32{}, inks: map[ground][]ink{}}
	areas, pixels := tally[uint32]{}, tally[uint32]{}
	on, strokes, inks := tally[laid]{}, tally[laid]{}, tally[laid]{}
	for _, t := range g.twins {
		from, to, skip := words(t.From.Pix()), words(t.To.Pix()), make([]bool, t.From.W*t.From.H)
		for _, r := range Alike(t.From, t.To).Places { // they don't show the same there
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					skip[y*t.From.W+x] = true
				}
			}
		}
		f := apart(t.From.W, t.From.H, from)
		f.nest()
		f.lay()
		for i, c := range from {
			if a := &f.all[f.of[i]]; !skip[i] {
				pixels.add(c, to[i], 1)
				if a.wide {
					majority(&a.is, &a.votes, to[i])
				}
			}
		}
		for i := range f.all {
			a := &f.all[i]
			switch {
			case !a.wide || a.votes == 0:
				continue
			case a.on >= 0 && f.all[a.on].votes > 0:
				on.add(laid{f.ground(a.on), a.c}, a.is, int(a.n))
			}
			areas.add(a.c, a.is, int(a.n))
		}
		for i, c := range from {
			a := &f.all[f.of[i]]
			if a.wide || a.soft || skip[i] {
				continue
			}
			if a.n < solid && int(a.at) == i {
				a.on, a.by = f.place(a.at)
			}
			if a.on < 0 || a.by >= 0 || f.all[a.on].votes == 0 {
				continue
			}
			at := laid{f.ground(a.on), c}
			if strokes.add(at, to[i], 1); a.n >= solid {
				inks.add(at, to[i], 1)
			}
		}
	}
	g.pixels, g.laid, g.strokes = pixels.most(), on.most(), strokes.most()
	most := map[uint32]int{}
	for k, n := range areas {
		most[k.of] += n
		g.areas[k.of] = append(g.areas[k.of], k.is)
	}
	for c, all := range g.areas {
		slices.SortFunc(all, func(a, b uint32) int {
			return cmp.Or(areas[became[uint32]{c, b}]-areas[became[uint32]{c, a}], cmp.Compare(a, b))
		})
		if n, was := most[c], most[g.page.was]; g.page == (ground{}) || n > was || n == was && c < g.page.was {
			g.page = ground{c, all[0]}
		}
	}
	for at, is := range inks.most() {
		g.inks[at.on] = append(g.inks[at.on], ink{ground: ground{at.c, is}, n: inks[became[laid]{at, is}]})
	}
	for at, all := range g.inks {
		g.inks[at] = first(all, mostInks)
	}
	common := make([]ink, 0, len(g.pixels))
	for c, is := range g.pixels {
		common = append(common, ink{ground: ground{c, is}, n: pixels[became[uint32]{c, is}]})
	}
	for _, k := range first(common, mostNear) {
		g.common = append(g.common, k.ground)
	}
	for _, t := range g.twins { // they stay for as long as something can be worked out again
		t.From.Fold()
		t.To.Fold()
	}
	return &Guess{known: g}
}

// first are the most common ones.
func first(all []ink, n int) []ink {
	slices.SortFunc(all, func(a, b ink) int { return cmp.Or(b.n-a.n, cmp.Compare(a.was, b.was), cmp.Compare(a.is, b.is)) })
	return all[:min(len(all), n)]
}

// tally counts what things became.
type tally[K comparable] map[became[K]]int

type became[K comparable] struct {
	of K
	is uint32
}

func (t tally[K]) add(of K, is uint32, n int) { t[became[K]{of, is}] += n }

// most is what each thing became most often.
func (t tally[K]) most() map[K]uint32 {
	out := make(map[K]uint32, len(t))
	for k, n := range t {
		if is, ok := out[k.of]; !ok || n > t[became[K]{k.of, is}] || n == t[became[K]{k.of, is}] && k.is < is {
			out[k.of] = k.is
		}
	}
	return out
}

// majority takes the next one of many. In the end is what more than half of them are.
func majority[T comparable](is *T, votes *int32, next T) {
	switch {
	case *votes == 0:
		*is, *votes = next, 1
	case *is == next:
		*votes++
	default:
		*votes--
	}
}

func words(pix []byte) []uint32 { return unsafe.Slice((*uint32)(unsafe.Pointer(&pix[0])), len(pix)/4) }

func (f *patches) ground(i int32) ground { return ground{f.all[i].c, f.all[i].is} }

// sides are the pixels of a twin.
type sides struct{ from, to []uint32 }

// match finds the patches that have the same outline in a twin.
func (f *patches) match(twins []sides) {
	same, not := make([][mostTwins]int32, len(f.all)), make([][mostTwins]int32, len(f.all))
	for _, s := range f.spans {
		if f.all[s.of].n < solid {
			continue
		}
		row := int(s.y) * f.w
		for k, t := range twins {
			for _, e := range [2][2]int{{int(s.x0), int(s.x0) - 1}, {int(s.x1) - 1, int(s.x1)}} {
				in, out := row+e[0], row+e[1]
				if f.px[in] == t.from[in] && (e[1] < 0 || e[1] >= f.w || f.px[out] == t.from[out]) {
					same[s.of][k]++
				} else {
					not[s.of][k]++
				}
			}
		}
	}
	for i := range f.all {
		a := &f.all[i]
		for k := range twins {
			if same[i][k] > not[i][k] && (a.twin < 0 || same[i][k] > same[i][a.twin]) {
				a.twin = int8(k)
			}
		}
	}
}

// nearest has the twin first that a picture has more in common with. What looks alike in both of
// them can still be different in the other theme.
func nearest(w int, px []uint32, twins []sides) []sides {
	if len(twins) < mostTwins {
		return twins
	}
	var same [mostTwins]int
	for k, t := range twins {
		for y := 0; y < len(px); y += w {
			a, b := px[y:y+w], t.from[y:y+w]
			if slices.Equal(a, b) {
				same[k] += w
				continue
			}
			for i, c := range a {
				if c == b[i] {
					same[k]++
				}
			}
		}
	}
	if same[1] > same[0] {
		return []sides{twins[1], twins[0]}
	}
	return twins
}

// one works out a picture, and says which colours in it are worked out. v is the layer in it, if
// there is one.
func (g *Guess) one(w, h int, px []uint32, twins []sides, v *veil) (out []uint32, tints []Tint) {
	twins = nearest(w, px, twins)
	f := apart(w, h, px)
	f.nest()
	f.line()
	f.lay()
	f.match(twins)
	out = make([]uint32, len(px))
	through := 0
	if v != nil {
		for i, c := range px {
			if k := f.all[f.of[i]].twin; k >= 0 && twins[k].from[i] == c {
				continue // that is known, and no guess
			}
			if v.fits(c, v.from[i]) {
				out[i] = v.over(v.to[i])
				through++
			}
		}
	}
	g.colourAreas(f, out, twins, v)
	d := g.strokesOf(f, twins)
	left := int32(-1) // the last wide patch in the row
	for _, s := range f.spans {
		a := &f.all[s.of]
		if s.x0 == 0 {
			left = -1
		}
		if a.wide {
			left = s.of
		}
		for i, end := s.y*int32(w)+s.x0, s.y*int32(w)+s.x1; i < end; i++ {
			switch {
			case out[i] != 0:
				continue
			case a.twin >= 0 && twins[a.twin].from[i] == a.c:
				out[i] = twins[a.twin].to[i]
				continue
			case !a.wide:
				if to, ok := d.asKnown(i, a, left); ok {
					out[i] = to
					continue
				}
				d.colour(a)
			}
			out[i] = a.is&0xffffff | a.c&0xff000000
			a.seen++
		}
	}
	return out, g.tints(f, v, through)
}

// colourAreas finds the colours of what is wide. The largest are first, as others lie on them.
func (g *Guess) colourAreas(f *patches, out []uint32, twins []sides, v *veil) {
	var all []int32
	for i := range f.all {
		if f.all[i].wide {
			all = append(all, int32(i))
		}
	}
	slices.SortFunc(all, func(a, b int32) int { return cmp.Or(cmp.Compare(f.all[b].n, f.all[a].n), cmp.Compare(a, b)) })
	through := make(map[int32]int32)
	for _, s := range f.spans {
		a := &f.all[s.of]
		if !a.wide {
			continue
		}
		at := s.y*int32(f.w) + s.x0
		if out[at] != 0 {
			through[s.of] += s.x1 - s.x0
		}
		step := int32(1)
		if a.n > 5*stroke { // of a large one, some of it is enough
			step = 4
		}
		for i := at; i < at+s.x1-s.x0; i += step {
			if out[i] != 0 {
				majority(&a.is, &a.votes, out[i])
			} else if a.twin >= 0 && twins[a.twin].from[i] == a.c {
				majority(&a.is, &a.votes, twins[a.twin].to[i])
			}
		}
	}
	for i, n := range through {
		f.all[i].dim = 2*n > f.all[i].n
	}
	for _, i := range all {
		a := &f.all[i]
		if a.exact = a.votes > 0; a.exact {
			continue
		}
		at, on, small := g.page, uint32(0), false
		if a.on >= 0 && f.all[a.on].dim && g.above(v, a.c) {
			a.on = -1 // a dialog is not a part of what it dims
		}
		if a.on >= 0 {
			b := &f.all[a.on]
			at, on, small = f.ground(a.on), b.c, b.n > 50*a.n
		}
		if r, ok := f.rows[i]; ok {
			r.is = g.area(at, r.was, false, true)
			f.rows[i] = r
			at, on, small = r, r.was, false
		}
		if a.is, a.hand = g.changed[spot{on, a.c, Area}]; !a.hand {
			a.is = g.area(at, a.c, small, int(a.n) > len(f.px)/200)
		}
	}
}

// above says that a colour is not seen through a layer, but on it.
func (g *known) above(v *veil, c uint32) bool {
	if v.k < .02 {
		return true
	}
	under, about := channels(c), 2+1/v.k
	for i := range under {
		if under[i] = (under[i] - v.add[i]) / v.k; under[i] < -about || under[i] > 255+about {
			return true
		}
	}
	for was := range g.areas {
		if float64(apartBy(was, pixel(under))) <= about {
			return false
		}
	}
	return g.areas[c] != nil
}

// area is what something wide of a colour is, on something wider.
func (g *Guess) area(on ground, c uint32, small, large bool) uint32 {
	if c>>24 == 0 {
		return c
	}
	if is, ok := g.laid[laid{on, c}]; ok {
		return is
	}
	if c == on.was {
		return on.is
	}
	if apartBy(on.was, on.is) <= stays && on != g.page { // that stays, so this does too
		return tinted(on, c)
	}
	for _, is := range g.areas[c] {
		if !small || stands(on, ground{c, is}) {
			return is
		}
	}
	if !large {
		if is, ok := g.strokes[laid{on, c}]; ok {
			return is
		}
		if is, ok := g.pixels[c]; ok && stands(on, ground{c, is}) {
			return is
		}
	} else if math.Abs(light(c)-light(on.was)) > .5 {
		return c // like a dark footer on a light page, which is dark in both
	}
	return tinted(on, c)
}

// drawn has the colours of what is not wide.
type drawn struct {
	g     *Guess
	f     *patches
	twins []sides
	inks  map[ground][]ink // those in this picture
	made  map[laid]uint32
}

func (g *Guess) strokesOf(f *patches, twins []sides) *drawn {
	d := &drawn{g: g, f: f, twins: twins, inks: map[ground][]ink{}, made: map[laid]uint32{}}
	inks := map[ground][]ink{}
	var all []int32
	for i := range f.all {
		if a := &f.all[i]; !a.wide && !a.soft && a.n >= solid {
			all = append(all, int32(i))
		}
	}
	slices.SortFunc(all, func(a, b int32) int { return cmp.Or(cmp.Compare(f.all[b].n, f.all[a].n), cmp.Compare(a, b)) })
	for _, i := range all {
		a := &f.all[i]
		if a.twin >= 0 && twins[a.twin].from[a.at] == a.c {
			a.is, a.done = twins[a.twin].to[a.at], true
		}
		if d.colour(a); a.on < 0 || a.by >= 0 || a.blur {
			continue
		}
		at := f.ground(a.on)
		k := slices.IndexFunc(inks[at], func(k ink) bool { return k.was == a.c })
		if k < 0 {
			k = len(inks[at])
			inks[at] = append(inks[at], ink{ground: ground{a.c, a.is}, hand: a.hand})
		}
		inks[at][k].n += int(a.n)
	}
	for at, all := range inks {
		d.inks[at] = first(all, mostInks)
	}
	clear(d.made) // now there is more to go by
	return d
}

// asKnown is what a pixel of a stroke is in a twin, if everything next to it is the same there, and
// the wide patch that it lies on too. That is the one to its left, or else it takes longer to find.
func (d *drawn) asKnown(at int32, a *patch, on int32) (uint32, bool) {
	if on < 0 {
		d.colour(a)
		on = a.on
	}
	w := d.f.w
	x, y := int(at)%w, int(at)/w
	for k, t := range d.twins {
		same := on < 0 || int(d.f.all[on].twin) == k
		for v := max(0, y-1); same && v <= min(d.f.h-1, y+1); v++ {
			from, to := v*w+max(0, x-1), v*w+min(w, x+2)
			same = slices.Equal(d.f.px[from:to], t.from[from:to])
		}
		if same {
			return t.to[at], true
		}
	}
	return 0, false
}

// colour finds the colour of a stroke, or of a step of something soft.
func (d *drawn) colour(a *patch) {
	if a.done {
		return
	}
	a.done = true
	f, g := d.f, d.g
	if a.c>>24 == 0 {
		a.is = a.c
		return
	}
	if a.soft {
		switch b := &f.all[a.root]; {
		case !b.wide: // it is blurred all over
			a.is = g.near(a.c)
		case shadow(b.c, a.c):
			a.is, a.hand = shaded(f.ground(a.root), a.c), b.hand
		default:
			a.is, a.hand = tinted(f.ground(a.root), a.c), b.hand
		}
		return
	}
	if a.n < solid {
		a.on, a.by = f.place(a.at)
	}
	if a.on < 0 { // it is in a photo, or in something like it
		if is, ok := g.pixels[a.c]; ok {
			a.is = is
		} else {
			a.is = a.c
		}
		return
	}
	on := f.ground(a.on)
	if is, ok := g.changed[spot{on.was, a.c, Stroke}]; ok && a.n >= solid {
		a.is, a.hand = is, true
		return
	}
	if a.by >= 0 {
		by := f.ground(a.by)
		if part, off := share(on.was, by.was, a.c); off < online {
			a.is = blend(on.is, by.is, part)
			return
		}
	}
	at := laid{on, a.c}
	if b, part := d.touches(a); b != nil {
		is, ok := g.strokes[at]
		if a.blur, a.hand = true, b.hand; !ok || b.hand {
			is = blend(on.is, b.is, part)
		}
		a.is = is
		return
	}
	is, ok := d.made[at]
	if !ok {
		is = d.stroke(at)
		d.made[at] = is
	}
	a.is = is
}

// touches finds the stroke that another one is the soft edge of, and how much of that is in it.
func (d *drawn) touches(a *patch) (found *patch, part float64) {
	f, best := d.f, float64(online)
	x, y, on := int(a.at)%f.w, int(a.at)/f.w, f.all[a.on].c
	for v := max(0, y-1); v <= min(f.h-1, y+1); v++ {
		for u := max(0, x-1); u <= min(f.w-1, x+1); u++ {
			b := &f.all[f.of[v*f.w+u]]
			if b.wide || b.soft || b.blur || !b.done || b.n < solid || b.n <= a.n || b.on != a.on || distance(on, b.c) <= 40 {
				continue
			}
			if p, off := share(on, b.c, a.c); off < best {
				found, part, best = b, p, off
			}
		}
	}
	return found, part
}

// stroke is what a stroke of a colour is, on something wide.
func (d *drawn) stroke(at laid) uint32 {
	g, on, c := d.g, at.on, at.c
	if c == on.was {
		return on.is
	}
	if len(g.changed) > 0 {
		if k, part := closestInk(d.inks[on], on.was, c); k.hand {
			return blend(on.is, k.is, part)
		}
	}
	if is, ok := g.strokes[at]; ok {
		return is
	}
	if apartBy(on.was, on.is) <= stays {
		return tinted(on, c)
	}
	for _, all := range [2][]ink{d.inks[on], g.inks[on]} { // the soft edge of a letter is so much of its colour
		if k, part := closestInk(all, on.was, c); k.n > 0 {
			return blend(on.is, k.is, part)
		}
	}
	if is, ok := g.pixels[c]; ok && stands(on, ground{c, is}) {
		return is
	}
	return tinted(on, c)
}

// closestInk finds the one that a colour is the soft edge of, and how much of it there is.
func closestInk(all []ink, on, c uint32) (found ink, part float64) {
	best := float64(online)
	for _, k := range all {
		if p, off := share(on, k.was, c); off < best && distance(on, k.was) > 40 {
			found, part, best = k, p, off
		}
	}
	return found, part
}

// near is a colour that goes along with the closest one that is known.
func (g *known) near(c uint32) uint32 {
	if is, ok := g.pixels[c]; ok {
		return is
	}
	if is, ok := g.closest.Load(c); ok {
		return is.(uint32)
	}
	best, to := math.Inf(1), ground{c, c}
	for _, k := range g.common {
		if d := distance(k.was, c); d < best {
			best, to = d, k
		}
	}
	a, b, v := channels(to.was), channels(to.is), channels(c)
	for i := range v {
		v[i] += b[i] - a[i]
	}
	is := pixel(v)
	g.closest.Store(c, is)
	return is
}

// Tint is a colour in a picture that was worked out.
type Tint struct {
	Part   Part
	On     Shade // what it lies on. If there is nothing, it is that itself
	Shade  Shade
	Pixels int
	at     spot
	by     *known
}

// Same says that two are the same colour in the same place, whatever became of it.
func (t Tint) Same(u Tint) bool { return t.by == u.by && t.at == u.at }

// Shade is a colour as it was recorded, and as it is in the other theme.
type Shade struct{ Was, Is [3]uint8 }

func shadeOf(g ground) Shade {
	rgb := func(c uint32) [3]uint8 { return [3]uint8{uint8(c), uint8(c >> 8), uint8(c >> 16)} }
	return Shade{rgb(g.was), rgb(g.is)}
}

// tints are the colours that were worked out, the most common first.
func (g *known) tints(f *patches, v *veil, through int) []Tint {
	found := map[spot]*Tint{}
	add := func(at spot, on, is ground, n int) {
		t := found[at]
		if t == nil {
			t = &Tint{Part: at.as, On: shadeOf(on), Shade: shadeOf(is), at: at, by: g}
			found[at] = t
		}
		t.Pixels += n
	}
	for i := range f.all {
		a := &f.all[i]
		if a.seen == 0 || a.exact || a.soft || a.c>>24 == 0 || !a.wide && (a.n < solid || a.on < 0 || a.by >= 0 || a.blur) {
			continue
		}
		is, at := f.ground(int32(i)), spot{was: a.c, as: Area}
		on := is
		if a.on >= 0 {
			on = f.ground(a.on)
			at.on = on.was
		}
		if r, ok := f.rows[int32(i)]; ok {
			on, at.on = r, r.was
		}
		if !a.wide {
			if at.as = Stroke; is == on { // the hole in a letter
				continue
			}
		}
		add(at, on, is, int(a.seen))
	}
	if through > 0 {
		add(spot{was: v.layer.was, as: Layer}, v.layer, v.layer, through)
	}
	out := make([]Tint, 0, len(found))
	for _, t := range found {
		out = append(out, *t)
	}
	slices.SortFunc(out, func(a, b Tint) int {
		return cmp.Or(b.Pixels-a.Pixels, cmp.Compare(a.at.was, b.at.was), cmp.Compare(a.at.on, b.at.on), cmp.Compare(a.at.as, b.at.as))
	})
	return out
}

// veil is a layer over a picture that came before, such as one that dims a page behind a dialog.
type veil struct {
	from, to  []uint32   // that picture, in both themes
	k         float64    // how much of it is seen
	add, adds [3]float64 // and what comes to that, in both
	layer     ground
}

func (v *veil) fits(c, under uint32) bool {
	a, b := channels(under), channels(c)
	for i := range a {
		if math.Abs(v.k*a[i]+v.add[i]-b[i]) > 2.5 {
			return false
		}
	}
	return true
}

func (v *veil) over(c uint32) uint32 {
	a := channels(c)
	for i := range a {
		a[i] = v.k*a[i] + v.adds[i]
	}
	return pixel(a)
}

// some goes over the pixels of a picture, one in 25.
func some(w, h int, do func(i int)) {
	for y := 2; y < h; y += 5 {
		for x := y * 3 % 5; x < w; x += 5 {
			do(y*w + x)
		}
	}
}

// mostly says that more than two thirds of a picture are as in another one.
func mostly(w, h int, px, other []uint32) bool {
	all, moved := 0, 0
	some(w, h, func(i int) {
		if all++; px[i] != other[i] {
			moved++
		}
	})
	return moved*3 < all
}

// veiled finds a layer over the picture under, if there is one, and says how much of it comes out
// right.
func (g *Guess) veiled(w, h int, px, under []uint32) (*veil, int) {
	type pair struct{ u, c uint32 }
	all, count, below := 0, map[pair]int{}, map[uint32]int{}
	some(w, h, func(i int) {
		all++
		count[pair{under[i], px[i]}]++
		below[under[i]]++
	})
	plain := uint32(0) // what there is most of under it
	for u, n := range below {
		if n > below[plain] || n == below[plain] && u < plain {
			plain = u
		}
	}
	top := make([]pair, 0, len(count))
	for q := range count {
		if q.u != q.c {
			top = append(top, q)
		}
	}
	slices.SortFunc(top, func(a, b pair) int {
		return cmp.Or(count[b]-count[a], cmp.Compare(a.u, b.u), cmp.Compare(a.c, b.c))
	})
	// Two colours say what the layer is, if most of the others then come out right. What stands out
	// under it has to be seen through it, or this is just another picture.
	var best *veil
	most := 0
	top = top[:min(len(top), 12)]
	for i, a := range top {
		for _, b := range top[i+1:] {
			d := light(a.u) - light(b.u)
			if math.Abs(d) < .15 {
				continue
			}
			v := &veil{from: under, k: (light(a.c) - light(b.c)) / d}
			if v.k < 0 || v.k > .98 {
				continue
			}
			u, c := channels(a.u), channels(a.c)
			for j := range u {
				v.add[j] = c[j] - v.k*u[j]
			}
			n, stands, seen := 0, 0, 0
			for q, m := range count {
				fits := v.fits(q.c, q.u)
				if fits && q.c != q.u {
					n += m
				}
				if v.k*float64(apartBy(q.u, plain)) > 5 {
					if stands += m; fits {
						seen += m
					}
				}
			}
			if n > most && seen > 0 && seen*4 >= stands {
				most, best = n, v
			}
		}
	}
	if best == nil || most*5 < all*2 {
		return nil, 0
	}
	c := best.add
	for j := range c {
		c[j] /= 1 - best.k
	}
	best.layer = ground{pixel(c), pixel(c)} // mostly it is black in both
	if l := light(pixel(c)); apartBy(best.layer.was, g.page.was) <= 6 && l > .05 || l > .7 && light(g.page.was) > .7 {
		best.layer.is = tinted(g.page, best.layer.was)
	}
	near, was := 13, best.layer.was // while it fades in, it can't be told so exactly
	for at, is := range g.changed {
		if d := apartBy(at.was, was); at.as == Layer && (d < near || d == near && at.was < best.layer.was) {
			best.layer, near = ground{at.was, is}, d
		}
	}
	best.adds = channels(best.layer.is)
	for j := range best.adds {
		best.adds[j] *= 1 - best.k
	}
	return best, most
}
