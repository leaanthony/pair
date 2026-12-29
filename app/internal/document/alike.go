package document

import (
	"image"
	"math"
	"slices"
)

// Two pictures of the same thing in light and in dark differ in nearly every colour, but
// text, icons and lines are in the same places. Alike compares those.

// Likeness is what is the same in two pictures, whatever their colours.
type Likeness struct {
	Drawn  int               // how many small squares have something drawn in them
	Unlike int               // in how many of these it is not the same thing
	Turned int               // and in how many it is, but bright and dark have changed places
	Faint  int               // and in how many only one has something, but hardly to be seen
	Odd    int               // and how far the colours are apart: a square that has a strong one in one only is 1
	Moved  int               // and in how many something is strong, or has a colour, that is so elsewhere in the other
	Places []image.Rectangle // where they are unlike, a few pixels around it included
}

// Closer says that a picture is more like a third one than another is, which has the
// likeness than. Two of them may differ only in which button is chosen, or which row is
// tinted. So everything counts that speaks against a picture. What the themes themselves do
// speaks against both. A square with something in one of them only is worse than one that has
// something in both, however faint. Else a page without a caption would do for one with it.
func (l Likeness) Closer(than Likeness) bool {
	against := func(l Likeness) int { return 2*(l.Unlike+l.Faint+l.Moved) + l.Odd + l.Drawn - l.Turned }
	return against(l) < against(than)
}

// Other says that one of the pictures is in light and the other in dark: a good part of
// the text is bright on dark in one, and dark on bright in the other.
func (l Likeness) Other() bool { return l.Turned*5 > l.Drawn }

// Same is the share of what is drawn that is the same, from 0 to 1.
func (l Likeness) Same() float64 {
	if l.Drawn == 0 {
		return 1
	}
	return 1 - float64(l.Unlike)/float64(l.Drawn)
}

const (
	cell = 12 // the side of a square: a few letters at most
	// frame is how wide the line around a window is at most, which is no part of what it shows.
	// Windows has a dark one in both themes, so that only a light page sets it off.
	frame = 2
	// strong is the contrast in a square that something is drawn in, of 255. Shadows, and
	// lines that one theme has and the other hides, have less.
	strong = 48
	// blank is the contrast up to which a square is empty beside one that is not.
	blank = 10
	// even is the contrast of a square with nothing in it at all.
	even = 2
	// follows is how far the brightness in one square must go with that in the other, or
	// against it, as a correlation. The same text gives 0.9 and more, other text about 0.2,
	// and text that has a cursor on it in one of them only up to 0.8.
	follows = .8
)

// Alike compares two pictures of one size. Others have nothing in common.
func Alike(a, b *Picture) Likeness {
	if a == nil || b == nil {
		return Likeness{Drawn: 1, Unlike: 1}
	}
	if a.W != b.W || a.H != b.H {
		n := (a.W/cell + 1) * (a.H/cell + 1)
		return Likeness{Drawn: n, Unlike: n, Odd: n, Moved: n, Places: []image.Rectangle{image.Rect(0, 0, a.W, a.H)}}
	}
	if a == b {
		return Likeness{}
	}
	p, q := a.Pix(), b.Pix()
	cols, rows := (a.W+cell-1)/cell, (a.H+cell-1)/cell
	is, unlike := make([]verdict, cols*rows), make([]bool, cols*rows)
	hues := make([][2]hue, cols*rows)
	inside := image.Rect(0, 0, a.W, a.H)
	if min(a.W, a.H) > 4*cell { // an icon has none
		inside = inside.Inset(frame)
	}
	spread(rows, func(y int) {
		for x := range cols {
			i, at := y*cols+x, image.Rect(x*cell, y*cell, x*cell+cell, y*cell+cell).Intersect(inside)
			if !at.Empty() {
				is[i], hues[i] = compare(p, q, a.W, at), [2]hue{hueOf(p, a.W, at), hueOf(q, a.W, at)}
			}
		}
	})
	var l Likeness
	for i, v := range is {
		switch v {
		case differ:
			unlike[i] = true
			l.Unlike++
			l.Drawn++
		case agree, weaker, stronger:
			l.Drawn++
		case turned:
			l.Drawn++
			l.Turned++
		case hint:
			l.Faint++
		}
	}
	apart := 0.
	for _, h := range hues {
		apart += min(1, hue{h[0].red - h[1].red, h[0].blue - h[1].blue}.far()/strong)
	}
	l.Odd = int(apart)
	l.Moved = len(moved(areas(is, cols, weaker), areas(is, cols, stronger), len(is)))
	for _, i := range moved(tints(hues, cols, 0), tints(hues, cols, 1), len(is)) {
		unlike[i] = true
		l.Moved++
	}
	l.Places = places(unlike, cols, a.W, a.H)
	return l
}

