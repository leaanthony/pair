package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/leaanthony/pair/app/internal/document"
)

// page is what a made-up window shows. Two of its pages differ in a tab, a switch or a word.
type page struct {
	n                                  int
	dark, cursor, tip, moon, same, dot bool
}

// String is short, as a story has many of them: 5L is page 5 in light, 5D in dark, and 5D|t has a
// cursor and a tip. m has a moon in dark, and a sun in light, s looks the same in both, and d has
// a dot, which is less than a cursor.
func (p page) String() string {
	s := fmt.Sprint(p.n, "L")
	if p.dark {
		s = fmt.Sprint(p.n, "D")
	}
	for i, on := range []bool{p.cursor, p.tip, p.moon, p.same, p.dot} {
		if on {
			s += "|tmsd"[i : i+1]
		}
	}
	return s
}

func pageOf(s string) page {
	has := func(c string) bool { return strings.Contains(s, c) }
	return page{int(s[0] - 48), has("D"), has("|"), has("t"), has("m"), has("s"), has("d")}
}

func (p page) picture() *document.Picture { return document.NewPicture(320, 240, p.look().Pix) }

func (p page) look() *image.NRGBA {
	p.dark = p.dark && !p.same
	m, ink, grey := card(320, 240, 3, p.dark), color.NRGBA{60, 64, 70, 255}, color.NRGBA{206, 208, 212, 255}
	back := m.NRGBAAt(0, 0)
	if p.dark {
		ink, grey = color.NRGBA{214, 220, 228, 255}, color.NRGBA{58, 62, 70, 255}
	}
	fill := func(c color.NRGBA, x, y, w, h int) {
		draw.Draw(m, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{}, draw.Src)
	}
	blue, white := color.NRGBA{0, 122, 255, 255}, color.NRGBA{255, 255, 255, 255}
	for i := range 2 {
		c := grey
		if i == p.n&1 {
			c = blue
		}
		fill(c, 200+i*56, 20, 46, 24)
	}
	if on := p.n >> 1 & 1; on == 1 {
		fill(blue, 210, 80, 40, 20)
		fill(white, 232, 82, 16, 16)
	} else {
		fill(grey, 210, 80, 40, 20)
		fill(white, 212, 82, 16, 16)
	}
	word := []int{9, 4, 9, 6, 9}
	if p.n>>2&1 == 1 {
		word = []int{9, 9, 4, 9, 4}
	}
	for i, h := range word {
		fill(ink, 200+i*9, 150-h, 2, h)
		fill(ink, 200+i*9, 150-h, 6, 2)
	}
	if p.cursor {
		fill(color.NRGBA{120, 128, 134, 255}, 250, 190, 2, 18)
	}
	if p.tip {
		fill(color.NRGBA{120, 128, 134, 255}, 150, 200, 60, 20)
	}
	if p.dot {
		fill(ink, 218, 206, 6, 6)
	}
	if p.moon { // or a sun in light
		fill(ink, 290, 206, 20, 20)
		if fill(back, 294, 210, 12, 12); p.dark {
			fill(back, 290, 206, 10, 20)
		}
	}
	return m
}

