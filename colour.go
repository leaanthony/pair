package pair

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
	"math"
)

// ErrProfile means that a colour profile is damaged, or is of a kind that
// cannot be reduced to a matrix and curves, such as CMYK.
var ErrProfile = errors.New("pair: unsupported colour profile")

// ColourSpace says what RGB values mean. Everywhere in this package, a nil
// *ColourSpace is sRGB. Two spaces are the same if the structs are equal.
type ColourSpace struct {
	// matrix takes linear RGB to CIE XYZ (D50), in rows, times 65536.
	matrix [9]int32
	// curve gives the linear value, times 65535, of each 8-bit value.
	curve [3][256]uint16
}

type matrix3 [9]float64

var (
	srgbSpace = newSpace(matrix3{.4360747, .3850649, .1430804, .2225045, .7168786, .0606169, .0139322, .0971045, .7141733})
	p3Space   = newSpace(matrix3{.5151, .2920, .1571, .2412, .6922, .0666, -.0011, .0419, .7841})
)

// newSpace makes a space that has the sRGB curve.
func newSpace(m matrix3) *ColourSpace {
	s := &ColourSpace{}
	for i, v := range m {
		s.matrix[i] = int32(math.Round(v * 65536))
	}
	for i := range 256 {
		x := float64(i) / 255
		if x <= .04045 {
			x /= 12.92
		} else {
			x = math.Pow((x+.055)/1.055, 2.4)
		}
		for c := range s.curve {
			s.curve[c][i] = uint16(math.Round(x * 65535))
		}
	}
	return s
}

// DisplayP3 returns the wide-gamut space of most Apple screens.
func DisplayP3() *ColourSpace { s := *p3Space; return &s }

func (s *ColourSpace) String() string {
	switch {
	case s == nil || *s == *srgbSpace:
		return "sRGB"
	case *s == *p3Space:
		return "Display P3"
	}
	return "custom profile"
}

// converter changes 8-bit colours from one space to sRGB or Display P3.
type converter struct {
	m   matrix3
	lut [3][256]float64
}

func newConverter(from, to *ColourSpace) *converter {
	var a, b matrix3
	for i := range a {
		a[i], b[i] = float64(from.matrix[i])/65536, float64(to.matrix[i])/65536
	}
	b = b.inverse()
	c := &converter{}
	for r := range 3 {
		for k := range 3 {
			c.m[r*3+k] = b[r*3]*a[k] + b[r*3+1]*a[3+k] + b[r*3+2]*a[6+k]
		}
	}
	for k := range c.lut {
		for i, v := range from.curve[k] {
			c.lut[k][i] = float64(v) / 65535
		}
	}
	return c
}

func (m matrix3) inverse() matrix3 {
	c0, c1, c2 := m[4]*m[8]-m[5]*m[7], m[5]*m[6]-m[3]*m[8], m[3]*m[7]-m[4]*m[6]
	d := 1 / (m[0]*c0 + m[1]*c1 + m[2]*c2)
	return matrix3{
		c0 * d, (m[2]*m[7] - m[1]*m[8]) * d, (m[1]*m[5] - m[2]*m[4]) * d,
		c1 * d, (m[0]*m[8] - m[2]*m[6]) * d, (m[2]*m[3] - m[0]*m[5]) * d,
		c2 * d, (m[1]*m[6] - m[0]*m[7]) * d, (m[0]*m[4] - m[1]*m[3]) * d,
	}
}

// colour converts one packed colour. It reports whether the result is more than
// one 8-bit step outside the target space, and so had to be changed.
func (c *converter) colour(v uint32) (out uint32, clipped bool) {
	r, g, b := c.lut[0][v&255], c.lut[1][v>>8&255], c.lut[2][v>>16&255]
	out = v & 0xff000000
	for i := range 3 {
		x := c.m[i*3]*r + c.m[i*3+1]*g + c.m[i*3+2]*b
		if x <= .0031308 {
			x *= 12.92
		} else {
			x = 1.055*math.Pow(x, 1/2.4) - .055
		}
		clipped = clipped || x < -1.0/255 || x > 1+1.0/255
		out |= uint32(min(max(x, 0), 1)*255+.5) << (8 * i)
	}
	return out, clipped
}