// verdict is about a square of two pictures.
type verdict byte

const (
	nothing  verdict = iota // there is nothing to compare
	agree                   // both have the same thing
	weaker                  // or can have: it is strong in the first, and faint in the second
	stronger                // or the other way round
	turned                  // but what is bright in one is dark in the other
	differ                  // or not
	hint                    // one of them has something that can hardly be seen
)

// hue is how far a colour is from grey: its red and its blue, less its brightness.
type hue struct{ red, blue float64 }

func (h hue) far() float64 { return math.Hypot(h.red, h.blue) }

// hueOf is that of a square on the whole.
func hueOf(pix []byte, wide int, at image.Rectangle) hue {
	var red, green, blue int
	for y := at.Min.Y; y < at.Max.Y; y++ {
		row := pix[(y*wide+at.Min.X)*4 : (y*wide+at.Max.X)*4]
		for i := 0; i+3 < len(row); i += 4 {
			k := int(row[i+3])
			red, green, blue = red+k*int(row[i]), green+k*int(row[i+1]), blue+k*int(row[i+2])
		}
	}
	n := 255 * float64(at.Dx()*at.Dy())
	r, g, b := float64(red)/n, float64(green)/n, float64(blue)/n
	v := .299*r + .587*g + .114*b
	return hue{r - v, b - v}
}

// area is some squares next to each other that have the same in common.
type area struct {
	squares []int
	size    image.Point // counted in squares
	hue                 // of all of them together, if it is about colours
}

// areas are those with one verdict.
func areas(is []verdict, cols int, v verdict) (all []area) {
	on := make([]bool, len(is))
	for i := range is {
		on[i] = is[i] == v
	}
	for _, at := range groups(on, cols, 1) {
		all = append(all, area{squares: at, size: around(at, cols).Size()})
	}
	return all
}

// tints are those that have a colour in one of the pictures, and none in the other.
func tints(hues [][2]hue, cols, which int) (all []area) {
	on := make([]bool, len(hues))
	for i, h := range hues {
		on[i] = h[which].far() >= strong && h[1-which].far() <= h[which].far()/4
	}
	for _, at := range groups(on, cols, 1) {
		a := area{squares: at, size: around(at, cols).Size()}
		for _, i := range at {
			a.hue = hue{a.red + hues[i][which].red, a.blue + hues[i][which].blue}
		}
		all = append(all, a)
	}
	return all
}

// moved are the squares of what is in one place in the first picture, and in another one in
// the second: another button, tab or row is chosen. A theme can take something away as well,
// and use it for something else. But things to choose from are of one height or of one width,
// and none is many times as large as another.
func moved(lost, found []area, all int) (at []int) {
	pair := func(p, q area) bool {
		few, many, by := min(len(p.squares), len(q.squares)), max(len(p.squares), len(q.squares)), p.size.Sub(q.size)
		return many <= 8*few && many <= all/8 && min(max(by.X, -by.X), max(by.Y, -by.Y)) <= 1 &&
			p.red*q.red+p.blue*q.blue >= follows*p.far()*q.far()
	}
	for _, side := range [2][2][]area{{lost, found}, {found, lost}} {
		for _, p := range side[0] {
			if slices.ContainsFunc(side[1], func(q area) bool { return pair(p, q) }) {
				at = append(at, p.squares...)
			}
		}
	}
	return at
}

// compare looks at a square of two pictures, which are wide pixels wide.
func compare(a, b []byte, wide int, at image.Rectangle) verdict {
	var sa, sb, saa, sbb, sab, n float64
	lowA, lowB, highA, highB := 255., 255., 0., 0.
	for y := at.Min.Y; y < at.Max.Y; y++ {
		from, to := (y*wide+at.Min.X)*4, (y*wide+at.Max.X)*4
		p, q := a[from:to], b[from:to]
		for i := 0; i+3 < len(p); i += 4 {
			u, v := brightness(p[i:i+4]), brightness(q[i:i+4])
			sa, sb, saa, sbb, sab, n = sa+u, sb+v, saa+u*u, sbb+v*v, sab+u*v, n+1
			lowA, highA, lowB, highB = min(lowA, u), max(highA, u), min(lowB, v), max(highB, v)
		}
	}
	less, more, first := min(highA-lowA, highB-lowB), max(highA-lowA, highB-lowB), highA-lowA > highB-lowB
	switch {
	case more < strong && more > 2*even && less <= even:
		return hint
	case more < strong:
		return nothing
	case less <= blank && !(first && brink(a, b, wide, at) || !first && brink(b, a, wide, at)):
		return differ // it is in one of them only
	case less < strong && first: // a line in one theme can be the edge of an area in the other
		return weaker
	case less < strong:
		return stronger
	}
	along := (sab - sa*sb/n) / math.Sqrt((saa-sa*sa/n)*(sbb-sb*sb/n))
	if math.Abs(along) < follows { // a faint line beside it can be in one of them only
		along = strongly(a, b, wide, at)
	}
	switch {
	case along <= -follows:
		return turned
	case along >= follows, pictured(a, b, wide, at),
		mapped(a, b, wide, at) && mapped(b, a, wide, at),
		outlined(a, b, wide, at):
		return agree
	}
	return differ
}