// What a picture replaces, and what happens to that. The best one is where it belongs, nothing
// is lost that is of another page, and it is said what became of what was there.
func TestLanding(t *testing.T) {
	const up, differ, same, again = "Light and dark line up", "They differ in 1 place", "It looks the same in both", "Nothing has changed"
	for _, c := range []struct{ story, file, title, text, button string }{
		{"0L 0D| 0D", "[0L 0D]", up, "This one replaces the dark one from before.", "Keep Both"},
		{"0L| 0D 0L", "[0L 0D]", up, "This one replaces the light one from before.", "Keep Both"},
		{"0L 0D| 0D keep", "[0L 0D] [0L 0D|]", up, "", ""},
		{"0L 0D| 0D keep undo", "[0L 0D]", up, "", ""},
		{"0L 0D 0D|", "[0L 0D]", again, "It is there already, but for a cursor or scroll bar.", "Keep Both"},
		{"0L 0D 0D| keep", "[0L 0D] [- 0D|]", again, "", ""},
		{"0L 0D 0D", "[0L 0D]", again, "It is there already.", ""},
		{"0L 0D 0L|d 0D|", "[0L 0D] [0L|d -]", again, "It is there already, but for a cursor or scroll bar.", "Keep Both"},
		{"0Ls 0D|s 0Ds", "[0Ls 0Ds]", same, "This one replaces the dark one from before.", "Keep Both"},
		{"0Lm 0D|m 0Dm", "[0Lm 0Dm]", differ, "This one replaces the dark one from before.", "Show"},
		{"0Lm 0Dm 0D|m", "[0Lm 0Dm]", again, "The new one is no better. They still differ in 1 place.", "Show"},
		{"0Lm 0Dm 0Dm", "[0Lm 0Dm]", again, "They still differ in 1 place.", "Show"},

		{"0L 2D 0D", "[0L 0D] [- 2D]", up, "The dark one from before is in “page-2” now.", ""},
		{"0L 2D 2L", "[2L 2D] [0L -]", up, "The light one from before is in “page-2” now.", ""},
		{"0L 2D 3L 0D", "[0L 0D] [3L -] [- 2D]", up, "The dark one from before is in “page-3” now.", ""},
		{"0L 2D 2Ld+2Dd drop 0D", "[0L 0D] [2Ld -] [- 2D]", up, "The dark one from before is in “page-3” now.", ""},
		{"0Lm 2Dm 0Dm", "[0Lm 0Dm] [- 2Dm]", differ, "The dark one from before is in “page-2” now.", "Show"},
		{"0L 0D 2D", "[0L 0D] [- 2D]", "Taken in dark", "Swap the theme and take it again for the other one.", ""},
		{"0L+2D save 0D", "[0L 2D] [- 0D]", "Taken in dark", "“page” has a dark one already, so this is a new image.", ""},
		{"0L+0D| save 0D", "[0L 0D]", up, "This one replaces the dark one from before.", "Keep Both"},

		{"0L+0D", "[0L 0D]", up, "“page” has both now.", ""},
		{"0L 0L|+0D|", "[0L| 0D|]", up, "They replace the light one from before.", "Keep Both"},
		{"0L 0L|+0D| keep", "[0L| 0D|] [0L -]", up, "", ""},
		{"0L 0L|+0D", "[0L 0D]", up, "“page” has both now.", ""},
		{"0L+0D| 0L|+0D|", "[0L| 0D|]", up, "They replace the light one from before.", "Keep Both"},
		{"0L+0D| 0L|+0D", "[0L 0D]", up, "They replace the dark one from before.", "Keep Both"},
		{"0Lt+0D|t 0L|t+0Dt", "[0Lt 0Dt]", up, "They replace the dark one from before.", "Keep Both"},
		{"0L+0D 0L|+0D|", "[0L 0D]", again, "Both are there already, but for a cursor or scroll bar.", "Keep Both"},
		{"0L+0D 0L|+0D| keep", "[0L 0D] [0L| 0D|]", again, "", ""},
		{"0L+0D 0L|+0D| keep 0L|+0D|", "[0L 0D] [0L| 0D|]", again, "Both are there already.", ""},
		{"0L+0D 0L+0D", "[0L 0D]", again, "Both are there already.", ""},
		{"0Lm+0D|m 0Lm+0Dm", "[0Lm 0Dm]", differ, "They replace the dark one from before.", "Show"},
		{"0Lm+0Dm 0Lm+0D|m", "[0Lm 0Dm]", again, "The new one is no better. They still differ in 1 place.", "Show"},
		{"0L 2D 0L|+0D|", "[0L| 0D|] [- 2D]", up, "They replace the light one from before. The dark one is in “page-2” now.", "Keep Both"},
		{"0L 2D 0L+0D", "[0L 0D] [- 2D]", up, "The dark one from before is in “page-2” now.", ""},
		{"2L 0Lm+0Dm", "[2L -] [0Lm 0Dm]", differ, "Besides the colours, that is.", "Show"},
	} {
		b, of := newBench(t), map[*document.Picture]page{}
		for _, step := range strings.Fields(c.story) {
			switch step {
			case "keep":
				b.toast.press()
			case "undo":
				b.undo()
			case "drop": // the last picture, by hand
				if err := b.doc.Edit("Remove Picture", func(st *document.State) error { return st.Put(st.Images[len(st.Images)-1].ID, 1, nil) }); err != nil {
					t.Fatal(err)
				}
			case "save": // and it is opened again later
				clear(b.taken)
			default:
				var shots []shot
				for _, name := range strings.Split(step, "+") {
					p := pageOf(name)
					shots = append(shots, shot{of: aim{app: "Page"}, pic: p.picture(), dark: p.dark})
					of[shots[len(shots)-1].pic] = p
				}
				b.caught(shots...)
			}
			b.run(.05)
		}
		var file []string
		for _, im := range b.now.Images {
			var in []string
			for _, p := range im.Pics {
				if p == nil {
					in = append(in, "-")
				} else {
					in = append(in, of[p].String())
				}
			}
			file = append(file, "["+strings.Join(in, " ")+"]")
		}
		b.want("the file after "+c.story, strings.Join(file, " "), c.file)
		if b.want("what is said after "+c.story, b.toast.title, c.title); c.text != "" {
			b.want("and more after "+c.story, b.toast.text, c.text)
			b.want("the button after "+c.story, b.toast.button, c.button)
		}
	}
}

