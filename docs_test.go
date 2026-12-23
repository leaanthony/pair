package pair

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/leaanthony/pair/internal/speccheck"
)

// checkSpec decodes b with the decoder written from the specification.
func checkSpec(t *testing.T, b []byte, want []Image) {
	t.Helper()
	_, got, err := speccheck.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("%d images, want %d", len(got), len(want))
	}
	for i, im := range want {
		g := got[i]
		if g.Name != im.Name || g.W != im.W || g.H != im.H {
			t.Fatalf("image %d: wrong name or size", i)
		}
		for m := range im.Pix {
			if !bytes.Equal(g.Pix[m], im.Pix[m]) {
				t.Fatalf("image %d mode %d differs", i, m)
			}
		}
	}
}

// TestSpecification runs the independent decoder on real files of both kinds.
func TestSpecification(t *testing.T) {
	t.Run("indexed", func(t *testing.T) {
		t.Parallel()
		d := fixture(t, "dialog", []string{"0", "1", "2", "3", "4", "5"}, both)
		b, err := Encode(both, d)
		if err != nil {
			t.Fatal(err)
		}
		checkSpec(t, b, d)
	})
	t.Run("direct", func(t *testing.T) {
		t.Parallel()
		d := fixture(t, "photo", []string{"hero"}, both)
		b, err := Encode(both, d)
		if err != nil {
			t.Fatal(err)
		}
		if !inspect(t, b).Direct {
			t.Fatal("expected a direct file")
		}
		checkSpec(t, b, d)
	})
}

// TestSpecExample checks that the example in the specification is what the
// encoder produces, and that both decoders read it.
func TestSpecExample(t *testing.T) {
	page, err := os.ReadFile("docs/specification.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(page), "## Worked example")
	_, rest, _ = strings.Cut(rest, "```text\n")
	dump, _, _ := strings.Cut(rest, "```")
	want, err := hex.DecodeString(strings.Join(strings.Fields(dump), ""))
	if err != nil || len(want) == 0 {
		t.Fatalf("no example found: %v", err)
	}
	const W, K = "\xff\xff\xff\xff", "\x00\x00\x00\xff"
	images := []Image{
		{Name: "a", W: 4, H: 2, Pix: [][]byte{[]byte(W + W + K + W + W + W + W + W), []byte(K + K + W + K + K + K + K + K)}},
		{Name: "b", W: 4, H: 2, Pix: [][]byte{[]byte(W + W + K + W + W + K + W + W), []byte(K + K + W + K + K + W + K + K)}},
	}
	if got := roundTrip(t, both, images); !bytes.Equal(got, want) {
		t.Errorf("the encoder gives\n% x\nbut the specification shows\n% x", got, want)
	}
	checkSpec(t, want, images)
}

// TestDemoFiles checks that the site publishes the current decoder and file.
func TestDemoFiles(t *testing.T) {
	for _, n := range []string{"pair.js", "dialogs.pair"} {
		a, err := os.ReadFile("web/" + n)
		if err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile("static/demo/" + n); err != nil || !bytes.Equal(a, b) {
			t.Errorf("static/demo/%s is out of date; copy it from web/", n)
		}
	}
}

// The landing page requests both modes by name and crops them together.
func TestLandscapeDemo(t *testing.T) {
	b, err := os.ReadFile("static/home/landscapes.pair")
	if err != nil {
		t.Fatal(err)
	}
	file, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(file.Modes, []string{"light", "dark"}) {
		t.Fatalf("unexpected modes %q", file.Modes)
	}
	for _, name := range []string{"alpine", "coast", "desert"} {
		i := file.Find(name)
		if i < 0 {
			t.Fatalf("missing landscape %q", name)
		}
		if w, h := file.Size(i); w != 800 || h != 310 {
			t.Fatalf("%s: got %dx%d", name, w, h)
		}
		light, err := file.RGBA(i, 0)
		if err != nil {
			t.Fatal(err)
		}
		dark, err := file.RGBA(i, 1)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(light, dark) {
			t.Errorf("%s: identical light and dark modes", name)
		}
	}
}

// The homepage decodes one PAIR file but quotes the sizes of separate PNGs.
func TestDialogComparison(t *testing.T) {
	page, err := os.ReadFile("static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("static/demo/dialogs.pair")
	if err != nil {
		t.Fatal(err)
	}
	file, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		for m, mode := range both {
			path := fmt.Sprintf("testdata/dialog/%d.%s.png", i, mode)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			label := fmt.Sprintf(`data-%s="%d"`, mode, info.Size())
			if !bytes.Contains(page, []byte(label)) {
				t.Errorf("homepage is missing the size of %s (%d bytes)", path, info.Size())
			}
			_, _, pixels := loadPNG(t, path)
			if !bytes.Equal(rgba(t, file, i, m), pixels) {
				t.Errorf("dialog %d in %s mode differs from %s", i, mode, path)
			}
		}
	}
}
