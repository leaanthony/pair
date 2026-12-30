//go:build ignore

// Command icons draws the pictures that the system shows for the app: its icon, the icon
// of a PAIR file, and what lies behind the app in its disk image. The shapes are those of
// static/brand/pair.svg. Run it in this folder, with go run icons.go.
package main

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
	"slices"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

func main() {
	save("appicon.png", appIcon(), 1)
	save("pair-file.png", fileIcon(), 1)
	save("darwin/dmg-background.png", diskImage(2), 2)
	save("tray.png", trayIcon(44), 1)
	save("tray-colour.png", smallIcon(64), 1)
	save("tray-busy.png", busyIcon(44), 1)
}

// save writes a PNG. With a scale of 2, the Finder shows it at half its size, sharp on the
// screens of today.
func save(name string, m image.Image, scale int) {
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, m); err != nil {
		log.Fatal(err)
	}
	data := b.Bytes()
	if scale > 1 { // its pixels per metre follow the header
		const header = 8 + 25
		size := binary.BigEndian.AppendUint32([]byte("pHYs"), uint32(2835*scale))
		size = append(binary.BigEndian.AppendUint32(size, uint32(2835*scale)), 1)
		chunk := append(binary.BigEndian.AppendUint32(nil, 9), size...)
		data = slices.Insert(data, header, binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(size))...)
	}
	if err := os.WriteFile(name, data, 0o644); err != nil {
		log.Fatal(err)
	}
}

// appIcon is a day over a night in the Mac's rounded square, which is 824 of 1024 across.
func appIcon() image.Image {
	m := newCanvas(1024, 1024)
	body := tile(512, 512, 824)
	m.shadow(body, 14, 22, .34)
	in := newCanvas(1024, 1024)
	in.scene(100, 100, 824, 824)
	m.fill(body, in)
	m.without(body, tile(512, 512, 818), upright(rgb(0xffffff, .75), rgb(0xffffff, .10), 100, 924))
	return m
}

