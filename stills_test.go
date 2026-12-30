package pair

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math/rand"
	"testing"
)

// TestStills checks that files without clips stay as they are, to the byte. If the
// encoder gets better at them, put the new sums here.
func TestStills(t *testing.T) {
	r := rand.New(rand.NewSource(61))
	var many, sizes []Image
	first := synth(r, 90, 60, 3000)
	for i := range 60 { // more than the encoder keeps as possible parents
		p := bytes.Clone(first)
		for k := range 40 {
			p[(i*977+k*4)%len(p)] ^= byte(i)
		}
		many = append(many, Image{Name: fmt.Sprint(i), W: 90, H: 60, Pix: [][]byte{p}})
	}
	for i := range 9 {
		w, h := 30+i*7%5, 40-i*3%7
		sizes = append(sizes, Image{Name: fmt.Sprintf("demo@%d", i), W: w, H: h, Pix: [][]byte{synth(r, w, h, 40), synth(r, w, h, 7)}})
	}
	dialog := fixture(t, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both)
	for _, c := range []struct {
		name   string
		modes  []string
		images []Image
		depth  int
		want   string
	}{
		{"dialog", both, dialog, DefaultDepth, "25382 f25da8c2ed18fb"},
		{"dialog, all alone", both, dialog, 0, "90907 4561315ab5425f"},
		{"dialog, one after the other", both, dialog, 100, "25382 f25da8c2ed18fb"},
		{"photo", both, fixture(t, "photo", []string{"hero"}, both), DefaultDepth, "93205 c0627fd46c6176"},
		{"many colours", both[:1], many, DefaultDepth, "9360 69b992a2a40de20"},
		{"many sizes", both, sizes, DefaultDepth, "11784 14231c746cbae4"},
	} {
		b, err := EncodeSpace(DisplayP3(), c.modes, c.images, c.depth)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%d %x", len(b), sha256.Sum256(b))[:20]; got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if c.depth == 0 {
			c.depth = -1 // which an Encoder calls it
		}
		again, err := Encoder{Space: DisplayP3(), Depth: c.depth}.Encode(c.modes, loading(c.images))
		if err != nil || !bytes.Equal(again, b) {
			t.Errorf("%s: pictures that are loaded give another file (%v)", c.name, err)
		}
	}
}