// brink says that all there is in a square of a picture is a line at its very edge, and that
// in the other picture something begins right behind it.
func brink(a, b []byte, wide int, at image.Rectangle) bool {
	return contrast(a, wide, at.Inset(1)) <= blank && contrast(b, wide, at.Inset(-1)) > blank
}

func contrast(pix []byte, wide int, at image.Rectangle) float64 {
	low, high := 255., 0.
	at = at.Intersect(image.Rect(0, 0, wide, len(pix)/4/wide))
	for y := at.Min.Y; y < at.Max.Y; y++ {
		for i := (y*wide + at.Min.X) * 4; i < (y*wide+at.Max.X)*4; i += 4 {
			v := brightness(pix[i : i+4])
			low, high = min(low, v), max(high, v)
		}
	}
	return high - low
}

// strongly is how far what is strong in one square follows that in the other. The rest is
// taken for the paper that it is on, which is what most of the square has.
func strongly(a, b []byte, wide int, at image.Rectangle) float64 {
	only := func(pix []byte) []float64 {
		v := make([]float64, 0, cell*cell)
		low, high := 255., 0.
		for y := at.Min.Y; y < at.Max.Y; y++ {
			for i := (y*wide + at.Min.X) * 4; i < (y*wide+at.Max.X)*4; i += 4 {
				b := brightness(pix[i : i+4])
				v, low, high = append(v, b), min(low, b), max(high, b)
			}
		}
		limit, more := min(strong, (high-low)*3/8), 0
		for _, b := range v {
			if b < low+limit {
				more++
			} else if b > high-limit {
				more--
			}
		}
		paper := low
		if more < 0 {
			paper = high
		}
		for i, b := range v {
			if v[i] = b - paper; math.Abs(v[i]) < limit {
				v[i] = 0
			}
		}
		return v
	}
	var sa, sb, saa, sbb, sab, n float64
	q := only(b)
	for i, u := range only(a) {
		sa, sb, saa, sbb, sab, n = sa+u, sb+q[i], saa+u*u, sbb+q[i]*q[i], sab+u*q[i], n+1
	}
	return (sab - sa*sb/n) / math.Sqrt((saa-sa*sa/n)*(sbb-sb*sb/n))
}

// mapped says that the pixels of each tone in one square have one tone in the other as well,
// whatever that is. Three colours next to each other are rarely in the same order of
// brightness in light and in dark. This is known as the correlation ratio.
func mapped(a, b []byte, wide int, at image.Rectangle) bool {
	const tones = 16
	var sum, n [tones]float64
	var all, squares, count float64
	for y := at.Min.Y; y < at.Max.Y; y++ {
		for i := (y*wide + at.Min.X) * 4; i < (y*wide+at.Max.X)*4; i += 4 {
			k, v := int(brightness(a[i:i+4]))*tones/256, brightness(b[i:i+4])
			sum[k], n[k] = sum[k]+v, n[k]+1
			all, squares, count = all+v, squares+v*v, count+1
		}
	}
	left := squares // what differs among the pixels of one tone
	for k, s := range sum {
		if n[k] > 0 {
			left -= s * s / n[k]
		}
	}
	return left <= (1-follows*follows)*(squares-all*all/count)
}

// outlined says that wherever one square has a strong step from a pixel to the next, the other
// has a step as well. The knob of a switch can be bright all over in the dark, and have only a
// thin line around it in light. A light that is on in one of them only has a colour there.
func outlined(a, b []byte, wide int, at image.Rectangle) bool {
	step := func(pix []byte, x, y int) (most float64) {
		tone := func(p image.Point) float64 { return brightness(pix[(p.Y*wide+p.X)*4 : (p.Y*wide+p.X)*4+4]) }
		v := tone(image.Pt(x, y))
		for _, next := range [4]image.Point{{x - 1, y}, {x + 1, y}, {x, y - 1}, {x, y + 1}} {
			if next.In(at) {
				most = max(most, math.Abs(v-tone(next)))
			}
		}
		return most
	}
	edges, vividA, vividB := false, false, false
	for y := at.Min.Y; y < at.Max.Y; y++ {
		for x := at.Min.X; x < at.Max.X; x++ {
			p, q := step(a, x, y), step(b, x, y)
			if max(p, q) >= strong && min(p, q) < blank {
				return false
			}
			edges = edges || max(p, q) >= strong // a photo can have none, and goes with any other
			one := image.Rect(x, y, x+1, y+1)
			vividA, vividB = vividA || hueOf(a, wide, one).far() >= strong, vividB || hueOf(b, wide, one).far() >= strong
		}
	}
	return edges && vividA == vividB
}