// fileIcon is a sheet of paper with the same picture on it.
func fileIcon() image.Image {
	const x, y, w, h, fold, round = 172, 62, 680, 900, 190, 44
	m := newCanvas(1024, 1024)
	sheet := path{{x + w - fold, y}, {x + w, y + fold}}
	sheet = append(sheet, arc(x+w-round, y+h-round, round, 0)...)
	sheet = append(sheet, arc(x+round, y+h-round, round, 90)...)
	sheet = append(sheet, arc(x+round, y+round, round, 180)...)
	m.shadow(sheet, 12, 20, .30)
	m.fill(sheet, upright(rgb(0xffffff, 1), rgb(0xf3eee4, 1), y, y+h))

	const px, py, side = x + 90, y + 230, w - 180
	in := newCanvas(1024, 1024)
	in.scene(px, py, side, side)
	m.fill(tile(px+side/2, py+side/2, side), in)

	flap := path{{x + w - fold, y}, {x + w, y + fold}}
	flap = append(flap, arc(x+w-fold+round, y+fold-round, round, 90)...)
	in = newCanvas(1024, 1024)
	in.shadow(flap, 10, 14, .30)
	m.fill(sheet, in)
	m.fill(flap, upright(rgb(0xfffdf8, 1), rgb(0xe4dccd, 1), y, y+fold))

	face, err := opentype.Parse(gobold.TTF)
	if err != nil {
		log.Fatal(err)
	}
	big, err := opentype.NewFace(face, &opentype.FaceOptions{Size: 96, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		log.Fatal(err)
	}
	d := font.Drawer{Dst: m, Src: image.NewUniform(rgb(0x012954, 1)), Face: big}
	d.Dot = fixed.Point26_6{X: fixed.I(x+w/2) - d.MeasureString("PAIR")/2, Y: fixed.I(y + h - 66)}
	d.DrawString("PAIR")
	return m
}

// trayIcon is for the menu bar of a Mac, which gives it the colour of its text: the sun
// over a hill, and the hill in the water.
func trayIcon(side float64) image.Image {
	m := newCanvas(int(side), int(side))
	k, hy := side/44, side*.56
	m.fill(circle(31*k, 7.6*k, 4.4*k), rgb(0, 1))
	hill := path{{0, 0}, {.36, 1}, {.60, .34}, {.72, .56}, {1, 0}}
	m.fill(hill.placed(3*k, hy, 38*k, 19*k), rgb(0, 1))
	m.fill(hill.placed(3*k, hy+2.4*k, 38*k, -14*k), rgb(0, .45))
	return m
}

// smallIcon is the app's icon for the tray of other systems, which show it in colour.
func smallIcon(side float64) image.Image {
	m, in := newCanvas(int(side), int(side)), newCanvas(int(side), int(side))
	in.scene(0, 0, side, side)
	m.fill(tile(side/2, side/2, side-2), in)
	return m
}

// busyIcon is there while something is being recorded.
func busyIcon(side float64) image.Image {
	m := newCanvas(int(side), int(side))
	k := side / 44
	m.without(circle(22*k, 22*k, 16*k), circle(22*k, 22*k, 13*k), rgb(0xe5352b, 1))
	m.fill(circle(22*k, 22*k, 9*k), rgb(0xe5352b, 1))
	return m
}

// diskImage is a calm shore, with room for the app, an arrow and the Applications folder.
func diskImage(scale float64) image.Image {
	w, h := 540*scale, 380*scale
	m := newCanvas(int(w), int(h))
	hy := h * .86
	all := rect(0, 0, w, h)
	m.fill(all, upright(rgb(0xfff6e4, 1), rgb(0xffdf9b, 1), 0, hy))
	m.glow(w/2, hy*.42, w*.42, rgb(0xffffff, .75))
	m.fill(ridge(-w*.25, hy, w*1.1, h*.13), rgb(0xf4b877, .55))
	m.fill(ridge(w*.30, hy, w*1.05, h*.11), rgb(0xf4b877, .45))
	m.fill(ridge(-w*.04, hy, w*1.12, h*.17), upright(rgb(0xe28a3c, .85), rgb(0xf0b676, .85), hy-h*.17, hy))
	m.fill(rect(0, hy, w, h-hy), upright(rgb(0x6fd3cd, 1), rgb(0x18aeb0, 1), hy, h))
	m.fill(ridge(-w*.04, hy, w*1.12, -h*.15), rgb(0x0a9c9d, .30))
	m.fill(rect(0, hy-scale/2, w, scale), rgb(0xffffff, .6))
	arrow := path{{-26, -3}, {8, -3}, {8, -15}, {28, 0}, {8, 15}, {8, 3}, {-26, 3}}
	for i, p := range arrow {
		arrow[i] = [2]float64{w/2 + p[0]*scale, (164 + p[1]) * scale} // between the two icons
	}
	m.fill(arrow, rgb(0xc95f03, .8))
	return m
}

// scene is the logo in a rectangle: sunlit hills, and below them their reflection under
// the moon.
func (m canvas) scene(x, y, w, h float64) {
	hy, k := y+h*.5, w/824
	m.fill(rect(x, y, w, hy-y), upright(rgb(0xfedb52, 1), rgb(0xffb21c, 1), y, hy))
	sx, sy := x+w/2, y+h*.225
	m.glow(sx, sy, w*.40, rgb(0xfff6cf, .95))
	m.fill(circle(sx, sy, 86*k), upright(rgb(0xffffff, 1), rgb(0xfdf3e2, 1), sy-86*k, sy+86*k))

	left, wide, tall := x-w*.05, w*1.10, h*.225
	m.fill(ridge(x-w*.32, hy, w*1.05, tall*.80), rgb(0xf08f2a, .55))
	m.fill(ridge(x+w*.40, hy, w*.98, tall*.70), rgb(0xf08f2a, .45))
	m.fill(ridge(left, hy, wide, tall), upright(rgb(0xd76a08, 1), rgb(0xc25a02, 1), hy-tall, hy))
	for _, f := range facets {
		c := rgb(0x6b2400, .26)
		if f.lit {
			c = rgb(0xffc06a, .32)
		}
		m.fill(f.points.placed(left, hy, wide, tall), c)
	}

	m.fill(rect(x, hy, w, y+h-hy), upright(rgb(0x05406c, 1), rgb(0x011a38, 1), hy, y+h))
	mx, my := x+w/2, y+h*.785
	m.glow(mx, my, w*.34, rgb(0x2f8fb4, .55))
	m.fill(ridge(left, hy, wide, -tall*.96), upright(rgb(0x35d6cf, 1), rgb(0x04a5ab, 1), hy, hy+tall))
	moon := circle(mx-6*k, my, 92*k)
	bite := circle(mx+28*k, my, 80*k)
	m.without(moon, bite, upright(rgb(0xffffff, 1), rgb(0xf6ead9, 1), my-92*k, my+92*k))
	m.fill(rect(x, hy-1.5*k, w, 3*k), rgb(0xfff3d6, .70))
}

// skyline is the logo's, in parts of its width and height; the facets are the sides of
// its peaks. They are those of the app's own sky, in sky.go.
var skyline = path{{0, 0}, {.315, 1}, {.393, .73}, {.408, .77}, {.504, .45}, {.626, .75}, {.773, .37}, {.819, .45}, {1, 0}}

var facets = []struct {
	lit    bool
	points path
}{
	{false, path{{0, 0}, {.315, 1}, {.292, .62}, {.306, .34}, {.255, 0}}},
	{false, path{{.626, .75}, {.773, .37}, {.792, 0}, {.676, 0}, {.648, .30}, {.655, .50}}},
	{false, path{{.819, .45}, {1, 0}, {.866, 0}, {.842, .24}}},
	{true, path{{.315, 1}, {.393, .73}, {.408, .77}, {.452, .62}, {.405, .40}, {.372, .56}, {.340, .50}}},
	{true, path{{.626, .75}, {.540, .54}, {.575, .30}, {.604, .44}}},
}

func ridge(x, y, w, h float64) path { return skyline.placed(x, y, w, h) }

// path is the outline of a shape.
type path [][2]float64

func (p path) placed(x, y, w, h float64) path {
	out := make(path, len(p))
	for i, at := range p {
		out[i] = [2]float64{x + at[0]*w, y - at[1]*h}
	}
	return out
}

func rect(x, y, w, h float64) path { return path{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}} }

