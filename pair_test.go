package pair

import (
	"bytes"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"math/rand"
	"os"
	"slices"
	"testing"
	"time"
)

func loadPNG(t testing.TB, path string) (int, int, []byte) {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	im, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	switch m := im.(type) {
	case *image.NRGBA:
		return w, h, m.Pix
	case *image.RGBA: // PNG only produces this for opaque images
		return w, h, m.Pix
	}
	t.Fatalf("%s: unexpected type %T", path, im)
	return 0, 0, nil
}

func fixture(t testing.TB, dir string, names, modes []string) []Image {
	var out []Image
	for _, n := range names {
		im := Image{Name: n}
		for _, m := range modes {
			w, h, p := loadPNG(t, "testdata/"+dir+"/"+n+"."+m+".png")
			im.W, im.H = w, h
			im.Pix = append(im.Pix, p)
		}
		out = append(out, im)
	}
	return out
}

func rgba(t testing.TB, f *File, i, m int) []byte {
	t.Helper()
	p, err := f.RGBA(i, m)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func inspect(t testing.TB, b []byte) Info {
	t.Helper()
	f, err := Open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return f.Info()
}

func roundTrip(t testing.TB, modes []string, images []Image) []byte {
	t.Helper()
	b, err := Encode(modes, images)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	for i, im := range images {
		if w, h := f.Size(i); w != im.W || h != im.H || f.Images[i] != im.Name {
			t.Fatalf("image %d: wrong size or name", i)
		}
		for m := range modes {
			if !bytes.Equal(rgba(t, f, i, m), im.Pix[m]) {
				t.Fatalf("image %d mode %d differs", i, m)
			}
			// And again from a fresh file, with nothing decoded beforehand.
			g, err := Open(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(rgba(t, g, i, m), im.Pix[m]) {
				t.Fatalf("image %d mode %d differs when extracted alone", i, m)
			}
		}
	}
	return b
}

var both = []string{"light", "dark"}

func TestFixtures(t *testing.T) {
	d := fixture(t, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both)
	b := roundTrip(t, both, d)
	n := inspect(t, b)
	t.Logf("dialog, both modes: %d bytes, header %d, colours %d", len(b), n.Header, n.Colours)
	for i, f := range n.Frames {
		t.Logf("  %d: %+v", i, f)
	}
	if n.Frames[5].Copies == 0 {
		t.Error("the moved content in image 5 was not found")
	}
	if len(b) > 34380 {
		t.Errorf("larger than the 34380-byte prototype: %d", len(b))
	}
	light := fixture(t, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both[:1])
	t.Logf("dialog, light only: %d bytes", len(roundTrip(t, both[:1], light)))
	t.Logf("dialog, first image only: %d bytes", len(roundTrip(t, both[:1], light[:1])))
	p := roundTrip(t, both, fixture(t, "photo", []string{"hero"}, both))
	n = inspect(t, p)
	t.Logf("photo, both modes: %d bytes, direct %v", len(p), n.Direct)
}

// synth makes a random picture. Few colours gives flat art, many gives noise.
func synth(r *rand.Rand, w, h, colours int) []byte {
	pal := make([][4]byte, colours)
	for i := range pal {
		r.Read(pal[i][:])
	}
	p := make([]byte, w*h*4)
	for i := 0; i < w*h; i++ {
		copy(p[i*4:], pal[r.Intn(colours)][:])
		if i > 0 && r.Intn(4) > 0 {
			copy(p[i*4:i*4+4], p[i*4-4:i*4])
		}
	}
	return p
}

func TestShapes(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for _, s := range [][2]int{{1, 1}, {1, 9}, {9, 1}, {2, 2}, {3, 5}, {17, 33}, {64, 40}} {
		for _, col := range []int{1, 2, 3, 200} { // colours include random alpha
			for modes := 1; modes <= 3; modes++ {
				var ims []Image
				for k := 0; k < 3; k++ {
					im := Image{Name: fmt.Sprint(k), W: s[0] + k*r.Intn(3), H: s[1] + k*r.Intn(3)}
					for m := 0; m < modes; m++ {
						im.Pix = append(im.Pix, synth(r, im.W, im.H, col))
					}
					ims = append(ims, im)
				}
				ims = append(ims, ims[1]) // an exact repeat
				checkSpec(t, roundTrip(t, []string{"a", "b", "c"}[:modes], ims), ims)
			}
		}
	}
}

func TestTooManyColours(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	p := make([]byte, 300*300*4)
	r.Read(p)
	q := bytes.Clone(p)
	r.Read(q[:4000])
	b := roundTrip(t, both, []Image{{Name: "x", W: 300, H: 300, Pix: [][]byte{p, p}}, {Name: "y", W: 300, H: 300, Pix: [][]byte{q, p}}})
	if n := inspect(t, b); !n.Direct {
		t.Error("expected direct colour")
	}
}

// Content moved in both directions at once, with new pixels at the edges.
func TestDiagonalMove(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	const w, h = 200, 160
	a := synth(r, w, h, 50)
	b := synth(r, w, h, 2)
	for y := 0; y < h-13; y++ {
		copy(b[((y+13)*w+21)*4:((y+14)*w)*4], a[y*w*4:(y*w+w-21)*4])
	}
	f := roundTrip(t, both[:1], []Image{{Name: "a", W: w, H: h, Pix: [][]byte{a}}, {Name: "b", W: w, H: h, Pix: [][]byte{b}}})
	if n := inspect(t, f); n.Frames[1].Copies == 0 {
		t.Error("diagonal move not found")
	}
}

func TestSIMD(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	table := make([]uint32, 256)
	for i := range table {
		table[i] = r.Uint32()
	}
	for n := 0; n <= 131; n++ {
		for off := 0; off < 4; off++ {
			for rep := 0; rep < 20; rep++ {
				a, b := make([]uint32, n+off), make([]uint32, n+off)
				for i := range a {
					a[i] = uint32(r.Intn(256))
					if i > 0 && r.Intn(12) > 0 {
						a[i] = a[i-1]
					}
					b[i] = a[i]
					if r.Intn(rep+1) == 0 {
						b[i] ^= 1 << r.Intn(32)
					}
				}
				if x, y := diffCount(a[off:], b[off:]), diffCountGo(a[off:], b[off:]); x != y {
					t.Fatalf("diffCount n=%d: %d, want %d", n, x, y)
				}
				// Sentinels catch writes outside the range.
				x, y := make([]uint32, n+off+8), make([]uint32, n+off+8)
				for i := range x {
					x[i], y[i] = 0xdeadbeef, 0xdeadbeef
				}
				expand(x[off:off+n], a[off:], table)
				expandGo(y[off:off+n], a[off:], table)
				for i := range x {
					if x[i] != y[i] {
						t.Fatalf("expand n=%d at %d", n, i)
					}
				}
				if !bytes.Equal(expandBytes(a[off:], table), expandBytesGo(a[off:], table)) {
					t.Fatalf("expandBytes n=%d", n)
				}
			}
		}
	}
}

func TestDamage(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	b := roundTrip(t, both[:1], []Image{{Name: "a", W: 40, H: 30, Pix: [][]byte{synth(r, 40, 30, 9)}}})
	for i := range b {
		c := bytes.Clone(b)
		c[i] ^= 0x10
		if _, err := Decode(c); err == nil {
			t.Fatalf("damage at byte %d not noticed", i)
		}
		if _, err := Decode(b[:i]); err == nil {
			t.Fatalf("truncation at %d not noticed", i)
		}
	}
}

// reseal repairs the header checksum so altered headers reach the real parser.
func reseal(b []byte) []byte {
	n, err := headerSize(b)
	if err != nil || n > len(b) {
		return b
	}
	b = bytes.Clone(b)
	copy(b[n-4:], putSum(nil, crc32.ChecksumIEEE(b[:n-4])))
	// Block checksums would stop most altered files, so repair those too.
	h, err := parse(b, DefaultMaxPixels)
	if err != nil {
		return b
	}
	body := b[n:]
	cut := func(k block) []byte {
		if k.off+int64(k.size) > int64(len(body)) {
			return nil
		}
		return body[k.off:][:k.size]
	}
	h.coded = cut(h.table)
	for i := range h.frames {
		h.frames[i].coded = cut(h.frames[i].data)
	}
	return h.marshal()
}

// openAll decodes every image by itself, then all of them at once, and reports
// whether any of them could be decoded. Both ways must give the same result.
func openAll(t testing.TB, b []byte, limit int) bool {
	t.Helper()
	d, err := OpenLimit(bytes.NewReader(b), limit)
	if err != nil || len(d.h.frames) > 64 {
		return false
	}
	some, all := false, true
	for i := range d.Images {
		for m := range d.Modes {
			_, err := d.RGBA(i, m)
			some, all = some || err == nil, all && err == nil
		}
	}
	e, err := OpenLimit(bytes.NewReader(b), limit)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.decode(); (err == nil) != all {
		t.Fatalf("every image decoded by itself: %v, but all at once: %v", all, err)
	}
	for i, p := range d.planes {
		q := e.planes[i]
		if (p == nil) != (q == nil) || p != nil && !slices.Equal(p.pix, q.pix) {
			t.Fatalf("frame %d changes when all are decoded at once", i)
		}
		// The assembly that applies the colours does not check for this.
		if p != nil && d.tables != nil && int(slices.Max(p.pix)) >= len(d.tables[0]) {
			t.Fatalf("frame %d uses a colour that is not in the table", i)
		}
	}
	return some
}

// FuzzDecode alters files, repairing checksums so the changes are not just refused.
func FuzzDecode(f *testing.F) {
	r := rand.New(rand.NewSource(6))
	a := Image{Name: "a", W: 40, H: 30, Pix: [][]byte{synth(r, 40, 30, 9), synth(r, 40, 30, 9)}}
	c := Image{Name: "c", W: 44, H: 28, Pix: [][]byte{synth(r, 44, 28, 9), synth(r, 44, 28, 9)}}
	b, _ := Encode(both, []Image{a, c, a})
	f.Add(b)
	for _, s := range []*ColourSpace{DisplayP3(), wideSpace(false)} {
		b, _ := EncodeSpace(s, both, []Image{a}, 0)
		f.Add(b)
	}
	// A small direct-colour file, built by hand since Encode would pick indexed.
	var flat []*plane
	for _, im := range []Image{a, c} {
		for _, p := range im.Pix {
			flat = append(flat, &plane{im.W, im.H, bytesToPacked(p)})
		}
	}
	h := header{direct: true, modes: both, images: []string{"a", "c"}}
	f.Add(encodeFrames(h, flat, nil, 4, new(race), 0))
	f.Fuzz(func(t *testing.T, b []byte) {
		openAll(t, reseal(b), 1<<14)
	})
}

func benchPlane(b *testing.B) (idx, other, table []uint32) {
	ims := fixture(b, "dialog", []string{"0", "5"}, both)
	var flat []*plane
	for _, im := range ims {
		for _, p := range im.Pix {
			flat = append(flat, &plane{im.W, im.H, bytesToPacked(p)})
		}
	}
	t, p := index(flat, 2)
	b.SetBytes(int64(len(p[0].pix) * 4))
	b.ResetTimer()
	return p[0].pix, p[1].pix, t[0]
}

func BenchmarkDiffCount(b *testing.B) {
	x, y, _ := benchPlane(b)
	for b.Loop() {
		diffCount(x, y)
	}
}
func BenchmarkDiffCountGo(b *testing.B) {
	x, y, _ := benchPlane(b)
	for b.Loop() {
		diffCountGo(x, y)
	}
}
func BenchmarkExpand(b *testing.B) {
	x, _, t := benchPlane(b)
	d := make([]uint32, len(x))
	for b.Loop() {
		expand(d, x, t)
	}
}
func BenchmarkExpandGo(b *testing.B) {
	x, _, t := benchPlane(b)
	d := make([]uint32, len(x))
	for b.Loop() {
		expandGo(d, x, t)
	}
}
func BenchmarkEncode(b *testing.B) {
	d := fixture(b, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both)
	for b.Loop() {
		Encode(both, d)
	}
}
func BenchmarkDecode(b *testing.B) {
	f, _ := Encode(both, fixture(b, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both))
	for b.Loop() {
		Decode(f)
	}
}

// blankSet has an image that is one flat colour, so every guess about it is
// right and its patch takes no bytes. Images after it share its ancestors.
func blankSet() []Image {
	const w, h = 13, 25
	type fill struct{ x, y, w, h, v int }
	var out []Image
	for i, fills := range [][]fill{
		{{0, 0, w, h, 160}, {6, 4, 7, 14, 120}, {1, 14, 3, 5, 80}},
		{{0, 0, w, h, 160}},
		{{0, 0, w, h, 0}, {5, 2, 2, 17, 80}},
		{{0, 0, w, h, 0}, {4, 0, 9, 17, 40}, {10, 0, 1, 17, 0}, {8, 10, 2, 12, 160}},
	} {
		light, dark := make([]byte, w*h*4), make([]byte, w*h*4)
		for _, f := range fills {
			for y := f.y; y < f.y+f.h; y++ {
				for x := f.x; x < f.x+f.w; x++ {
					o, v := (y*w+x)*4, byte(f.v)
					copy(light[o:], []byte{v, v, v, 255})
					copy(dark[o:], []byte{255 - v, 255 - v, 255 - v, 255})
				}
			}
		}
		out = append(out, Image{Name: fmt.Sprint(i), W: w, H: h, Pix: [][]byte{light, dark}})
	}
	return out
}

// TestOrder decodes images in every order. An image must not affect another
// one, even when its own patch takes no bytes.
func TestOrder(t *testing.T) {
	d := blankSet()
	b, err := Encode(both, d)
	if err != nil {
		t.Fatal(err)
	}
	checkSpec(t, b, d)
	if !slices.ContainsFunc(inspect(t, b).Frames, func(f FrameInfo) bool {
		return f.Parent >= 0 && f.Patches > 0 && f.DataBytes == 0
	}) {
		t.Fatal("no image has an empty patch, so this test checks nothing")
	}
	f, err := Open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	var try func(order []int)
	try = func(order []int) {
		if len(order) < len(d) {
			for i := range d {
				if !slices.Contains(order, i) {
					try(append(slices.Clone(order), i))
				}
			}
			return
		}
		f.Release()
		for _, i := range order {
			for m := range both {
				if !bytes.Equal(rgba(t, f, i, m), d[i].Pix[m]) {
					t.Errorf("order %v: image %d mode %d differs", order, i, m)
				}
			}
		}
	}
	try(nil)
}

// TestWriteRaw writes files and reference pixels for web/test.mjs. The pixels
// are the original PNGs', not this decoder's output.
func TestWriteRaw(t *testing.T) {
	dir := os.Getenv("PAIR_RAW")
	if dir == "" {
		t.Skip("PAIR_RAW not set")
	}
	r := rand.New(rand.NewSource(7))
	alpha := []Image{}
	for k := 0; k < 3; k++ {
		alpha = append(alpha, Image{Name: fmt.Sprint(k), W: 90 + k, H: 70, Pix: [][]byte{synth(r, 90+k, 70, 300), synth(r, 90+k, 70, 5)}})
	}
	spaces := map[string]*ColourSpace{"wide": DisplayP3(), "custom": wideSpace(true)}
	for name, ims := range map[string][]Image{
		"wide":   {alpha[0]},
		"custom": {alpha[1]},
		"dialog": fixture(t, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both),
		"photo":  fixture(t, "photo", []string{"hero"}, both),
		"alpha":  alpha,
		"blank":  blankSet(),
	} {
		os.MkdirAll(dir+"/"+name, 0o755)
		b := roundTrip(t, both, ims)
		s := spaces[name]
		if s != nil {
			var err error
			if b, err = EncodeSpace(s, both, ims, DefaultDepth); err != nil {
				t.Fatal(err)
			}
		}
		os.WriteFile(dir+"/"+name+".pair", b, 0o644)
		for i, im := range ims {
			for m, p := range im.Pix {
				os.WriteFile(fmt.Sprintf("%s/%s/%d.%d.rgba", dir, name, i, m), p, 0o644)
				if s != nil {
					p = bytes.Clone(p)
					s.ToSRGB(p)
					os.WriteFile(fmt.Sprintf("%s/%s/%d.%d.srgb", dir, name, i, m), p, 0o644)
				}
			}
		}
	}
}

// TestHostile feeds the decoder altered headers with valid checksums. None may
// crash, and none may take long.
func TestHostile(t *testing.T) {
	r := rand.New(rand.NewSource(8))
	mk := func(w, h int) Image {
		return Image{Name: "a", W: w, H: h, Pix: [][]byte{synth(r, w, h, 9), synth(r, w, h, 9)}}
	}
	good, err := Encode(both, []Image{mk(40, 30), mk(44, 28), mk(40, 30)})
	if err != nil {
		t.Fatal(err)
	}
	n := inspect(t, good)
	head := n.Header - 4
	accepted := 0
	var slowest time.Duration
	for i := 0; i < 5000; i++ {
		b := bytes.Clone(good)
		for k := 0; k <= r.Intn(3); k++ {
			at := 5 + r.Intn(head-5)
			switch r.Intn(3) {
			case 0:
				b[at] = byte(r.Intn(256))
			case 1:
				b[at] ^= 1 << r.Intn(8)
			case 2:
				b[at] = byte(r.Intn(6))
			}
		}
		start := time.Now()
		if openAll(t, reseal(b), 1<<14) {
			accepted++
		}
		slowest = max(slowest, time.Since(start))
	}
	t.Logf("%d of 5000 altered files still decoded; slowest took %v", accepted, slowest)
	if accepted == 0 {
		t.Error("no altered file got past the parser, so this tested little")
	}
	if slowest > 2*time.Second {
		t.Error("a small file kept the decoder busy")
	}
}

func BenchmarkDecodeAll(b *testing.B) {
	f, _ := Encode(both, fixture(b, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both))
	for b.Loop() {
		d, _ := Decode(f)
		for i := range d.Images {
			for m := range d.Modes {
				d.RGBA(i, m)
			}
		}
	}
}

// countingReader records which bytes are read.
type countingReader struct {
	b    []byte
	read []bool
}

func (c *countingReader) ReadAt(p []byte, off int64) (int, error) {
	n, err := bytes.NewReader(c.b).ReadAt(p, off)
	for i := range n {
		c.read[int(off)+i] = true
	}
	return n, err
}

// Damage to one image must not affect images that do not depend on it, and an
// image must never read another branch's data.
func TestIsolation(t *testing.T) {
	d := fixture(t, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both)
	b := roundTrip(t, both, d)
	n := inspect(t, b)
	o, _ := Open(bytes.NewReader(b))
	for i := range d {
		needs := map[int]bool{}
		for j := i; j >= 0; j = n.Frames[j].Parent {
			needs[j] = true
		}
		c := bytes.Clone(b)
		for j, f := range o.h.frames {
			if !needs[j] && f.data.size > 0 {
				c[int64(n.Header)+f.data.off] ^= 1
			}
		}
		r := &countingReader{c, make([]bool, len(c))}
		f, err := Open(r)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(rgba(t, f, i, 1), d[i].Pix[1]) {
			t.Fatalf("image %d differs", i)
		}
		for j, f := range o.h.frames {
			at := n.Header + int(f.data.off)
			if at >= 4096 && !needs[j] && r.read[at] {
				t.Errorf("image %d read image %d's data", i, j)
			}
		}
		for j := range d {
			if _, err := f.RGBA(j, 0); j != 0 && !needs[j] && err != ErrChecksum {
				t.Errorf("damage to image %d not noticed", j)
			}
		}
	}
}

func TestDepths(t *testing.T) {
	d := fixture(t, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both)
	for _, depth := range []int{0, 1, 2, 4, 1000} {
		b, err := EncodeDepth(both, d, depth)
		if err != nil {
			t.Fatal(err)
		}
		n := inspect(t, b)
		most, deepest, sum := 0, 0, 0
		for _, f := range n.Frames {
			most, deepest = max(most, f.PathBytes), max(deepest, f.Depth)
			sum += f.PathBytes
		}
		if deepest > depth {
			t.Errorf("depth %d exceeds the limit %d", deepest, depth)
		}
		k := n.Header + n.TableBytes
		t.Logf("limit %d: file %d, deepest %d, one image needs %d on average, %d at most", depth, len(b), deepest, k+sum/len(d), k+most)
	}
}

func BenchmarkExtractOne(b *testing.B) {
	f, _ := Encode(both, fixture(b, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both))
	for b.Loop() {
		d, _ := Open(bytes.NewReader(f))
		d.RGBA(5, 1)
	}
}

func readFile(t testing.TB, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func savePNG(t testing.TB, path string, w, h int, pix []byte) {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, &image.NRGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
