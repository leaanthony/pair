package document

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func dialog(t testing.TB, name string) *Picture {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("../../../testdata/dialog", name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Decode(raw, 0)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Six states of a dialog differ in little: in two of them only a row is tinted. The dark
// picture of each is most like the light one of the same state, and nothing else is
// unlike in these. Two of one theme are not taken for light and dark.
func TestAlikeFindsTheOtherMode(t *testing.T) {
	var light, dark []*Picture
	for i := range 6 {
		light, dark = append(light, dialog(t, fmt.Sprint(i, ".light"))), append(dark, dialog(t, fmt.Sprint(i, ".dark")))
	}
	for i, d := range dark {
		best, all := 0, []Likeness{}
		for j, l := range light {
			all = append(all, Alike(l, d))
			if all[j].Closer(all[best]) {
				best = j
			}
			if other := Alike(dark[j], d); i != j && other.Other() {
				t.Errorf("the dark pictures %d and %d pass for light and dark: %+v", j, i, other)
			}
		}
		if best != i || all[i].Unlike != 0 || !all[i].Other() {
			t.Errorf("the dark picture %d is most like the light one %d, and beside its own %+v", i, best, all[i])
		}
	}
}

// A cursor that is in one picture only is told, and where: in an empty part, after some
// text, and over it.
func TestAlikeTellsWhatElseDiffers(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	for _, bar := range []image.Rectangle{image.Rect(700, 100, 702, 130), image.Rect(436, 422, 438, 442), image.Rect(400, 422, 402, 442)} {
		with := NewPicture(dark.W, dark.H, slices.Clone(dark.Pix()))
		for y := bar.Min.Y; y < bar.Max.Y; y++ {
			for x := bar.Min.X; x < bar.Max.X; x++ {
				copy(with.pix[(y*with.W+x)*4:], []byte{255, 255, 255, 255})
			}
		}
		l := Alike(light, with)
		if len(l.Places) != 1 || !bar.Min.Add(bar.Size().Div(2)).In(l.Places[0]) || l.Places[0].Dx() > 60 || l.Places[0].Dy() > 60 {
			t.Errorf("the cursor at %v is found in %v", bar, l.Places)
		}
		if l.Same() < .95 || !l.Other() {
			t.Errorf("one cursor makes them another thing: %+v", l)
		}
	}
	if l := Alike(light, NewPicture(10, 10, make([]byte, 400))); l.Same() != 0 {
		t.Errorf("a picture of another size: %+v", l)
	}
}

// Windows draws one dark line around a window in light and in dark, where it can hardly be seen.
// macOS has a light one at the top, in the dark only. That is not what the window shows. A mark
// that begins at the edge is.
func TestAlikeLeavesOutTheFrame(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	framed := func(p *Picture, wide int, v float64) *Picture {
		return painted(p, block{image.Rect(0, 0, p.W, wide), tone(v)}, block{image.Rect(0, p.H-wide, p.W, p.H), tone(v)},
			block{image.Rect(0, 0, wide, p.H), tone(v)}, block{image.Rect(p.W-wide, 0, p.W, p.H), tone(v)})
	}
	for name, two := range map[string][2]*Picture{
		"Windows": {framed(light, 1, 25), framed(dark, 1, 25)},
		"macOS":   {light, framed(dark, 2, 120)},
	} {
		if l := Alike(two[0], two[1]); l.Unlike != 0 || !l.Other() {
			t.Errorf("the frame of %s: %d of %d are unlike, in %v", name, l.Unlike, l.Drawn, l.Places)
		}
		mark := image.Rect(0, 100, 5, 130)
		if l := Alike(painted(two[0], block{mark, tone(90)}), two[1]); len(l.Places) != 1 || !mark.In(l.Places[0]) {
			t.Errorf("with the frame of %s, a mark at the edge is found in %v", name, l.Places)
		}
	}
}

// An icon has its own colours in both, on paper that is white in one and dark in the
// other. It is the same thing, unless one of them does not have it.
func TestAlikeKnowsPictures(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	icon := func(p *Picture, cx, cy int) *Picture {
		q := NewPicture(p.W, p.H, slices.Clone(p.Pix()))
		for y := cy - 12; y < cy+12; y++ {
			for x := cx - 12; x < cx+12; x++ {
				a := max(0, min(1, 11-math.Hypot(float64(x-cx), float64(y-cy)))) // smooth at the edge
				to := q.pix[(y*q.W+x)*4:]
				for c, v := range []int{180 + 5*(x-cx), 120 - 6*(y-cy), 90 + 40*((x/4+y/4)%2)} {
					to[c] = byte(float64(v)*a + float64(to[c])*(1-a))
				}
			}
		}
		return q
	}
	for _, at := range []image.Point{{700, 100}, {466, 432}, {30, 200}, {451, 380}} {
		if l := Alike(icon(light, at.X, at.Y), icon(dark, at.X, at.Y)); l.Unlike != 0 || !l.Other() {
			t.Errorf("an icon at %v that both have: %+v", at, l)
		}
		for _, l := range []Likeness{Alike(icon(light, at.X, at.Y), dark), Alike(light, icon(dark, at.X, at.Y))} {
			if len(l.Places) != 1 || !at.In(l.Places[0]) {
				t.Errorf("an icon at %v that one of them has: %+v", at, l)
			}
		}
	}
}

// switched is a picture with a switch in it, on a card: the brightness of that, of the switch,
// of its knob, and of the line around that.
func switched(p *Picture, x, y int, on bool, card, track, knob, line float64) *Picture {
	at := x + 12
	if on {
		at, track = at+24, 110
	}
	q := painted(p, block{image.Rect(x-6, y-6, x+54, y+30), tone(card)})
	pill(q, x+24, y+12, 12, 12, 1, tone(track))
	pill(q, at, y+12, 0, 11, 1, tone(line))
	pill(q, at, y+12, 0, 10, 1, tone(knob))
	return q
}

// pill draws a shape with round ends, which is a disc if they are not apart. Its edge is as
// smooth as is said, in pixels.
func pill(p *Picture, x, y int, half, r, smooth float64, c color.NRGBA) {
	reach := int(half+r+smooth) + 1
	for v := y - reach; v <= y+reach; v++ {
		for u := x - reach; u <= x+reach; u++ {
			a := max(0, min(1, (r-math.Hypot(max(0, math.Abs(float64(u-x))-half), float64(v-y)))/smooth+.5))
			for i, to := range []byte{c.R, c.G, c.B} {
				at := &p.pix[(v*p.W+u)*4+i]
				*at = byte(float64(to)*a + float64(*at)*(1-a))
			}
		}
	}
}

func tone(v float64) color.NRGBA { return color.NRGBA{byte(v), byte(v), byte(v), 255} }

type block struct {
	image.Rectangle
	color.NRGBA
}

// painted is a picture with some areas painted over.
func painted(p *Picture, blocks ...block) *Picture {
	m := &image.NRGBA{Pix: slices.Clone(p.Pix()), Stride: 4 * p.W, Rect: image.Rect(0, 0, p.W, p.H)}
	for _, b := range blocks {
		draw.Draw(m, b.Rectangle, image.NewUniform(b.NRGBA), image.Point{}, draw.Src)
	}
	return NewPicture(p.W, p.H, m.Pix)
}

// written has strokes as of letters in an area.
func written(p *Picture, in image.Rectangle, ink color.NRGBA) *Picture {
	var strokes []block
	for y := in.Min.Y; y+12 <= in.Max.Y; y += 18 {
		for x := in.Min.X; x+2 <= in.Max.X; x += 5 {
			strokes = append(strokes, block{image.Rect(x, y+x%3*2, x+2, y+12), ink})
		}
	}
	return painted(p, strokes...)
}

// A status light that is on has a colour, and one that is off is an empty ring. A ring in
// both is the same thing, however smooth it is.
func TestAlikeKnowsLights(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	ring := func(p *Picture, x, y int, r, smooth, card, line float64) *Picture {
		q := painted(p, block{image.Rect(x-24, y-24, x+24, y+24), tone(card)})
		pill(q, x, y, 0, r, smooth, tone(line))
		pill(q, x, y, 0, r-1.5, smooth, tone(card))
		return q
	}
	for _, r := range []float64{4, 5.5, 7, 9, 12} {
		for _, smooth := range []float64{1, 1.6} {
			for shift := range 12 {
				x, y := 700+shift, 100+shift*7%12
				off, on := ring(dark, x, y, r, smooth, 54, 120), ring(dark, x, y, r, smooth, 54, 120)
				pill(on, x, y, 0, r, smooth, color.NRGBA{60, 200, 110, 255})
				day := ring(light, x, y, r, smooth, 255, 195)
				if l := Alike(day, off); l.Unlike != 0 || len(l.Places) != 0 {
					t.Errorf("a light at %d,%d, %.1f large and %.1f smooth, that is off in both: %+v", x, y, r, smooth, l)
				}
				if l := Alike(day, on); len(l.Places) != 1 || !image.Pt(x, y).In(l.Places[0]) {
					t.Errorf("a light at %d,%d, %.1f large and %.1f smooth, that is on in one: %+v", x, y, r, smooth, l)
				}
			}
		}
	}
}

// Blurred photos have no edges, but they are not all the same.
func TestAlikeKnowsPhotos(t *testing.T) {
	const side, gap = 240, 12
	photo := func(seed uint64) *Picture {
		r, points, pix := rand.New(rand.NewPCG(seed, 7)), [side/gap + 1][side/gap + 1]float64{}, []byte(nil)
		for y := range points {
			for x := range points[y] {
				points[y][x] = 255 * r.Float64()
			}
		}
		for y := range side {
			for x := range side {
				up, down, u, v := points[y/gap], points[y/gap+1], float64(x%gap)/gap, float64(y%gap)/gap
				c := tone((up[x/gap]*(1-u)+up[x/gap+1]*u)*(1-v) + (down[x/gap]*(1-u)+down[x/gap+1]*u)*v)
				pix = append(pix, c.R, c.G, c.B, c.A)
			}
		}
		return NewPicture(side, side, pix)
	}
	for seed := range uint64(5) {
		if l := Alike(photo(seed), photo(seed+9)); l.Same() > .55 {
			t.Errorf("two photos are the same to %.2f", l.Same())
		}
	}
}

// A cursor blinks, so it can be in one of the pictures only. That says less than which button
// is chosen, as small as that may be, and as faint the ring of the other one.
func TestAlikeKnowsWhatACursorIs(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	for _, r := range []float64{8, 6} {
		for _, dot := range []color.NRGBA{{53, 132, 228, 255}, tone(128)} {
			with := func(p *Picture, shift, chosen int, card, ring float64) *Picture {
				q := painted(p, block{image.Rect(660, 80, 760, 160), tone(card)})
				for i := range 2 {
					x, y := 700+shift, 100+i*30+shift*5%12
					if i == chosen {
						pill(q, x, y, 0, r, 1, dot)
						pill(q, x, y, 0, r*.44, 1, tone(255))
						continue
					}
					pill(q, x, y, 0, r, 1, tone(ring))
					pill(q, x, y, 0, r-1.5, 1, tone(card))
				}
				return q
			}
			for shift := range 12 {
				for chosen := range 2 {
					night, bar := with(dark, shift, chosen, 54, 84), image.Rect(560+shift, 90, 562+shift, 114)
					own := Alike(painted(with(light, shift, chosen, 255, 222), block{bar, tone(20)}), night)
					if other := Alike(with(light, shift, 1-chosen, 255, 222), night); own.Unlike == 0 || !own.Closer(other) || other.Closer(own) {
						t.Errorf("%v of radius %v, button %d, %d further: its own with a cursor %+v is worse than the other %+v", dot, r, chosen, shift, own, other)
					}
				}
			}
		}
	}
}

// Captions, and the lines around cards, can be strong in one theme and faint in the other. A
// card can have a line around it in one, and a tone of its own in the other. That is still
// more like it than a page without them.
func TestAlikeKnowsWhatIsFaint(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	page := image.Rect(540, 80, 780, 190)
	with := func(p *Picture, what string, shift int, paper, ink float64) *Picture {
		q, at := painted(p, block{page, tone(paper)}), image.Rect(560+shift, 90+shift, 740+shift, 160+shift)
		if what == "captions" {
			return written(q, at, tone(ink))
		}
		for i := range 2 {
			card := image.Rect(at.Min.X, at.Min.Y+i*40, at.Max.X, at.Min.Y+i*40+30)
			if q = painted(q, block{card, tone(ink)}); paper > 128 {
				q = painted(q, block{card.Inset(1), tone(paper)})
			}
		}
		return q
	}
	for _, what := range []string{"captions", "cards"} {
		for _, ink := range [][2]float64{{195, 84}, {225, 114}, {155, 74}} { // on white, and on 54
			for shift := range 12 {
				night := with(dark, what, shift, 54, ink[1])
				own, other := Alike(with(light, what, shift, 255, ink[0]), night), Alike(painted(light, block{page, tone(255)}), night)
				if len(own.Places) != 0 || !own.Closer(other) {
					t.Errorf("%s of %v, %d further: %+v, and without them %+v", what, ink, shift, own, other)
				}
			}
		}
	}
}

// Themes use colours as they like. That tells little about which pictures belong together,
// and nothing about what differs.
func TestAlikeKnowsWhatThemesDo(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	blue, button, text := color.NRGBA{0, 122, 255, 255}, image.Rect(660, 90, 748, 118), image.Rect(510, 130, 710, 146)
	day := painted(light, block{button, blue})
	night := painted(dark, block{button, tone(70)}) // this theme has no colour for it
	if own, other := Alike(day, night), Alike(written(painted(light, block{button, tone(225)}), text, tone(40)), night); !own.Closer(other) || other.Closer(own) {
		t.Errorf("a button without its colour %+v is worse than other text %+v", own, other)
	}
	bar := image.Rect(0, 0, light.W, 38)
	for _, other := range []image.Rectangle{image.Rect(660, 90, 760, 120), image.Rect(120, 300, 696, 396)} { // a tab, a heading
		day, night = painted(light, block{bar, blue}, block{other, tone(225)}), painted(dark, block{bar, tone(50)}, block{other, blue})
		if l := Alike(day, night); len(l.Places) != 0 {
			t.Errorf("a bar has the colour in light, and %v in the dark: %+v", other, l)
		}
	}
	// And a window can be smaller for a moment. No other page is as wrong as that.
	page := image.Rect(0, 0, light.W, light.H)
	other := Alike(written(painted(light, block{page, blue}), page, tone(255)), dark)
	if l := Alike(light, NewPicture(dark.W, dark.H-12, dark.Pix()[:(dark.H-12)*dark.W*4])); l.Closer(other) {
		t.Errorf("a picture of another size %+v is better than %+v", l, other)
	}
}

// A switch that is off is white on white in light, with a thin line around its knob, and in the
// dark the knob is bright all over. It is the same thing, unless only one of them is on.
func TestAlikeKnowsSwitches(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	for shift := range 12 {
		x, y := 660+shift, 90+shift*5%12
		day := func(on bool) *Picture { return switched(light, x, y, on, 255, 225, 255, 195) }
		night := switched(dark, x, y, false, 54, 85, 205, 70)
		if l := Alike(day(false), night); l.Unlike != 0 || len(l.Places) != 0 || !l.Other() {
			t.Errorf("a switch at %d,%d that is off in both: %+v", x, y, l)
		}
		if l := Alike(day(true), night); len(l.Places) != 1 || !image.Pt(x+24, y+12).In(l.Places[0]) {
			t.Errorf("a switch at %d,%d that is on in one of them: %+v", x, y, l)
		}
	}
}

// Three tones next to each other can have another order in the dark: a coloured bar, a field in
// it, and what the field has around it. That is the same thing, unless they are in other places.
func TestAlikeKnowsTones(t *testing.T) {
	const side = 240
	bands := func(seed uint64, tones ...byte) *Picture {
		r, pix := rand.New(rand.NewPCG(seed, 1)), make([]byte, side*side*4)
		for y := 0; y < side; {
			high := 5 + r.IntN(20)
			for x := 0; x < side; {
				wide, tone := 3+r.IntN(5), tones[r.IntN(len(tones))]
				for v := y; v < min(side, y+high); v++ {
					for u := x; u < min(side, x+wide); u++ {
						copy(pix[(v*side+u)*4:], []byte{tone, tone, tone, 255})
					}
				}
				x += wide
			}
			y += high
		}
		return NewPicture(side, side, pix)
	}
	for seed := range uint64(5) {
		light, dark := bands(seed, 91, 255, 160), bands(seed, 91, 33, 200)
		if l := Alike(light, dark); l.Unlike != 0 || l.Drawn < 300 {
			t.Errorf("the same in other tones: %+v", l)
		}
		if l := Alike(light, bands(seed+9, 91, 33, 200)); l.Same() > .3 {
			t.Errorf("something else in those tones: %.2f is the same", l.Same())
		}
	}
}

// Two pictures of a window can differ in nothing but which of its buttons is chosen, or which
// card with some lines of text. The dark one belongs to the light one with the same button. If
// the chosen one has a colour, the other light picture is said to differ, and where.
func TestAlikeKnowsWhatIsChosen(t *testing.T) {
	light, dark := dialog(t, "0.light"), dialog(t, "0.dark")
	night := NewPicture(dark.W, dark.H, slices.Clone(dark.Pix())) // the paper has a strong colour
	for i := 0; i < len(night.pix); i += 4 {
		night.pix[i], night.pix[i+2] = night.pix[i]/2, byte(min(255, int(night.pix[i+2])+80))
	}
	grey := func(v byte) color.NRGBA { return color.NRGBA{v, v, v, 255} }
	type look struct{ chosen, on, other, off color.NRGBA } // a button and its label
	for _, theme := range []struct {
		name        string
		light, dark look
		night       *Picture
	}{
		{"blue", look{color.NRGBA{0, 122, 255, 255}, grey(255), grey(225), grey(40)}, look{color.NRGBA{10, 132, 255, 255}, grey(255), grey(50), grey(230)}, dark},
		{"navy", look{color.NRGBA{0, 122, 255, 255}, grey(255), grey(225), grey(40)}, look{color.NRGBA{10, 132, 255, 255}, grey(255), color.NRGBA{25, 50, 130, 255}, grey(230)}, night},
		{"grey", look{grey(40), grey(255), grey(225), grey(40)}, look{grey(230), grey(30), grey(50), grey(230)}, dark},
	} {
		for _, gap := range []int{0, 4, 30} {
			for _, size := range []image.Point{{88, 28}, {88, 28 + 1}, {240, 28}, {248, 140}, {248, 140 + 1}} { // the odd ones have text
				lines := size.Y % 2
				at := []image.Rectangle{image.Rect(41, light.H+20, 93, light.H+48), image.Rect(93+gap, light.H+20, 93+gap+size.X, light.H+20+size.Y)}
				with := func(p *Picture, is look, chosen int) *Picture {
					m := image.NewNRGBA(image.Rect(0, 0, p.W, p.H+180))
					draw.Draw(m, m.Rect, image.NewUniform(color.NRGBA{p.Pix()[(30*p.W+30)*4], p.Pix()[(30*p.W+30)*4+1], p.Pix()[(30*p.W+30)*4+2], 255}), image.Point{}, draw.Src)
					copy(m.Pix, p.Pix())
					badge := grey(130) // far away is something that has a colour in light only
					if p == light {
						badge = theme.light.chosen
					}
					draw.Draw(m, image.Rect(1100, light.H+140, 1130, light.H+154), image.NewUniform(badge), image.Point{}, draw.Src)
					for i, r := range at {
						back, ink := is.other, is.off
						if i == chosen {
							back, ink = is.chosen, is.on
						}
						draw.Draw(m, r, image.NewUniform(back), image.Point{}, draw.Src)
						for y := r.Min.Y + 8; lines > 0 && y < r.Max.Y-16; y += 16 {
							for x := r.Min.X + 12; x < r.Max.X-12; x += 5 { // strokes, as of letters
								draw.Draw(m, image.Rect(x, y+x%3*2, x+2, y+12), image.NewUniform(ink), image.Point{}, draw.Src)
							}
						}
					}
					return NewPicture(m.Rect.Dx(), m.Rect.Dy(), m.Pix)
				}
				for chosen := range 2 {
					what := fmt.Sprintf("%s, %d apart, %v, number %d", theme.name, gap, size, chosen)
					d := with(theme.night, theme.dark, chosen)
					own, other := Alike(with(light, theme.light, chosen), d), Alike(with(light, theme.light, 1-chosen), d)
					if !own.Closer(other) || other.Closer(own) {
						t.Errorf("%s: its own is not closer: %+v, the other %+v", what, own, other)
					}
					if len(own.Places) != 0 {
						t.Errorf("%s: its own is said to differ at %v", what, own.Places)
					}
					for i, r := range at {
						if in := slices.ContainsFunc(other.Places, func(p image.Rectangle) bool { return r.Min.Add(r.Size().Div(2)).In(p) }); !in && theme.name == "blue" && size.Y < 100 {
							t.Errorf("%s: of the other, that button %d differs is not said: %v", what, i, other.Places)
						}
					}
				}
			}
		}
	}
}

func BenchmarkAlike(b *testing.B) {
	l, d := dialog(b, "0.light"), dialog(b, "0.dark")
	b.SetBytes(int64(len(l.Pix())))
	for b.Loop() {
		Alike(l, d)
	}
}