// arc is a quarter of a circle, clockwise from an angle in degrees.
func arc(x, y, r, from float64) path {
	var p path
	for i := range 25 {
		s, c := math.Sincos((from + float64(i)/24*90) * math.Pi / 180)
		p = append(p, [2]float64{x + r*c, y + r*s})
	}
	return p
}

func circle(x, y, r float64) path {
	var p path
	for i := range 4 {
		p = append(p, arc(x, y, r, float64(i)*90)...)
	}
	return p
}

// tile is the square of the Mac's icons, with round corners that begin gently.
func tile(x, y, side float64) path {
	// The corner at the top right is three curves. These are their points, as distances
	// from where the edges would meet, in parts of the radius.
	curves := path{{1.528665, 0}, {1.088493, 0}, {.868407, 0}, {.631494, .074911}, {.372824, .169060},
		{.169060, .372824}, {.074911, .631494}, {0, .868407}, {0, 1.088493}, {0, 1.528665}}
	r, half := side*.225, side/2
	var p path
	for turn := range 4 {
		s, c := math.Sincos(float64(turn) * math.Pi / 2)
		for first := 0; first < 9; first += 3 {
			for i := range 17 {
				t := float64(i) / 16
				var u, v float64
				for k, w := range [4]float64{(1 - t) * (1 - t) * (1 - t), 3 * t * (1 - t) * (1 - t), 3 * t * t * (1 - t), t * t * t} {
					u, v = u+w*curves[first+k][0], v+w*curves[first+k][1]
				}
				u, v = half-u*r, v*r-half
				p = append(p, [2]float64{x + u*c - v*s, y + u*s + v*c})
			}
		}
	}
	return p
}

type canvas struct{ *image.RGBA }

