package main

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leaanthony/pair"
)

// TestUnpackErrorIsQuoted checks that a name from a file cannot send control
// codes to the terminal when its output file already exists.
func TestUnpackErrorIsQuoted(t *testing.T) {
	im := pair.Image{Name: "a\x1b[31m\nb", W: 1, H: 1, Pix: [][]byte{{1, 2, 3, 255}}}
	b, err := pair.Encode([]string{"light"}, []pair.Image{im, im})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "x.pair")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	err = unpack([]string{"-d", filepath.Join(dir, "out"), path})
	if err == nil {
		t.Fatal("the second image replaced the first")
	}
	if s := err.Error(); strings.ContainsAny(s, "\x1b\n") || !strings.Contains(s, `a\x1b[31m\nb.light.png`) {
		t.Errorf("name is not quoted: %q", s)
	}
}

// TestPackProfiles packs PNGs that have a colour profile, with no options and
// with each -colour setting, and unpacks them again.
func TestPackProfiles(t *testing.T) {
	soft := []byte{0, 0, 0, 255, 90, 110, 160, 255, 255, 255, 255, 255}
	vivid := []byte{0, 255, 0, 255, 90, 110, 160, 255, 255, 255, 255, 255}
	for _, c := range []struct {
		name   string
		pix    []byte
		args   []string
		space  string
		stored bool // the original values are kept
	}{
		{"fits", soft, nil, "sRGB", false},
		{"does not fit", vivid, nil, "Display P3", true},
		{"forced", vivid, []string{"-colour", "srgb"}, "sRGB", false},
		{"kept", soft, []string{"-colour", "keep"}, "Display P3", true},
	} {
		dir := t.TempDir()
		var b bytes.Buffer
		if err := writePNG(&b, &image.NRGBA{Pix: c.pix, Stride: 12, Rect: image.Rect(0, 0, 3, 1)}, pair.DisplayP3()); err != nil {
			t.Fatal(err)
		}
		in, file, out := filepath.Join(dir, "a.png"), filepath.Join(dir, "a.pair"), filepath.Join(dir, "out")
		if err := os.WriteFile(in, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := pack(append(c.args, "-o", file, in)); err != nil {
			t.Fatal(err)
		}
		if err := unpack([]string{"-d", out, file}); err != nil {
			t.Fatal(err)
		}
		_, _, pix, space, err := load(filepath.Join(out, "a.default.png"))
		if err != nil {
			t.Fatal(err)
		}
		if space.String() != c.space || bytes.Equal(pix, c.pix) != c.stored {
			t.Errorf("%s: got %v, %v", c.name, space, pix)
		}
	}
	if err := pack([]string{"-colour", "other", "-o", "x", "y"}); err == nil {
		t.Error("an unknown -colour setting was accepted")
	}
}

func TestLoadPixels(t *testing.T) {
	for _, pixels := range [][]byte{
		{10, 20, 30, 255, 250, 245, 32, 255},
		{100, 22, 235, 19, 90, 120, 180, 0},
	} {
		path := filepath.Join(t.TempDir(), "pixels.png")
		var buf bytes.Buffer
		if err := writePNG(&buf, &image.NRGBA{Pix: pixels, Stride: 8, Rect: image.Rect(0, 0, 2, 1)}, pair.DisplayP3()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
		w, h, got, space, err := load(path)
		if err != nil {
			t.Fatal(err)
		}
		if w != 2 || h != 1 || !bytes.Equal(pixels, got) || space.String() != pair.DisplayP3().String() {
			t.Fatalf("loaded %dx%d, %v in %v", w, h, got, space)
		}
	}
}

func BenchmarkLoadDialog(b *testing.B) {
	names, err := filepath.Glob("../../testdata/dialog/*.png")
	if err != nil || len(names) != 12 {
		b.Fatalf("dialog fixtures: %d files, %v", len(names), err)
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, name := range names {
			if _, _, _, _, err := load(name); err != nil {
				b.Fatal(err)
			}
		}
	}
}
