package pair

import (
	"bytes"
	"maps"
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
			want := map[uint32]int32{}
			for y := 0; y+voteHeight <= p.h; y++ {
				for x := 0; x+voteWidth <= p.w; x++ {
					h, ok := voteHash(p, x, y)
					if !ok {
						continue
					}
					if _, dup := want[h]; dup {
						want[h] = -1
					} else {
						want[h] = int32(y*width + x)
					}
				}
			}
			for range 2 {
				if got := cache.index(p); !maps.Equal(got, want) {
					t.Fatalf("wrong source index for width %d, changed row %d", width, changed)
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
