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
	Places []image.Rectangle // where that is, a few pixels around it included
}

// Closer says that a picture is more like a third one than another is, which has the
// likeness than.
func (l Likeness) Closer(than Likeness) bool {
	if l.Unlike != than.Unlike {
		return l.Unlike < than.Unlike
	}
	return l.Faint < than.Faint // such as a row that is tinted because it is chosen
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
	if a == nil || b == nil || a.W != b.W || a.H != b.H {
		return Likeness{Drawn: 1, Unlike: 1}
	}
	if a == b {
		return Likeness{}
	}
	p, q := a.Pix(), b.Pix()
	cols, rows := (a.W+cell-1)/cell, (a.H+cell-1)/cell
	is, unlike := make([]verdict, cols*rows), make([]bool, cols*rows)
	spread(rows, func(y int) {
		for x := range cols {
			is[y*cols+x] = compare(p, q, a.W, image.Rect(x*cell, y*cell, min(x*cell+cell, a.W), min(y*cell+cell, a.H)))
		}
	})
	var l Likeness
	for i, v := range is {
		switch v {
		case differ:
			unlike[i] = true
			l.Unlike++
			l.Drawn++
		case agree:
			l.Drawn++
		case turned:
			l.Drawn++
			l.Turned++
		case hint:
			l.Faint++
		}
	}
	l.Places = places(unlike, cols, rows, a.W, a.H)
	return l
}

// verdict is about a square of two pictures.
type verdict byte

const (
	nothing verdict = iota // there is nothing to compare
	agree                  // both have the same thing
	turned                 // but what is bright in one is dark in the other
	differ                 // or not
	hint                   // one of them has something that can hardly be seen
)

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
	less, more := min(highA-lowA, highB-lowB), max(highA-lowA, highB-lowB)
	switch {
	case more < strong && more > 2*even && less <= even:
		return hint
	case more < strong:
		return nothing
	case less <= blank:
		return differ // it is in one of them only
	case less < strong:
		return agree // a line in one theme can be the edge of an area in the other
	}
	along := (sab - sa*sb/n) / math.Sqrt((saa-sa*sa/n)*(sbb-sb*sb/n))
	if math.Abs(along) < follows { // a faint line beside it can be in one of them only
		along = strongly(a, b, wide, at)
	}
	switch {
	case along <= -follows:
		return turned
	case along < follows && !pictured(a, b, wide, at) && !(toned(a, b, wide, at) && toned(b, a, wide, at)):
		return differ
	}
	return agree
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

// toned says that the pixels of each tone in one square have one tone in the other as well,
// whatever that is. Three colours next to each other are rarely in the same order of
// brightness in light and in dark. This is known as the correlation ratio.
func toned(a, b []byte, wide int, at image.Rectangle) bool {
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

// places joins squares that are close to each other.
func places(on []bool, cols, rows, w, h int) []image.Rectangle {
	seen := make([]bool, len(on))
	var out []image.Rectangle
	for start := range on {
		if !on[start] || seen[start] {
			continue
		}
		seen[start] = true
		at := image.Rect(start%cols, start/cols, start%cols+1, start/cols+1)
		for todo := []int{start}; len(todo) > 0; {
			i := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			x, y := i%cols, i/cols
			at = at.Union(image.Rect(x, y, x+1, y+1))
			for v := max(0, y-2); v <= min(rows-1, y+2); v++ {
				for u := max(0, x-2); u <= min(cols-1, x+2); u++ {
					if j := v*cols + u; on[j] && !seen[j] {
						seen[j] = true
						todo = append(todo, j)
					}
				}
			}
		}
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