// ToSRGB converts RGBA bytes from s to sRGB, in place. Colours that sRGB cannot
// show become the nearest values in range.
func (s *ColourSpace) ToSRGB(pix []byte) {
	if s != nil {
		newRemap(s, srgbSpace).apply(pix)
	}
}

// remap converts colours and remembers them, because images repeat colours.
type remap struct {
	c               *converter
	to              map[uint32]uint32
	from            map[uint32]uint32
	clipped, merged int
	closed          bool // it remembers no more, so that several can use it at once
}

func newRemap(from, to *ColourSpace) *remap {
	return &remap{c: newConverter(from, to), to: map[uint32]uint32{}, from: map[uint32]uint32{}}
}

func (r *remap) apply(pix []byte) {
	var last, out uint32
	have := false
	for ; len(pix) >= 4; pix = pix[4:] {
		v := binary.LittleEndian.Uint32(pix)
		if !have || v != last {
			o, ok := r.to[v]
			if !ok {
				var clipped bool
				o, clipped = r.c.colour(v)
				if !r.closed {
					r.to[v] = o
				}
				if !r.closed && v>>24 != 0 { // transparent colours cannot be seen
					if clipped {
						r.clipped++
					} else if _, taken := r.from[o]; taken {
						r.merged++
					}
					r.from[o] = v
				}
			}
			last, out, have = v, o, true
		}
		binary.LittleEndian.PutUint32(pix, out)
	}
}

// Policy says what MatchSpaces does with colour profiles.
type Policy int

const (
	// Auto converts to sRGB if no colour is lost, and otherwise keeps the
	// original pixels and their profile.
	Auto Policy = iota
	// ForceSRGB always converts to sRGB.
	ForceSRGB
	// KeepProfile keeps the original pixels and their profile.
	KeepProfile
)

// Match reports what MatchSpaces did.
type Match struct {
	Space     *ColourSpace // the space the images are now in
	Profiles  bool         // some image was not sRGB
	Converted bool         // some pixels were changed
	Mixed     bool         // the images were in different spaces
	// Clipped and Merged count colours that sRGB cannot hold: those outside it,
	// and those that would become the same as another colour.
	Clipped, Merged int
}

