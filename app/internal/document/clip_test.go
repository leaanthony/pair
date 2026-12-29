package document

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/leaanthony/pair"
)

// scene is a window of w × h with some text in it, and a bar that goes on by n.
func scene(w, h, n int, dark bool) []byte {
	pix := make([]byte, w*h*4)
	paper, ink := byte(250), byte(20)
	if dark {
		paper, ink = ink, paper
	}
	for i := range w * h {
		x, y, v := i%w, i/w, paper
		if y%24 > 8 && y%24 < 18 && (x*7+y/24*13)%11 < 4 {
			v = ink
		}
		if y > h-12 && x < n*9%w {
			v = 128
		}
		copy(pix[i*4:], []byte{v, v, v, 255})
	}
	return pix
}

// Two recordings go together by the clock, whatever is in them.
func TestAlong(t *testing.T) {
	names := map[*Picture]string{nil: "-"}
	film := func(what string, at ...int) (all []Frame) {
		for i, at := range at {
			p := &Picture{W: 2, H: 2, pix: bytes.Repeat([]byte{what[0], byte(i), 0, 255}, 4)}
			names[p] = fmt.Sprint(what, i)
			all = append(all, Frame{at, []*Picture{p}})
		}
		return all
	}
	for _, c := range []struct {
		name         string
		one, other   []int
		end, others  int // when they end
		want         string
		until, beats int
	}{
		{"one at a time", []int{0, 400}, []int{0, 800}, 1000, 1000, "0:a0b0 400:a1b0 800:a1b1", 1000, 40},
		{"what comes at nearly the same time is one frame", []int{0, 118, 400}, []int{0, 131, 290}, 1000, 900, "0:a0b0 120:a1b1 280:a1b2 400:a2b2", 1000, 40},
		{"the first is shorter, and stays", []int{0, 80}, []int{0, 80, 1604}, 500, 2010, "0:a0b0 80:a1b1 1600:a1b2", 2010, 40},
		{"the second is shorter, and stays", []int{0, 80, 1604}, []int{0}, 2010, 90, "0:a0b0 80:a1b0 1600:a2b0", 2010, 40},
		{"what is over before the next beat is left out", []int{0, 10, 500}, []int{0, 495, 505, 515}, 600, 600, "0:a1b0 480:a1b1 520:a2b3", 600, 40},
		{"it ends after its last beat", []int{0}, []int{0, 38}, 39, 39, "0:a0b0 40:a0b1", 41, 40},
		{"to the millisecond", []int{0, 10}, []int{0, 11}, 20, 20, "0:a0b0 10:a1b0 11:a1b1", 20, 1},
	} {
		first := film("a", c.one...)
		for i := range first { // the other one goes in the middle of three modes
			first[i].Pics = []*Picture{first[i].Pics[0], nil, first[i].Pics[0]}
		}
		clip, err := NewClip(first, c.end, 3)
		if err != nil {
			t.Fatal(err)
		}
		both, err := clip.Along(1, film("b", c.other...), c.others, c.beats)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		var got []string
		for _, f := range both.Frames {
			if f.Pics[0] != f.Pics[2] {
				t.Errorf("%s: the third mode is not as it was", c.name)
			}
			got = append(got, fmt.Sprint(f.At, ":", names[f.Pics[0]], names[f.Pics[1]]))
		}
		if s := strings.Join(got, " "); s != c.want || both.End != c.until || both.Plays != 3 {
			t.Errorf("%s: it is %s until %d and plays %d times, and should be %s until %d", c.name, s, both.End, both.Plays, c.want, c.until)
		}
		if clip.Frames[0].Pics[1] != nil {
			t.Errorf("%s: the clip itself has changed", c.name)
		}
	}

	clip, err := NewClip([]Frame{{0, []*Picture{{W: 2, H: 2, pix: make([]byte, 16)}, nil}}}, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := clip.Along(1, []Frame{{0, []*Picture{{W: 2, H: 3, pix: make([]byte, 24)}}}}, 100, 40); err == nil {
		t.Error("one of another size can't go with it")
	}
}

func TestFilm(t *testing.T) {
	const w, h = 300, 200 // the squares at two sides are not whole
	f := &Film{}
	var pics []*Picture
	for _, n := range []int{0, 1, 1, 2, 0} {
		pix := scene(w, h, n, false)
		p := f.Add(w, h, pix)
		if want := bytes.Clone(pix); true {
			clear(pix) // the film keeps nothing of it
			if !bytes.Equal(p.Pix(), want) {
				t.Fatalf("picture %d is not as it was", len(pics))
			}
		}
		pics = append(pics, p)
	}
	if pics[1] != pics[2] {
		t.Error("nothing changed, and it is another picture")
	}
	if pics[0] == pics[4] || !pics[0].Equal(pics[4]) || pics[0].Equal(pics[1]) {
		t.Error("pictures are not told apart")
	}
	if whole := w * h * 4; f.Size > whole/8 {
		t.Errorf("they take %d bytes, and one is %d", f.Size, whole)
	}
	if !pics[0].Opaque() || pics[0].Brightness() < .5 {
		t.Error("a picture in squares is not as others are")
	}
}

// strip is a clip of frames that are the given numbers, each a second long, and names
// says which are left, with their times.
func strip(t *testing.T, numbers ...int) *Clip {
	t.Helper()
	f, made := &Film{}, map[int]*Picture{}
	var frames []Frame
	for i, n := range numbers {
		if made[n] == nil {
			made[n] = f.Add(80, 40, scene(80, 40, n, false))
		}
		frames = append(frames, Frame{i * 1000, []*Picture{made[n]}})
	}
	c, err := NewClip(frames, len(numbers)*1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (c *Clip) told(of *Clip) string {
	out := ""
	for _, f := range c.Frames {
		out += fmt.Sprintf("%d@%d ", slices.IndexFunc(of.Frames, func(g Frame) bool { return g.Pics[0] == f.Pics[0] }), f.At)
	}
	return out + fmt.Sprint("to ", c.End)
}

func TestCutting(t *testing.T) {
	c := strip(t, 0, 1, 2, 3)
	for _, x := range []struct {
		name string
		do   func() (*Clip, error)
		want string
	}{
		{"all of it", func() (*Clip, error) { return c.Keep(0, 4000) }, "0@0 1@1000 2@2000 3@3000 to 4000"},
		{"more than all", func() (*Clip, error) { return c.Keep(-50, 9000) }, "0@0 1@1000 2@2000 3@3000 to 4000"},
		{"the middle", func() (*Clip, error) { return c.Keep(1000, 3000) }, "1@0 2@1000 to 2000"},
		{"from within a frame to within one", func() (*Clip, error) { return c.Keep(1700, 3100) }, "1@0 2@300 3@1300 to 1400"},
		{"a part of one frame", func() (*Clip, error) { return c.Keep(1200, 1300) }, "1@0 to 100"},
		{"without the start", func() (*Clip, error) { return c.Cut(0, 1500) }, "1@0 2@500 3@1500 to 2500"},
		{"without the end", func() (*Clip, error) { return c.Cut(2500, 4000) }, "0@0 1@1000 2@2000 to 2500"},
		{"without the middle", func() (*Clip, error) { return c.Cut(500, 3500) }, "0@0 3@500 to 1000"},
		{"without a part of one frame", func() (*Clip, error) { return c.Cut(1200, 1700) }, "0@0 1@1000 2@1500 3@2500 to 3500"},
		{"without nothing", func() (*Clip, error) { return c.Cut(1200, 1200) }, "0@0 1@1000 2@2000 3@3000 to 4000"},
		{"shorter pauses", func() (*Clip, error) { return c.Shorten(400) }, "0@0 1@400 2@800 3@1200 to 1600"},
		{"one frame longer", func() (*Clip, error) { return c.Hold(1, 5000) }, "0@0 1@1000 2@6000 3@7000 to 8000"},
		{"one frame gone too short", func() (*Clip, error) { return c.Hold(3, 0) }, "0@0 1@1000 2@2000 3@3000 to 3001"},
	} {
		got, err := x.do()
		if err != nil {
			t.Errorf("%s: %v", x.name, err)
		} else if got.told(c) != x.want {
			t.Errorf("%s: %s, not %s", x.name, got.told(c), x.want)
		}
	}
	if _, err := c.Keep(4000, 5000); err == nil {
		t.Error("nothing is left, and no error")
	}
	if _, err := c.Cut(0, 4000); err == nil {
		t.Error("all is cut, and no error")
	}
	// What is the same on both sides of a cut becomes one frame.
	again := strip(t, 0, 1, 0, 3)
	if got, err := again.Cut(1000, 2000); err != nil || got.told(again) != "0@0 3@2000 to 3000" {
		t.Errorf("the same on both sides: %v, %v", got.told(again), err)
	}
	for at, want := range map[int]int{0: 0, 999: 0, 1000: 1, 3999: 3, 9000: 3} {
		if got := c.Frame(at); got != want {
			t.Errorf("frame %d shows after %d ms, not %d", got, at, want)
		}
	}
}

// moving is a document with a clip of n frames in light and dark between two stills.
func moving(t *testing.T, n int) *Document {
	t.Helper()
	d := New("light", "dark")
	edit(t, d, func(s *State) error {
		films := [2]Film{}
		var frames []Frame
		for i := range n {
			f := Frame{At: i*40 + i*i}
			for m := range films {
				f.Pics = append(f.Pics, films[m].Add(300, 200, scene(300, 200, i, m == 1)))
			}
			frames = append(frames, f)
		}
		c, err := NewClip(frames, 99_999, 2)
		if err != nil {
			return err
		}
		still := func(n int) []*Picture {
			return []*Picture{NewPicture(300, 200, scene(300, 200, n, false)), NewPicture(300, 200, scene(300, 200, n, true))}
		}
		s.Images = []Image{{Name: "before", Pics: still(50)}, {Name: "demo", Clip: c}, {Name: "after", Pics: still(1)}}
		return nil
	})
	return d
}

// A clip in a file comes back as it was, between the images that were around it.
func TestClipInAFile(t *testing.T) {
	d := moving(t, 30)
	heard := 0.
	p, err := Pack(d.State(), func(done float64) bool {
		if done < heard-.001 || done > 1 {
			t.Errorf("it says %v after %v", done, heard)
		}
		heard = done
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	if heard < .9 {
		t.Errorf("the last that is said of it is %v", heard)
	}
	path := filepath.Join(t.TempDir(), "clip.pair")
	if err := Write(path, p.Bytes); err != nil {
		t.Fatal(err)
	}
	got, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	was, is := d.State(), got.State()
	if got.Dirty() || len(is.Images) != 3 || is.Images[0].Name != "before" || is.Images[2].Name != "after" || is.Images[1].Name != "demo" {
		t.Fatalf("it has %d images", len(is.Images))
	}
	a, b := was.Images[1].Clip, is.Images[1].Clip
	if b == nil || len(b.Frames) != 30 || b.End != a.End || b.Plays != 2 {
		t.Fatalf("the clip is %+v", b)
	}
	for i := range a.Frames {
		if b.Frames[i].At != a.Frames[i].At || !b.Frames[i].Pics[0].Equal(a.Frames[i].Pics[0]) || !b.Frames[i].Pics[1].Equal(a.Frames[i].Pics[1]) {
			t.Errorf("frame %d is not as it was", i)
		}
	}
	if is.Images[1].Pics[1] != b.Frames[0].Pics[1] || is.Images[0].Clip != nil {
		t.Error("the images don't have the pictures of their first frames")
	}
	if one := 300 * 200 * 2; is.Pixels() != was.Pixels() || is.Pixels() < one*2 || is.Pixels() > one*5/2 { // the clip counts for less than an image
		t.Errorf("it counts %d pixels, and %d before. An image has %d", is.Pixels(), was.Pixels(), one)
	}
	total := p.Info.Header + p.Info.TableBytes
	for i := range was.Images {
		total += p.Share(i)
	}
	if total != len(p.Bytes) {
		t.Errorf("the parts are %d bytes of %d", total, len(p.Bytes))
	}
	for f := 1; f < 30; f++ {
		if base, ok := p.Base(Place{1, f, 0}); !ok || base.Image == 1 && base.Frame == f {
			t.Errorf("frame %d builds on %+v, %v", f, base, ok)
		}
	}
	if _, err := Pack(d.State(), func(float64) bool { return false }); !errors.Is(err, ErrStopped) {
		t.Errorf("told to stop, it says %v", err)
	}
}

func TestEditAClip(t *testing.T) {
	d := moving(t, 5)
	id, whole := d.State().Images[1].ID, d.State().Images[1].Clip
	is := func(what string, ok bool) {
		t.Helper()
		if !ok {
			t.Errorf("%s: %+v", what, d.State().Images[1])
		}
	}
	now := func() Image { return d.State().Images[1] }
	edit(t, d, func(s *State) error { return s.AddMode("sepia") })
	is("a mode more", len(now().Pics) == 3 && len(now().Clip.Frames[4].Pics) == 3 && now().Clip.Frames[4].Pics[2] == nil)
	if p := d.State().Problems(); len(p) != 3 || p[1].Image != id || p[1].Mode != 2 {
		t.Errorf("without its pictures: %v", p)
	}
	edit(t, d, func(s *State) error { return s.Use(id, 1, 2) })
	is("one mode like another", now().Clip.Frames[3].Pics[2] == whole.Frames[3].Pics[1] && now().Pics[2] == whole.Frames[0].Pics[1])
	edit(t, d, func(s *State) error { return s.MoveMode(2, 0) })
	is("a mode first", now().Clip.Frames[3].Pics[0] == whole.Frames[3].Pics[1] && now().Clip.Frames[3].Pics[1] == whole.Frames[3].Pics[0])
	edit(t, d, func(s *State) error { return s.Put(id, 2, nil) })
	is("no pictures in a mode", now().Clip.Frames[3].Pics[2] == nil && now().Pics[2] == nil)
	edit(t, d, func(s *State) error { return s.RemoveMode(0) })
	is("a mode less", len(now().Clip.Frames[3].Pics) == 2 && now().Clip.Frames[3].Pics[0] == whole.Frames[3].Pics[0])
	if err := d.Edit("Put", func(s *State) error { return s.Put(id, 1, NewPicture(300, 200, scene(300, 200, 1, true))) }); err == nil {
		t.Error("one picture took the place of a clip's")
	}
	if err := d.Edit("Import", func(s *State) error {
		_, err := s.Import([]Loaded{{"demo.dark.png", NewPicture(300, 200, scene(300, 200, 1, true))}}, 0)
		return err
	}); err == nil {
		t.Error("a PNG took the place of a clip's")
	}
	short, err := whole.Keep(0, 1)
	if err != nil {
		t.Fatal(err)
	}
	edit(t, d, func(s *State) error { return s.Film(id, short) })
	is("only one frame", now().Clip == nil && now().Pics[0] == whole.Frames[0].Pics[0])
	for {
		if _, ok := d.Undo(); !ok {
			break
		}
		if len(d.State().Images) == 0 {
			return
		}
		is("undone", now().Clip != nil && now().Pics[0] == now().Clip.Frames[0].Pics[0])
	}
	t.Error("the first step was not taken back")
}

// A name that would have an image come back as something else is a problem.
func TestNamesOfClips(t *testing.T) {
	for _, x := range []struct{ still, clip, want string }{
		{"after", "demo", ""},
		{"demo@home", "clip", ""},
		{"demo@2x", "demo", ""},
		{"demo@home", "demo", ""},
		{"demo@5", "demo", "“demo@5” is a name for a frame of a clip"}, // which would be none any more
		{"demo", "demo", "Two images are called “demo”"},
		{"demo@00500", "demo", "“demo@00500” is a name for a frame of a clip"},
		{"demo@00041", "demo", "Two images are called “demo@00041”"},
		{"demo@00500-09999", "demo", "“demo@00500-09999” is a name for a frame of a clip"},
		{"after", "demo@00500", "A clip can't be called “demo@00500”"},
	} {
		d := moving(t, 3)
		edit(t, d, func(s *State) error { s.Images[2].Name, s.Images[1].Name = x.still, x.clip; return nil })
		got := ""
		for _, p := range d.State().Problems() {
			got += p.Text
		}
		if got != x.want {
			t.Errorf("a still %s and a clip %s: %q, not %q", x.still, x.clip, got, x.want)
		}
		if _, err := Pack(d.State(), nil); (err == nil) != (x.want == "") {
			t.Errorf("a still %s and a clip %s: packing says %v", x.still, x.clip, err)
		}
	}
	// Stills can look like a clip among themselves.
	d := build(t, "a.light.png", "a.dark.png", "b.light.png", "b.dark.png")
	edit(t, d, func(s *State) error { return s.Rename(s.Images[1].ID, "a@100-200") })
	if p := d.State().Problems(); len(p) != 1 || p[0].Image != d.State().Images[1].ID {
		t.Errorf("two stills with the names of a clip: %v", p)
	}
}

// The images of a clip in a file can have different sizes. Here they are images on their own,
// and stay so.
func TestClipOfSeveralSizes(t *testing.T) {
	raw, err := pair.Encoder{}.Encode([]string{"light"}, []pair.Image{
		{Name: "demo", W: 300, H: 200, Pix: [][]byte{scene(300, 200, 1, false)}},
		{Name: "demo@0100-0500", W: 320, H: 200, Pix: [][]byte{scene(320, 200, 2, false)}},
		{Name: "other", W: 300, H: 200, Pix: [][]byte{scene(300, 200, 3, false)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sizes.pair")
	if err := Write(path, raw); err != nil {
		t.Fatal(err)
	}
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if s := d.State(); len(s.Images) != 3 || s.Images[0].Clip != nil || len(s.Problems()) > 0 {
		t.Fatalf("%d images, a clip %v, and the problems %v", len(s.Images), s.Images[0].Clip, s.Problems())
	}
	edit(t, d, func(s *State) error { return s.Rename(s.Images[2].ID, "changed") })
	p, err := Pack(d.State(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(path, p.Bytes); err != nil {
		t.Fatal(err)
	}
	if d, err = Open(path); err != nil {
		t.Fatal(err)
	}
	if s := d.State(); len(s.Images) != 3 || s.Images[1].Name != "demo@0100-0500" || s.Images[2].Name != "changed" {
		t.Errorf("saved again, it has %d images, and the second is %s", len(s.Images), s.Images[1].Name)
	}
	// With one size, they would come back as a clip.
	edit(t, d, func(s *State) error {
		s.Images[1].Pics = []*Picture{NewPicture(300, 200, scene(300, 200, 2, false))}
		return nil
	})
	if s := d.State(); len(s.Problems()) != 1 {
		t.Errorf("with one size, the problems are %v", s.Problems())
	}
}

func TestExportAClip(t *testing.T) {
	d, dir := moving(t, 3), t.TempDir()
	if n, err := d.State().Export(dir); err != nil || n != 10 {
		t.Fatalf("%d were exported: %v", n, err)
	}
	var names []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := strings.Fields("after.dark.png after.light.png before.dark.png before.light.png demo.dark.png demo.light.png demo@00041.dark.png demo@00041.light.png demo@00084-99999x2.dark.png demo@00084-99999x2.light.png")
	if !reflect.DeepEqual(names, want) {
		t.Errorf("the files are %q", names)
	}
}