// Keep Both comes later, when the modes may be in another order or have other names, or another
// file is open.
func TestKeepBothLater(t *testing.T) {
	for _, closed := range []bool{false, true} {
		b := newBench(t)
		for _, name := range []string{"0L", "0D|", "0D"} {
			p := pageOf(name)
			b.caught(shot{of: aim{app: "Page"}, pic: p.picture(), dark: p.dark})
		}
		b.run(.1)
		if closed {
			b.show(document.New("dark", "light"))
		} else if err := b.doc.Edit("Move Mode", func(st *document.State) error { return st.MoveMode(0, 1) }); err != nil {
			t.Fatal(err)
		}
		b.toast.press()
		b.run(.1)
		if closed {
			b.want("the images of another file", len(b.now.Images), 0)
			continue
		}
		b.want("the modes", b.modesOf("page-2"), "dark light ")
		b.want("the one from before is in its own mode", b.now.Images[1].Pics[0].Equal(pageOf("0D|").picture()), true)
	}
}

// What is to be kept is not lost because its mode is gone, or because a clip begins with it.
func TestKeepBothWhateverElse(t *testing.T) {
	doc, p := document.New("light", "Night"), pageOf("0D|").picture()
	if err := doc.Edit("Add Clip", func(st *document.State) error {
		pics := []*document.Picture{nil, p}
		st.Images = append(st.Images, document.Image{Name: "clip", Clip: &document.Clip{Frames: []document.Frame{{Pics: pics}, {At: 40, Pics: pics}}, End: 80}, Pics: pics})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"Night", "dark"} {
		if err := keepBoth(doc, "Page", map[string]*document.Picture{mode: p}); err != nil {
			t.Fatal(err)
		}
		st := doc.State()
		if im := st.Images[len(st.Images)-1]; im.Clip != nil || im.Pics[slices.Index(st.Modes, mode)] != p {
			t.Errorf("the picture is not kept in %s: %+v", mode, st)
		}
	}
}

// Another tab may be nothing but another grey. That is no place that differs, but it says that
// this is another page, which does not take the place of the right one.
func TestBetter(t *testing.T) {
	moon := []image.Rectangle{image.Rect(0, 0, 24, 24)}
	was := document.Likeness{Drawn: 100, Unlike: 4, Turned: 96, Places: moon}
	for _, c := range []struct {
		l          document.Likeness
		now, later bool
	}{
		{document.Likeness{Drawn: 100, Turned: 100}, true, true},
		{document.Likeness{Drawn: 100, Turned: 100, Moved: 1}, false, false},
		{document.Likeness{Drawn: 100, Unlike: 3, Turned: 97, Places: moon}, true, true},
		{document.Likeness{Drawn: 100, Unlike: 4, Turned: 96, Places: moon}, false, true},
		{document.Likeness{Drawn: 100, Unlike: 6, Turned: 94, Places: append(moon, image.Rect(90, 0, 114, 24))}, false, false},
	} {
		if now, later := better(c.l, was); now != c.now || later != c.later {
			t.Errorf("%+v: %v and %v", c.l, now, later)
		}
	}
	if now, later := better(document.Likeness{}, document.Likeness{Drawn: 100, Turned: 100}); now || later {
		t.Error("two that line up have to stay together")
	}
}

// Whatever the order in which pages are taken, one theme at a time or both at once, each has one
// image with both of its modes at the end. Nothing is lost on the way but a picture that is there
// with another cursor, no two images are the same, and none is said to line up that does not.
func TestShotsAtRandom(t *testing.T) {
	const pages = 8
	seen := map[page][]byte{}
	for i := range pages * 16 {
		p := page{i >> 4, i&1 > 0, i&2 > 0, i&4 > 0, i&8 > 0, false, false}
		seen[p] = p.picture().Pix()
	}
	for i := range pages * pages * 2 {
		n, m, moon := i>>4, i>>1&7, i&1 > 0
		a, b := page{n: n, moon: moon}.picture(), page{n: m, moon: moon, dark: true}.picture()
		if l := document.Alike(a, b); (len(l.Places) == 0) != (n == m && !moon) {
			t.Fatalf("page %d in light and %d in dark, moon %v: %+v", n, m, moon, l)
		}
	}
	for seed := range uint64(150) {
		r := rand.New(rand.NewPCG(seed, 1))
		odds := func(one int) bool { return one > 0 && r.IntN(one) == 0 }
		blinks, moon, tips, keeps, opens := !odds(3), odds(4), r.IntN(2)*4, r.IntN(2)*8, r.IntN(3)/2*12 // how often, in one of so many
		s, doc, of, story := &studio{taken: map[*document.Picture]bool{}}, document.New("light", "dark"), map[*document.Picture]page{}, ""
		var took []shot
		wrong := func(format string, about ...any) {
			t.Helper()
			t.Fatalf("%d:%s: %s", seed, story, fmt.Sprintf(format, about...))
		}
		take := func(p page) shot {
			c := shot{of: aim{app: "Page"}, pic: document.NewPicture(320, 240, seen[p]), dark: p.dark}
			of[c.pic] = p
			return c
		}
		level := func() (n int) { // how many images line up
			for _, im := range doc.State().Images {
				if im.Pics[0] != nil && im.Pics[1] != nil && len(document.Alike(im.Pics[0], im.Pics[1]).Places) == 0 {
					n++
				}
			}
			return n
		}
		put := func(shots ...shot) {
			for _, c := range shots {
				story += fmt.Sprintf(" %v", of[c.pic])
			}
			before := level()
			at, err := s.lands(doc, shots...)
			if err != nil && err != document.ErrNoChange {
				wrong("%v", err)
			}
			if !at.again {
				for _, c := range shots {
					s.taken[c.pic], s.last = c.dark, c
				}
			}
			took = append(took, shots...)
			st := doc.State()
			has := func(im document.Image, c shot) bool {
				p := im.Pics[map[bool]int{false: 0, true: 1}[c.dark]]
				return p != nil && document.Steady(p, c.pic)
			}
			for _, c := range took {
				if !slices.ContainsFunc(st.Images, func(im document.Image) bool { return has(im, c) }) {
					wrong("%v is lost", of[c.pic])
				}
			}
			if len(shots) == 2 && !slices.ContainsFunc(st.Images, func(im document.Image) bool { return has(im, shots[0]) && has(im, shots[1]) }) {
				wrong("the last two are not together")
			}
			for i, a := range st.Images {
				for _, b := range st.Images[:i] {
					if slices.EqualFunc(a.Pics, b.Pics, func(p, q *document.Picture) bool { return p == q || p != nil && q != nil && p.Equal(q) }) {
						wrong("%s and %s are the same", b.Name, a.Name)
					}
				}
			}
			if n := level(); n < before {
				wrong("%d lined up, and now %d", before, n)
			}
			if at.twin && len(at.places) == 0 {
				im := st.Images[len(st.Images)-1]
				if at.id != 0 {
					im = st.Images[st.Index(at.id)]
				}
				if a, b := of[im.Pics[0]], of[im.Pics[1]]; a != (page{n: b.n, cursor: b.cursor, tip: b.tip}) || !b.dark {
					wrong("%v and %v are said to line up", a, b)
				}
			}
			if len(at.spare) > 0 && odds(keeps) {
				story += " kept"
				if err := keepBoth(doc, "Page", at.spare); err != nil {
					wrong("%v", err)
				}
				for _, c := range shots {
					s.taken[c.pic] = c.dark
				}
			}
		}
		// Each page in light and in dark, some of them more than once, and perhaps some in one only.
		var todo []page
		some, whole := r.Perm(pages)[:2+r.IntN(4)], !odds(4)
		for _, n := range some {
			if whole || odds(2) {
				todo = append(todo, page{n: n})
			}
			if whole || odds(2) {
				todo = append(todo, page{n: n, dark: true})
			}
			for range r.IntN(3) {
				todo = append(todo, page{n: n, dark: odds(2), tip: odds(tips)})
			}
		}
		r.Shuffle(len(todo), func(i, j int) { todo[i], todo[j] = todo[j], todo[i] })
		opened := false
		for _, p := range todo {
			if odds(opens) { // the file is saved, and opened again later
				story += " opened"
				clear(s.taken)
				s.last, opened = shot{}, true
			}
			p.cursor, p.moon = odds(2), moon
			c := take(p)
			if odds(5) { // both at once, and the cursor is waited for
				other := p
				if other.dark = !p.dark; !blinks {
					other.cursor = odds(2)
				}
				put(c, take(other))
				continue
			}
			all, _ := s.mates(doc.State(), c)
			if i, night, l := partner(all, c.pic, c.dark); blinks && i >= 0 && len(l.Places) > 0 { // see outwait
				p.cursor = !p.cursor
				other := take(p)
				if _, later := all[i].gets(night, l); later && nearer(document.Alike(all[i].pic, other.pic), l) {
					c = other
				}
			}
			put(c)
		}
		if !whole || opened {
			continue
		}
		st, right := doc.State(), 0
		for _, im := range st.Images {
			a, b := im.Pics[0], im.Pics[1]
			good := func(p *document.Picture) bool { return p != nil && !of[p].tip }
			if good(a) && good(b) && of[a].n == of[b].n && (!blinks || of[a].cursor == of[b].cursor) {
				right++
			} else if (good(a) || good(b)) && keeps == 0 { // two with a tip can be left over, whatever they are of
				wrong("at the end an image has %v and %v", of[a], of[b])
			}
		}
		if right < len(some) || right > len(some) && keeps == 0 {
			wrong("of %d pages, %d are right", len(some), right)
		}
	}
}