// MatchSpaces brings images into one colour space, because a file has only one.
// spaces holds the space of each image in each mode. Where pixels must change,
// it gives the image new pixel slices, or a new Load if it has no pixels, and
// leaves the old ones alone.
//
// If images in different spaces do not all fit in sRGB, they become Display P3.
func MatchSpaces(images []Image, spaces [][]*ColourSpace, policy Policy) (Match, error) {
	var m Match
	if len(spaces) != len(images) {
		return m, errors.New("pair: need the colour spaces of every image")
	}
	var first *ColourSpace
	from := make([][]*ColourSpace, len(images)) // spaces, without nil
	for i, im := range images {
		if len(spaces[i]) != len(im.Pix) && (im.Pix != nil || im.Load == nil) {
			return m, errors.New("pair: need a colour space for every mode of image " + im.Name)
		}
		for _, s := range spaces[i] {
			if s == nil {
				s = srgbSpace
			}
			from[i] = append(from[i], s)
			if first == nil {
				first = s
			}
			m.Mixed = m.Mixed || *s != *first
			m.Profiles = m.Profiles || *s != *srgbSpace
		}
	}
	if !m.Profiles {
		return m, nil
	}
	if policy == KeepProfile && !m.Mixed {
		m.Space = first
		return m, nil
	}
	convert := func(to *ColourSpace) (out []Image, clipped, merged int, err error) {
		maps := map[ColourSpace]*remap{}
		for pix, err := range ahead(images, len(from[0]), func(i int) ([][]byte, error) {
			pix := make([][]byte, len(from[i])) // copies of what has to change
			for k, s := range from[i] {
				if *s != *to {
					p, err := images[i].pixels(k)
					if err != nil {
						return nil, err
					}
					pix[k] = bytes.Clone(p)
				}
			}
			return pix, nil
		}) {
			if err != nil {
				return nil, 0, 0, err
			}
			i := len(out)
			im := images[i]
			by := make([]*remap, len(pix))
			for k, p := range pix {
				if s := from[i][k]; *s != *to {
					if maps[*s] == nil {
						maps[*s] = newRemap(s, to)
					}
					by[k] = maps[*s]
					by[k].apply(p)
				} else if im.Pix != nil {
					pix[k] = im.Pix[k]
				}
			}
			if im.Pix != nil {
				im.Pix = pix
			} else {
				load := im.Load
				im.Load = func(mode int) ([]byte, error) {
					if mode >= len(by) {
						return nil, errors.New("pair: need a colour space for every mode of image " + im.Name)
					}
					p, err := load(mode)
					if err == nil && by[mode] != nil {
						p = bytes.Clone(p)
						by[mode].apply(p)
					}
					return p, err
				}
			}
			out = append(out, im)
		}
		for _, r := range maps {
			r.closed = true
			clipped += r.clipped
			merged += r.merged
		}
		return out, clipped, merged, nil
	}
	out, clipped, merged, err := convert(srgbSpace)
	if err != nil {
		return m, err
	}
	m.Clipped, m.Merged = clipped, merged
	switch {
	case policy == ForceSRGB, clipped+merged == 0, m.Mixed && clipped == 0:
	case !m.Mixed:
		m.Space = first
		return m, nil
	default:
		m.Space = DisplayP3()
		if out, _, _, err = convert(p3Space); err != nil {
			return m, err
		}
	}
	m.Converted = true
	copy(images, out)
	return m, nil
}

// near reports whether two spaces give every colour the same 8-bit values,
// within one step.
func near(a, b *ColourSpace) bool {
	c := newConverter(a, b)
	for i := range 17 * 17 * 17 {
		v := [3]int{i % 17 * 15, i / 17 % 17 * 15, i / 289 * 15}
		o, clipped := c.colour(uint32(v[0] | v[1]<<8 | v[2]<<16))
		if clipped {
			return false
		}
		for k, want := range v {
			if d := int(o>>(8*k)&255) - want; d < -1 || d > 1 {
				return false
			}
		}
	}
	return true
}

// ParseICC reads an RGB profile that has a matrix and curves, as screens do. A
// profile that matches sRGB gives nil.
func ParseICC(b []byte) (*ColourSpace, error) {
	if len(b) < 132 || string(b[16:20]) != "RGB " || string(b[20:24]) != "XYZ " {
		return nil, ErrProfile
	}
	tags := map[string][]byte{}
	n := binary.BigEndian.Uint32(b[128:])
	if uint64(n)*12+132 > uint64(len(b)) {
		return nil, ErrProfile
	}
	for i := range int(n) {
		e := b[132+12*i:]
		at, size := uint64(binary.BigEndian.Uint32(e[4:])), uint64(binary.BigEndian.Uint32(e[8:]))
		if at+size > uint64(len(b)) {
			return nil, ErrProfile
		}
		tags[string(e[:4])] = b[at : at+size]
	}
	s := &ColourSpace{}
	for c, k := range []string{"r", "g", "b"} {
		xyz := tags[k+"XYZ"]
		if len(xyz) < 20 {
			return nil, ErrProfile
		}
		for r := range 3 {
			s.matrix[r*3+c] = int32(binary.BigEndian.Uint32(xyz[8+4*r:]))
		}
		f := iccCurve(tags[k+"TRC"])
		if f == nil {
			return nil, ErrProfile
		}
		for i := range 256 {
			v := f(float64(i) / 255)
			if math.IsNaN(v) {
				return nil, ErrProfile
			}
			s.curve[c][i] = uint16(math.Round(min(max(v, 0), 1) * 65535))
		}
	}
	if near(s, srgbSpace) {
		return nil, nil
	}
	if near(s, p3Space) {
		return DisplayP3(), nil
	}
	return s, nil
}