func newCanvas(w, h int) canvas { return canvas{image.NewRGBA(image.Rect(0, 0, w, h))} }

// mask is the part of the canvas that is inside a path, with soft edges.
func (m canvas) mask(p path) *image.Alpha {
	b := m.Bounds()
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	for i, at := range p {
		if x, y := float32(at[0]), float32(at[1]); i == 0 {
			z.MoveTo(x, y)
		} else {
			z.LineTo(x, y)
		}
	}
	z.ClosePath()
	out := image.NewAlpha(b)
	z.Draw(out, b, image.Opaque, image.Point{})
	return out
}

func (m canvas) paint(mask *image.Alpha, with any) {
	src, ok := with.(image.Image)
	if !ok {
		src = image.NewUniform(with.(color.Color))
	}
	draw.DrawMask(m, m.Bounds(), src, image.Point{}, mask, image.Point{}, draw.Over)
}

// fill paints a shape with a colour or an image.
func (m canvas) fill(p path, with any) { m.paint(m.mask(p), with) }

// without paints the part of a shape that is not in another.
func (m canvas) without(p, not path, with any) {
	mask, off := m.mask(p), m.mask(not)
	for i, a := range off.Pix {
		mask.Pix[i] = uint8(int(mask.Pix[i]) * (255 - int(a)) / 255)
	}
	m.paint(mask, with)
}

// shadow paints a soft shadow of a shape, down below it.
func (m canvas) shadow(p path, down, soft int, strength float64) {
	mask := m.mask(p)
	w, h := mask.Rect.Dx(), mask.Rect.Dy()
	low := make([]float64, w*h)
	for y := down; y < h; y++ {
		for x := range w {
			low[y*w+x] = float64(mask.Pix[(y-down)*w+x])
		}
	}
	for range 3 { // three boxes are close to a bell
		low = boxes(low, w, h, 1, soft)
		low = boxes(low, h, w, w, soft)
	}
	for i, a := range low {
		mask.Pix[i] = uint8(a*strength + .5)
	}
	m.paint(mask, rgb(0x1a0d00, 1))
}

// boxes averages along lines of n values, which are step apart, in each of the others.
func boxes(v []float64, n, lines, step, r int) []float64 {
	out := make([]float64, len(v))
	across := 1
	if step == 1 {
		across = n
	}
	for l := range lines {
		at := func(i int) int { return l*across + i*step }
		sum := 0.
		for i := -r; i < n; i++ {
			if i+r < n {
				sum += v[at(i+r)]
			}
			if i-r-1 >= 0 {
				sum -= v[at(i-r-1)]
			}
			if i >= 0 {
				out[at(i)] = sum / float64(2*r+1)
			}
		}
	}
	return out
}

// glow is a light that fades outwards.
func (m canvas) glow(x, y, r float64, c color.NRGBA) {
	m.fill(circle(x, y, r), shade{func(px, py float64) color.NRGBA {
		d := min(1, math.Hypot(px-x, py-y)/r)
		out := c
		out.A = uint8(float64(c.A)*(1-d)*(1-d) + .5)
		return out
	}})
}

// upright goes from one colour to another, down from top to bottom.
func upright(from, to color.NRGBA, top, bottom float64) shade {
	return shade{func(_, y float64) color.NRGBA {
		t := max(0, min(1, (y-top)/(bottom-top)))
		mix := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t + .5) }
		return color.NRGBA{mix(from.R, to.R), mix(from.G, to.G), mix(from.B, to.B), mix(from.A, to.A)}
	}}
}

// shade is an image without end, from a function.
type shade struct {
	at func(x, y float64) color.NRGBA
}

func (shade) ColorModel() color.Model   { return color.NRGBAModel }
func (shade) Bounds() image.Rectangle   { return image.Rect(-1e9, -1e9, 1e9, 1e9) }
func (s shade) At(x, y int) color.Color { return s.at(float64(x)+.5, float64(y)+.5) }

func rgb(hex uint32, alpha float64) color.NRGBA {
	return color.NRGBA{uint8(hex >> 16), uint8(hex >> 8), uint8(hex), uint8(alpha*255 + .5)}
}
