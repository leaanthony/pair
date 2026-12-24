package pair

import (
	"bytes"
	"math/rand"
	"runtime"
	"slices"
	"testing"
)

// Compare the fast scan with an exhaustive scan, including non-flat windows
// immediately after a long flat run, duplicates, and changes of parent.
func TestVoteIndex(t *testing.T) {
	var cache voteCache
	r := rand.New(rand.NewSource(23))
	for _, width := range []int{7, 8, 9, 61, 129} {
		for changed := 0; changed < voteHeight; changed++ {
			p := newPlane(width, 12)
			for x := width / 2; x < width; x += 11 {
				p.pix[changed*width+x] = uint32(r.Intn(3) + 1)
			}
			copy(p.pix[width*6:], p.pix[:width*6])
			key := func(x, y int) (k [voteWidth * voteHeight]uint32, flat bool) {
				flat = true
				for i := range k {
					k[i] = p.pix[(y+i/voteWidth)*width+x+i%voteWidth]
					flat = flat && k[i] == k[0]
				}
				return
			}
			want := map[[voteWidth * voteHeight]uint32]int{}
			for y := 0; y+voteHeight <= p.h; y++ {
				for x := 0; x+voteWidth <= p.w; x++ {
					if k, flat := key(x, y); !flat {
						if _, dup := want[k]; dup {
							want[k] = -1
						} else {
							want[k] = y*width + x
						}
					}
				}
			}
			for range 2 {
				cache.use(p, newPlane(width, 12))
				if cache.seen.used != len(want) {
					t.Fatalf("width %d, changed row %d: %d different windows, want %d", width, changed, cache.seen.used, len(want))
				}
				for y := 0; y+voteHeight <= p.h; y++ {
					n := 0
					for _, w := range cache.from.scan(y) {
						k, flat := key(w.x, y)
						if flat || cache.seen.find(w.hash) != want[k] {
							t.Fatalf("wrong source index for width %d, changed row %d", width, changed)
						}
						n++
					}
					for x := 0; x+voteWidth <= p.w; x++ {
						if _, flat := key(x, y); !flat {
							n--
						}
					}
					if n != 0 {
						t.Fatal("missed a window")
					}
				}
			}
		}
	}
}

func TestCandidateScheduling(t *testing.T) {
	old := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(old)
	r := rand.New(rand.NewSource(42))
	var images []Image
	for i, name := range []string{"one", "two", "three"} {
		images = append(images, Image{Name: name, W: 64, H: 64, Pix: [][]byte{synth(r, 64, 64, 50+i)}})
	}
	want := roundTrip(t, both[:1], images)
	for _, n := range []int{2, 4} {
		runtime.GOMAXPROCS(n)
		if !bytes.Equal(want, roundTrip(t, both[:1], images)) {
			t.Errorf("encoding changed with GOMAXPROCS=%d", n)
		}
	}
}

// If the places in the encoder's hash tables were easy to predict, somebody
// could make a small picture that takes minutes to pack. Each of these sets
// wants only one place in a table with no seed.
func TestCrowding(t *testing.T) {
	defer func(old uint64) { hashSeed = old }(hashSeed)
	r := rand.New(rand.NewSource(44))
	const n = 40000
	for range 20 {
		hashSeed = r.Uint64() | 1
		var pairs numbering
		var seen places
		for i := range uint64(n) {
			pairs.find(i * 0xF1DE83E19937733D) // undoes a multiplier that is often used
			seen.add(i<<29, int(i))
		}
		if a, b := longestRun(pairs.slots), longestRun(seen.slots); a > n/20 || b > n/20 {
			t.Fatalf("seed %#x: %d and %d used slots in a row", hashSeed, a, b)
		}
	}
}

func longestRun[T uint32 | uint64](slots []T) int {
	longest, n := 0, 0
	for _, s := range slots {
		if n++; s == 0 {
			n = 0
		}
		longest = max(longest, n)
	}
	return longest
}