// pictured says that a square has a part of an icon or a photo in it that is the same in
// both pictures, while what is around that changes with the theme.
func pictured(a, b []byte, wide int, at image.Rectangle) bool {
	var own, more, less int
	var su, sv, suu, svv, suv, n float64
	low, high := 255., 0.
	for y := at.Min.Y; y < at.Max.Y; y++ {
		from, to := (y*wide+at.Min.X)*4, (y*wide+at.Max.X)*4
		p, q := a[from:to], b[from:to]
		for i := 0; i+3 < len(p); i += 4 {
			u, v := brightness(p[i:i+4]), brightness(q[i:i+4])
			if near(p[i:i+4], q[i:i+4]) {
				own, low, high = own+1, min(low, u), max(high, u)
				continue
			}
			if u > v {
				more++
			} else {
				less++
			}
			su, sv, suu, svv, suv, n = su+u, sv+v, suu+u*u, svv+v*v, suv+u*v, n+1
		}
	}
	// One colour alone is no picture: text in one theme can have that of the paper in the
	// other, and be in only one of the two.
	if own < cell || high-low < 2*blank {
		return false
	}
	// The paper around it is brighter in one of them, and its edge is a mixture of both.
	if more == 0 || less == 0 {
		return true
	}
	return math.Abs(suv-su*sv/n) >= follows*math.Sqrt((suu-su*su/n)*(svv-sv*sv/n)) // there is text beside it
}

func near(p, q []byte) bool {
	for i := range p {
		if d := int(p[i]) - int(q[i]); d < -2 || d > 2 {
			return false
		}
	}
	return true
}

// brightness is that of a pixel over grey, as what shows through is not known.
func brightness(p []byte) float64 {
	v := .299*float64(p[0]) + .587*float64(p[1]) + .114*float64(p[2])
	if p[3] == 255 {
		return v
	}
	k := float64(p[3]) / 255
	return v*k + 128*(1-k)
}

// groups joins squares that are at most so far from each other.
func groups(on []bool, cols, far int) (all [][]int) {
	seen := make([]bool, len(on))
	for start := range on {
		if !on[start] || seen[start] {
			continue
		}
		seen[start] = true
		at := []int{start}
		for n := 0; n < len(at); n++ {
			x, y := at[n]%cols, at[n]/cols
			for v := max(0, y-far); v <= min(len(on)/cols-1, y+far); v++ {
				for u := max(0, x-far); u <= min(cols-1, x+far); u++ {
					if j := v*cols + u; on[j] && !seen[j] {
						seen[j] = true
						at = append(at, j)
					}
				}
			}
		}
		all = append(all, at)
	}
	return all
}

// around is the part of the picture that some squares are in, counted in squares.
func around(squares []int, cols int) (r image.Rectangle) {
	for _, i := range squares {
		r = r.Union(image.Rect(i%cols, i/cols, i%cols+1, i/cols+1))
	}
	return r
}

// places are the parts of a picture with squares that are marked.
func places(on []bool, cols, w, h int) (out []image.Rectangle) {
	for _, squares := range groups(on, cols, 2) {
		at := around(squares, cols)
		out = append(out, image.Rect(at.Min.X*cell, at.Min.Y*cell, at.Max.X*cell, at.Max.Y*cell).Inset(-cell/2).Intersect(image.Rect(0, 0, w, h)))
	}
	slices.SortFunc(out, func(p, q image.Rectangle) int { return q.Dx()*q.Dy() - p.Dx()*p.Dy() })
	return out
}

// Brightness is how bright a picture is on the whole, from 0 to 1.
func (p *Picture) Brightness() float64 {
	sum, n, pix := 0., 0., p.Pix()
	for i := 0; i+3 < len(pix); i += max(1, len(pix)/4/20000) * 4 {
		if pix[i+3] == 0 {
			continue // the corners of a window
		}
		sum += .299*float64(pix[i]) + .587*float64(pix[i+1]) + .114*float64(pix[i+2])
		n++
	}
	return sum / max(1, n) / 255
}