// iccCurve returns the function that a curve tag describes, or nil.
func iccCurve(t []byte) func(float64) float64 {
	if len(t) < 12 {
		return nil
	}
	switch string(t[:4]) {
	case "curv":
		n := uint64(binary.BigEndian.Uint32(t[8:]))
		if 12+2*n > uint64(len(t)) {
			return nil
		}
		at := func(i int) float64 { return float64(binary.BigEndian.Uint16(t[12+2*i:])) }
		switch n {
		case 0:
			return func(x float64) float64 { return x }
		case 1:
			return func(x float64) float64 { return math.Pow(x, at(0)/256) }
		}
		return func(x float64) float64 {
			p := x * float64(n-1)
			i := min(int(p), int(n)-2)
			return (at(i) + (at(i+1)-at(i))*(p-float64(i))) / 65535
		}
	case "para":
		kind := int(binary.BigEndian.Uint16(t[8:]))
		counts := []int{1, 3, 4, 5, 7}
		if kind >= len(counts) || len(t) < 12+4*counts[kind] {
			return nil
		}
		var v [7]float64
		for i := range counts[kind] {
			v[i] = float64(int32(binary.BigEndian.Uint32(t[12+4*i:]))) / 65536
		}
		g, a, b, c, d, e, f := v[0], v[1], v[2], v[3], v[4], v[5], v[6]
		return func(x float64) float64 {
			switch {
			case kind == 0:
				return math.Pow(x, g)
			case kind < 3: // c is 0 for kind 1
				if a*x+b < 0 {
					return c
				}
				return math.Pow(a*x+b, g) + c
			case x >= d:
				return math.Pow(a*x+b, g) + e
			}
			return c*x + f
		}
	}
	return nil
}

// ICC returns a small ICC profile for the space.
func (s *ColourSpace) ICC() []byte {
	name := "PAIR " + s.String()
	if s == nil {
		s = srgbSpace
	}
	be := binary.BigEndian
	type tag struct {
		names string
		data  []byte
	}
	desc := be.AppendUint32([]byte("desc\x00\x00\x00\x00"), uint32(len(name)+1))
	desc = append(append(desc, name...), make([]byte, 1+8+3+67)...)
	tags := []tag{
		{"desc", desc},
		{"cprt", []byte("text\x00\x00\x00\x00No copyright\x00")},
		{"wtpt", []byte("XYZ \x00\x00\x00\x00\x00\x00\xf6\xd6\x00\x01\x00\x00\x00\x00\xd3\x2d")},
	}
	for c, k := range []string{"r", "g", "b"} {
		x := []byte("XYZ \x00\x00\x00\x00")
		for r := range 3 {
			x = be.AppendUint32(x, uint32(s.matrix[r*3+c]))
		}
		t := []byte("curv\x00\x00\x00\x00\x00\x00\x01\x00")
		for _, v := range s.curve[c] {
			t = be.AppendUint16(t, v)
		}
		tags = append(tags, tag{k + "XYZ", x}, tag{k + "TRC", t})
	}
	head := make([]byte, 128)
	copy(head[8:], "\x02\x10\x00\x00mntrRGB XYZ ")
	copy(head[24:], "\x07\xea\x00\x01\x00\x01") // a fixed date: 1 January 2026
	copy(head[36:], "acsp")
	copy(head[68:], "\x00\x00\xf6\xd6\x00\x01\x00\x00\x00\x00\xd3\x2d")
	head = be.AppendUint32(head, uint32(len(tags)))
	at := len(head) + 12*len(tags)
	var body []byte
	seen := map[string]int{}
	for _, t := range tags {
		where, ok := seen[string(t.data)] // equal curves share their data
		if !ok {
			where = at + len(body)
			seen[string(t.data)] = where
			body = append(body, t.data...)
			body = append(body, make([]byte, -len(body)&3)...)
		}
		head = append(head, t.names...)
		head = be.AppendUint32(head, uint32(where))
		head = be.AppendUint32(head, uint32(len(t.data)))
	}
	out := append(head, body...)
	be.PutUint32(out, uint32(len(out)))
	return out
}