// Frames without patches share their parent's model, so nobody may change it
// while others still need it, whatever the order.
func TestSharedModels(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	base := newPlane(90, 70)
	for i := range base.pix {
		base.pix[i] = uint32(r.Intn(9))
	}
	type step struct {
		parent int
		patch  bool
	}
	steps := []step{{-1, true}, {0, false}, {1, true}, {0, true}, {1, false}, {4, true}, {1, true}, {0, true}, {3, true}, {4, true}}
	h := header{modes: []string{"m"}, colours: 9}
	var planes []*plane
	var models []*pixelModel
	table := [][]uint32{{1, 2, 3, 4, 5, 6, 7, 8, 9}}
	for i, s := range steps {
		p := newPlane(90, 70)
		rc := recipe{parent: s.parent}
		if s.parent < 0 {
			copy(p.pix, base.pix)
		} else {
			copy(p.pix, planes[s.parent].pix)
			rc.ops = append(rc.ops, op{code: opBase})
		}
		if s.patch {
			area := rect{0, 0, 90, 70}
			if s.parent >= 0 {
				area = rect{r.Intn(30), r.Intn(30), 40, 30}
				for y := range area.h {
					for x := range area.w {
						p.pix[(area.y+y)*90+area.x+x] = uint32(r.Intn(3) * r.Intn(5))
					}
				}
			}
			rc.ops = append(rc.ops, op{code: opPatch, r: area})
		}
		planes = append(planes, p)
		m, coded, _ := rc.encode(&h, planes, models, p, nil)
		models = append(models, m)
		h.images = append(h.images, string(rune('a'+i)))
		h.frames = append(h.frames, frame{w: 90, h: 70, parent: s.parent, ops: rc.ops, coded: coded})
	}
	c := newEncoder()
	codeTables(c, table, 9)
	h.coded = c.finish()
	b := h.marshal()
	check := func(f *File, i int) {
		t.Helper()
		if !bytes.Equal(rgba(t, f, i, 0), packedToBytes(expanded(planes[i].pix, table[0]))) {
			t.Fatalf("image %d is wrong", i)
		}
	}
	for range 50 {
		f, err := Decode(b)
		if err != nil {
			t.Fatal(err)
		}
		for i, m := range f.models {
			if m != nil && m.m != nil {
				t.Fatalf("frame %d still has a model", i)
			}
		}
		for i := range planes {
			check(f, i)
		}
		if f, err = Open(bytes.NewReader(b)); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			for _, i := range r.Perm(len(planes)) {
				check(f, i)
			}
			f.Release()
		}
	}
}

func expanded(src, table []uint32) []uint32 {
	out := make([]uint32, len(src))
	expand(out, src, table)
	return out
}

// Encoding stops work that cannot win, but the winner must not depend on how
// many processors there are or on what finishes first.
func TestSameFileEveryTime(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(0))
	r := rand.New(rand.NewSource(43))
	for _, depth := range []int{0, 4} {
		for _, colours := range []int{40, 2100, 3000, 9000} {
			var images []Image
			first := synth(r, 120, 90, colours)
			for i := range 5 {
				p := bytes.Clone(first)
				for k := range 4 * 120 * 9 * i {
					p[(k*7)%len(p)] ^= byte(k * i)
				}
				if i == 3 {
					p = synth(r, 120, 90, colours)
				}
				images = append(images, Image{Name: string(rune('a' + i)), W: 120, H: 90, Pix: [][]byte{p}})
			}
			var want []byte
			for _, procs := range []int{1, 2, 3, 8, 8, 8} {
				runtime.GOMAXPROCS(procs)
				got, err := EncodeDepth([]string{"m"}, images, depth)
				if err != nil {
					t.Fatal(err)
				}
				if want == nil {
					want = got
				}
				if !bytes.Equal(got, want) {
					t.Fatalf("depth %d, %d colours: encoding changed with %d processors", depth, colours, procs)
				}
			}
		}
	}
}

func TestReadAhead(t *testing.T) {
	b := readFile(t, "web/dialogs.pair")
	r := &countingReader{b, make([]bool, len(b))}
	f, err := Open(r)
	if err != nil {
		t.Fatal(err)
	}
	info := f.Info()
	if info.Header+info.TableBytes >= 4096 {
		t.Fatal("fixture must split the first frame across reads")
	}
	// Remove the prefix from the backing reader. The first read already
	// acquired it, including the whole palette and part of the first frame.
	r.b = bytes.Clone(b)
	clear(r.b[:4096])
	clear(r.read)
	pixels := rgba(t, f, 0, 0)
	if slices.Contains(r.read[:4096], true) {
		t.Fatal("read the initial prefix twice")
	}
	original := bytes.Clone(pixels)
	clear(pixels)
	if !bytes.Equal(original, rgba(t, f, 0, 0)) {
		t.Fatal("caller modified cached pixels")
	}
	// Bytes from the prefix are checked with the rest of the block.
	bad := bytes.Clone(b)
	bad[4095] ^= 1
	g, err := Open(bytes.NewReader(bad))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.RGBA(0, 0); err != ErrChecksum {
		t.Fatalf("corrupt prefix: got %v", err)
	}
}

func BenchmarkCachedRGBA(b *testing.B) {
	f, err := Decode(readFile(b, "web/dialogs.pair"))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := f.RGBA(0, 1); err != nil {
			b.Fatal(err)
		}
	}
}
