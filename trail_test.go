package pair

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// film draws a clip like those of interfaces: text that is typed and scrolls, a menu
// that opens and closes, and a pointer. The text has as many colours as asked for.
func film(t testing.TB, name string, n, w, h, modes, colours int) []Image {
	r := rand.New(rand.NewSource(int64(n*w + h)))
	page := make([][]byte, modes) // much higher than the picture
	for m := range page {
		ink := synth(r, w, 4*h, colours)
		page[m] = bytes.Repeat([]byte{byte(250 - 100*m), 240, 230, 255}, w*4*h)
		for y := range 4 * h {
			if y%12 > 6 {
				continue // between the lines
			}
			for x := 4; x < w-4-(y/12*37)%(w/2+1); x++ {
				if (x*7+y/12)%11 > 3 {
					o := (y*w + x) * 4
					copy(page[m][o:o+3], ink[o:])
				}
			}
		}
	}
	starts := make([]int, n)
	for i := range starts {
		starts[i] = i * 40
	}
	names, err := ClipNames(name, starts, n*40, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []Image
	for i, name := range names {
		im := Image{Name: name, W: w, H: h}
		for m := range modes {
			top := h * min(i, n/3) / n * 3 / 2
			p := bytes.Clone(page[m][top*w*4:][:w*h*4])
			box := func(x0, y0, x1, y1 int, c byte) {
				for y := max(y0, 0); y < min(y1, h); y++ {
					for x := max(x0, 0); x < min(x1, w); x++ {
						copy(p[(y*w+x)*4:], []byte{c, c + byte(m), c, 255})
					}
				}
			}
			box(4, h-14, 4+i*3, h-6, 60) // what is typed
			if i%16 > 8 {
				box(w/4, h/4, w*3/4, h*3/4, 200)
				box(w/4+3, h/4+3+i%16*3, w*3/4-3, h/4+8+i%16*3, 90)
			}
			box(i*5%w, i*3%h, i*5%w+6, i*3%h+9, 0) // the pointer
			im.Pix = append(im.Pix, p)
		}
		out = append(out, im)
	}
	return out
}

// loading gives images that have the pixels of others only when they are asked for them.
func loading(images []Image) []Image {
	out := slices.Clone(images)
	for i, im := range images {
		out[i].Pix = nil
		out[i].Load = func(mode int) ([]byte, error) { return bytes.Clone(im.Pix[mode]), nil }
	}
	return out
}

// same checks that a file has just these pictures, read in every way there is, and that
// a player needs few of them at a time.
func same(t *testing.T, b []byte, images []Image) *File {
	t.Helper()
	f, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	for i, im := range images {
		if w, h := f.Size(i); w != im.W || h != im.H || f.Images[i] != im.Name {
			t.Fatalf("image %d: wrong size or name", i)
		}
		for m := range im.Pix {
			if !bytes.Equal(rgba(t, f, i, m), im.Pix[m]) {
				t.Fatalf("image %d mode %d differs", i, m)
			}
		}
	}
	checkSpec(t, b, images)
	modes := len(f.Modes)
	next := 0
	var kept [][]byte
	if err := f.Walk(func(i, m int, pix []byte) error {
		if i*modes+m != next {
			t.Fatalf("Walk gave image %d mode %d as number %d", i, m, next)
		}
		next++
		kept = append(kept, pix)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for k, pix := range kept {
		if !bytes.Equal(pix, images[k/modes].Pix[k%modes]) {
			t.Fatalf("image %d mode %d differs in Walk", k/modes, k%modes)
		}
	}
	return f
}

// direct packs images without a colour table, whatever is smaller.
func direct(t testing.TB, modes []string, images []Image) []byte {
	j := newJob(Encoder{Depth: DefaultDepth}, len(modes), images)
	if err := j.count(); err != nil {
		t.Fatal(err)
	}
	h := header{direct: true, modes: modes}
	for _, im := range images {
		h.images = append(h.images, im.Name)
	}
	return newLane(j, h).run()
}

// needed says how many frames of a file are needed again later, at the worst moment.
func needed(f *File) int {
	last := make([]int, len(f.h.frames))
	for i, fr := range f.h.frames {
		if fr.parent >= 0 {
			last[fr.parent] = i
		}
	}
	most := 0
	for i := range last {
		n := 0
		for j := range i + 1 {
			if last[j] > i {
				n++
			}
		}
		most = max(most, n)
	}
	return most
}

func TestEncodeClip(t *testing.T) {
	for _, c := range []struct{ n, w, h, modes, colours int }{
		{40, 160, 120, 2, 30},
		{30, 121, 77, 1, 200},
		{30, 121, 77, 2, 5000},
		{20, 90, 70, 3, 40},
		{12, 200, 180, 2, 70000}, // too many for a table
		{2, 1, 1, 1, 1},
		{5, 7, 3, 2, 3},
	} {
		name := fmt.Sprintf("%+v", c)
		images := film(t, "demo", c.n, c.w, c.h, c.modes, c.colours)
		modes := []string{"a", "b", "c"}[:c.modes]
		b, err := Encode(modes, images)
		if err != nil {
			t.Fatal(name, err)
		}
		f := same(t, b, images)
		if k := f.Clips(); len(k) != 1 || len(k[0].Frames) != c.n || k[0].End != c.n*40 {
			t.Errorf("%s: the clips are %+v", name, k)
		}
		if n := needed(f); n > trailLength*c.modes {
			t.Errorf("%s: a player has to keep %d frames", name, n)
		}
		// The same if the pixels are loaded, however much the encoder keeps of them.
		for _, room := range []int{maxChanges, 5000, 0} {
			func() {
				defer func(old int) { maxChanges = old }(maxChanges)
				maxChanges = room
				again, err := Encoder{}.Encode(modes, loading(images))
				if err != nil || !bytes.Equal(b, again) {
					t.Errorf("%s: a clip that is loaded gives another file (%v)", name, err)
				}
			}()
		}
		stills := slices.Clone(images)
		for i := range stills {
			stills[i].Name = fmt.Sprint(i)
		}
		if s, _ := Encode(modes, stills); c.n >= 20 && len(s) < len(b) {
			t.Errorf("%s: %d bytes, but %d as pictures that have nothing to do with each other", name, len(b), len(s))
		}
	}
}

// TestClipAnywhere packs clips whose images are in any order, among others.
func TestClipAnywhere(t *testing.T) {
	r := rand.New(rand.NewSource(71))
	images := slices.Concat(film(t, "one", 14, 80, 60, 2, 20), film(t, "two", 9, 80, 60, 2, 3000), blankSet())
	last := images[13]
	last.Name = "how it ends"
	images = append(images, last)
	for range 3 {
		r.Shuffle(len(images), func(i, j int) { images[i], images[j] = images[j], images[i] })
		b, err := Encode(both, loading(images))
		if err != nil {
			t.Fatal(err)
		}
		f := same(t, b, images)
		later := map[int]bool{}
		for _, c := range f.Clips() {
			for _, i := range c.Frames[1:] {
				later[i] = true
			}
		}
		if len(later) != 13+8 {
			t.Fatalf("%d later images", len(later))
		}
		// An old decoder shows the first image of a clip, and it must not need the rest.
		n := f.Info()
		for i := range images {
			for m := range both {
				j := f.h.frameOf(i, m)
				if later[i] {
					continue
				}
				if n.Frames[j].Depth > DefaultDepth {
					t.Errorf("%q needs %d others", images[i].Name, n.Frames[j].Depth)
				}
				for ; j >= 0; j = n.Frames[j].Parent {
					if of := j * len(images) / len(n.Frames); later[of] {
						t.Errorf("%q builds on %q", images[i].Name, images[of].Name)
					}
				}
			}
		}
	}
}

// TestClipSizes packs a clip of a window that changes its size.
func TestClipSizes(t *testing.T) {
	big := film(t, "demo", 24, 120, 90, 2, 60)
	for i := range big {
		im := &big[i]
		w, h := 120-i*i%50, 90-i*7%40
		for m, p := range im.Pix {
			var small []byte
			for y := range h {
				small = append(small, p[y*120*4:][:w*4]...)
			}
			im.Pix[m] = small
		}
		im.W, im.H = w, h
	}
	b, err := Encode(both, big)
	if err != nil {
		t.Fatal(err)
	}
	same(t, b, big)
}

// TestClipWork packs a clip in which each image builds on the one before, until a
// decoder would have to do more for one than it is willing to.
func TestClipWork(t *testing.T) {
	const w, h = 64, 48
	images := film(t, "demo", 100, w, h, 1, 10)
	open := func() error {
		b, err := Encode(both[:1], images)
		if err != nil {
			t.Fatal(err)
		}
		same(t, b, images)
		_, err = OpenLimit(bytes.NewReader(b), w*h)
		return err
	}
	if err := open(); err != ErrTooLarge {
		t.Fatalf("the clip is too short for this test: %v", err)
	}
	defer func(old int) { workLimit = old }(workLimit)
	workLimit = 4 * w * h
	if err := open(); err != nil {
		t.Error(err)
	}
}

func TestClipEveryTime(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(0))
	for _, colours := range []int{30, 4000} {
		images := loading(film(t, "demo", 25, 110, 80, 2, colours))
		var want []byte
		for _, procs := range []int{1, 2, 3, 8, 8} {
			runtime.GOMAXPROCS(procs)
			got, err := Encode(both, images)
			if err != nil {
				t.Fatal(err)
			}
			if want == nil {
				want = got
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("%d colours: encoding changed with %d processors", colours, procs)
			}
		}
	}
}

func TestProgress(t *testing.T) {
	for _, colours := range []int{30, 4000, 70000} {
		for _, name := range []string{"demo", ""} {
			images := film(t, "demo", 12, 200, 180, 2, colours)
			if name == "" {
				for i := range images {
					images[i].Name = fmt.Sprint(i)
				}
			}
			for _, depth := range []int{0, -1} {
				var heard []int
				var busy atomic.Int32
				e := Encoder{Depth: depth, Progress: func(done, all int) bool {
					if busy.Add(1) != 1 || all != len(images) {
						t.Errorf("Progress(%d, %d) while another one runs, or with a wrong sum", done, all)
					}
					heard = append(heard, done)
					busy.Add(-1)
					return true
				}}
				if _, err := e.Encode(both, images); err != nil {
					t.Fatal(err)
				}
				if !slices.IsSorted(heard) || heard[0] != 0 || heard[len(heard)-1] != len(images) {
					t.Errorf("%d colours, %q: progress was %v", colours, name, heard)
				}
				for _, at := range []int{0, 1, len(images) / 2, len(images)} {
					more := -1
					e.Progress = func(done, _ int) bool {
						if done >= at {
							more++
						}
						return done < at
					}
					if b, err := e.Encode(both, loading(images)); err != ErrStopped || b != nil {
						t.Errorf("%d colours, %q: stopped after %d images, got %d bytes and %v", colours, name, at, len(b), err)
					}
					if more != 0 {
						t.Errorf("%d colours, %q: Progress ran %d more times after it had said stop", colours, name, more)
					}
				}
			}
		}
	}
}

func TestLoadErrors(t *testing.T) {
	defer func(old int) { maxChanges = old }(maxChanges)
	maxChanges = 0 // so that the encoder reads all of them twice
	broken := errors.New("broken")
	for _, colours := range []int{30, 4000, 70000} {
		good := loading(film(t, "demo", 12, 200, 180, 2, colours))
		for _, c := range []struct {
			name string
			load func(call int, pix []byte) ([]byte, error)
			want string
		}{
			{"an error at first", func(int, []byte) ([]byte, error) { return nil, broken }, "broken"},
			{"an error later", func(call int, p []byte) ([]byte, error) {
				if call > 1 {
					return nil, broken
				}
				return p, nil
			}, "broken"},
			{"too few pixels", func(call int, p []byte) ([]byte, error) { return p[4:], nil }, "wrong pixel count"},
			{"too few pixels later", func(call int, p []byte) ([]byte, error) { return p[4*min(call-1, 1):], nil }, "wrong pixel count"},
			{"other pixels later", func(call int, p []byte) ([]byte, error) {
				p[0] += byte(call)
				p[1] ^= byte(call * 99)
				return p, nil
			}, "have changed"},
		} {
			images := slices.Clone(good)
			var calls atomic.Int32
			images[7].Load = func(mode int) ([]byte, error) {
				p, err := good[7].Load(mode)
				if err != nil || mode == 0 {
					return p, err
				}
				return c.load(int(calls.Add(1)), p)
			}
			b, err := Encode(both, images)
			if err == nil && colours > 60000 && strings.HasSuffix(c.name, "later") {
				continue // the pixels are only needed once
			}
			if err == nil || !strings.Contains(err.Error(), c.want) || b != nil {
				t.Errorf("%d colours, %s: %v", colours, c.name, err)
			}
		}
	}
	if _, err := Encode(both, []Image{{Name: "a", W: 1, H: 1}}); err == nil {
		t.Error("an image without pixels was accepted")
	}
}

// TestClipMemory looks at what the encoder keeps while it packs a long clip.
func TestClipMemory(t *testing.T) {
	images := loading(film(t, "demo", 200, 60, 50, 2, 30))
	for _, direct := range []bool{false, true} {
		var l *lane
		most := 0
		j := newJob(Encoder{Depth: 4, Progress: func(done, all int) bool {
			planes, models := 0, 0
			for i := range l.planes {
				if l.planes[i] != nil {
					planes++
				}
				if l.models[i] != nil {
					models++
				}
			}
			most = max(most, planes, models)
			return true
		}}, 2, images)
		l = &lane{}
		if err := j.count(); err != nil {
			t.Fatal(err)
		}
		h := header{direct: direct, modes: both, colours: len(j.tables[0])}
		want := trailLength + 1 // and the first image, which others can build on
		if direct {
			want *= 2
		}
		for _, im := range images {
			h.images = append(h.images, im.Name)
		}
		l = newLane(j, h)
		b := l.run()
		if b == nil {
			t.Fatal(j.err)
		}
		if most > want {
			t.Errorf("direct %v: up to %d frames were in memory, want %d", direct, most, want)
		}
		held := 0
		for _, p := range j.ids {
			if p != nil {
				held++
			}
		}
		if held > 1 {
			t.Errorf("the pixels of %d images stayed in memory", held)
		}
	}
}

// TestFilms checks the two files that the JavaScript tests play. To write them again, run
// it with PAIR_FILMS=1.
func TestFilms(t *testing.T) {
	images := film(t, "demo", 60, 120, 90, 2, 30)
	for name, pack := range map[string]func() []byte{
		"testdata/film.pair": func() []byte {
			b, err := Encode(both, images)
			if err != nil {
				t.Fatal(err)
			}
			return b
		},
		"testdata/film-direct.pair": func() []byte { return direct(t, both, images) },
	} {
		if os.Getenv("PAIR_FILMS") != "" {
			if err := os.WriteFile(name, pack(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		f := same(t, readFile(t, name), images)
		if len(f.Clips()) != 1 || f.Info().Direct != strings.Contains(name, "direct") {
			t.Errorf("%s is not what the tests need", name)
		}
	}
}

func TestWalkErrors(t *testing.T) {
	b, err := Encode(both, film(t, "demo", 9, 60, 50, 2, 30))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	stop, n := errors.New("enough"), 0
	if err := f.Walk(func(int, int, []byte) error {
		if n++; n == 5 {
			return stop
		}
		return nil
	}); err != stop || n != 5 {
		t.Errorf("got %v after %d pictures", err, n)
	}
	b[len(b)-1] ^= 1
	if f, err = Open(bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}
	if err := f.Walk(func(int, int, []byte) error { return nil }); err != ErrChecksum {
		t.Errorf("a damaged file gives %v", err)
	}
}

// TestChange keeps what differs from an image to the next, and makes the next one from
// it when the colours have got other numbers.
func TestChange(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	rank := []uint32{3, 0, 4, 1, 2}
	ranked := func(p *plane) *plane {
		q := newPlane(p.w, p.h)
		for i, v := range p.pix {
			q.pix[i] = rank[v]
		}
		return q
	}
	for _, sizes := range [][4]int{{0, 0, 9, 7}, {9, 7, 9, 7}, {4, 9, 12, 5}, {300, 2, 70000, 1}, {20, 20, 3, 3}} {
		for n := range 20 {
			var last *plane
			if sizes[0] > 0 {
				last = newPlane(sizes[0], sizes[1])
				for i := range last.pix {
					last.pix[i] = uint32(r.Intn(len(rank)))
				}
			}
			p := newPlane(sizes[2], sizes[3])
			if last != nil {
				p.startFrom(last)
			}
			for range n * len(p.pix) / 20 {
				p.pix[r.Intn(len(p.pix))] = uint32(r.Intn(len(rank)))
			}
			c := newChange(last, p)
			if last != nil {
				last = ranked(last)
			}
			if got := c.apply(last, rank); got.w != p.w || got.h != p.h || !slices.Equal(got.pix, ranked(p).pix) {
				t.Fatalf("%v: the image has changed", sizes)
			}
		}
	}
}