// PNGSpace finds the colour space that a PNG file says it uses. A PNG that says
// nothing is sRGB. It returns ErrProfile for a space it cannot use.
func PNGSpace(png []byte) (*ColourSpace, error) {
	if len(png) < 8 {
		return nil, nil
	}
	chunks := map[string][]byte{}
	for b := png[8:]; len(b) >= 12; {
		n := uint64(binary.BigEndian.Uint32(b))
		if n+12 > uint64(len(b)) || string(b[4:8]) == "IDAT" {
			break
		}
		if k := string(b[4:8]); chunks[k] == nil {
			chunks[k] = b[8 : 8+n]
		}
		b = b[12+n:]
	}
	// This is the order of importance that the PNG standard gives.
	if c := chunks["cICP"]; c != nil {
		switch string(c) {
		case "\x01\x0d\x00\x01":
			return nil, nil
		case "\x0c\x0d\x00\x01":
			return DisplayP3(), nil
		}
		return nil, ErrProfile
	}
	if c := chunks["iCCP"]; c != nil {
		_, c, ok := bytes.Cut(c, []byte{0})
		if !ok || len(c) < 1 {
			return nil, ErrProfile
		}
		z, err := zlib.NewReader(bytes.NewReader(c[1:]))
		if err != nil {
			return nil, ErrProfile
		}
		const most = 1 << 24
		icc, err := io.ReadAll(io.LimitReader(z, most))
		if err != nil || len(icc) == most {
			return nil, ErrProfile
		}
		return ParseICC(icc)
	}
	if chunks["sRGB"] != nil {
		return nil, nil
	}
	// Older tags are accepted only when they describe sRGB.
	matches := func(c []byte, want ...int) bool {
		if len(c) != 4*len(want) {
			return false
		}
		for i, w := range want {
			if d := int(binary.BigEndian.Uint32(c[4*i:])) - w; d < -100 || d > 100 {
				return false
			}
		}
		return true
	}
	if c := chunks["gAMA"]; c != nil && !matches(c, 45455) {
		return nil, ErrProfile
	}
	if c := chunks["cHRM"]; c != nil && !matches(c, 31270, 32900, 64000, 33000, 30000, 60000, 15000, 6000) {
		return nil, ErrProfile
	}
	return nil, nil
}

// Codes for the colour space field of the header.
const (
	spaceP3     = 1
	spaceCustom = 2
)

func (s *ColourSpace) marshal(b []byte) []byte {
	if *s == *p3Space {
		return append(b, spaceP3)
	}
	curves := s.curve[:]
	if s.curve[0] == s.curve[1] && s.curve[0] == s.curve[2] {
		curves = curves[:1]
	}
	b = append(b, spaceCustom, byte(len(curves)))
	for _, v := range s.matrix {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	for _, c := range curves {
		for _, v := range c {
			b = binary.LittleEndian.AppendUint16(b, v)
		}
	}
	return b
}

func (r *reader) space() *ColourSpace {
	switch r.byte() {
	case spaceP3:
		return DisplayP3()
	case spaceCustom:
		n := int(r.byte())
		if n != 1 && n != 3 {
			break
		}
		s := &ColourSpace{}
		for i := range s.matrix {
			s.matrix[i] = int32(r.sum())
		}
		for c := range s.curve {
			if c >= n {
				s.curve[c] = s.curve[0]
				continue
			}
			for i := range s.curve[c] {
				s.curve[c][i] = uint16(r.byte()) | uint16(r.byte())<<8
			}
		}
		return s
	}
	r.bad = true
	return nil
}
