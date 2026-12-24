package main

import (
	"bytes"
	"errors"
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

// TestUnpackDamaged checks that the images before a damaged one are written, and
// nothing after it.
func TestUnpackDamaged(t *testing.T) {
	names := []string{"a", "b", "c", "d"}
	var images []pair.Image
	for i := range names {
		pix := []byte{byte(i), 2, 3, 255, 4, 5, byte(60 * i), 255}
		images = append(images, pair.Image{Name: names[i], W: 2, H: 1, Pix: [][]byte{pix}})
	}
	b, err := pair.EncodeDepth([]string{"light"}, images, 0)
	if err != nil {
		t.Fatal(err)
	}
	f, err := pair.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	info := f.Info()
	at := info.Header + info.TableBytes
	for damaged, frame := range info.Frames {
		if frame.DataBytes == 0 {
			t.Fatal("this image has no data to damage")
		}
		bad := bytes.Clone(b)
		bad[at] ^= 1
		at += frame.DataBytes
		dir := t.TempDir()
		path, out := filepath.Join(dir, "x.pair"), filepath.Join(dir, "out")
		if err := os.WriteFile(path, bad, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := unpack([]string{"-d", out, path}); !errors.Is(err, pair.ErrChecksum) {
			t.Fatalf("got %v, want %v", err, pair.ErrChecksum)
		}
		for i, name := range names {
			_, _, pix, _, _, err := read(filepath.Join(out, name+".light.png"))
			if i >= damaged {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("image %d is damaged, but %q was written: %v", damaged, name, err)
				}
			} else if err != nil || !bytes.Equal(pix, images[i].Pix[0]) {
				t.Fatalf("image %q is wrong: %v", name, err)
			}
		}
	}
}

// TestUnpackSameName checks that if two images want the same file, the first one
// gets it, although the second one is quicker to write.
func TestUnpackSameName(t *testing.T) {
	big := make([]byte, 700*500*4)
	for i := range big {
		big[i] = byte(i * i >> 9)
	}
	images := []pair.Image{
		{Name: "a", W: 700, H: 500, Pix: [][]byte{big}},
		{Name: "a", W: 1, H: 1, Pix: [][]byte{{1, 2, 3, 255}}},
	}
	b, err := pair.EncodeDepth([]string{"light"}, images, 0)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "x.pair")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		out := filepath.Join(dir, strings.Repeat("o", i+1))
		if err := unpack([]string{"-d", out, path}); !errors.Is(err, os.ErrExist) {
			t.Fatalf("got %v, want %v", err, os.ErrExist)
		}
		if _, _, pix, _, _, err := read(filepath.Join(out, "a.light.png")); err != nil || !bytes.Equal(pix, big) {
			t.Fatalf("the file does not have the first image: %v", err)
		}
	}
}

// TestJS checks that the command writes the current decoder and its types, and
// replaces older copies.
func TestJS(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "public", "js")
	for range 2 {
		if err := js([]string{"-d", dir}); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"pair.min.js", "pair.min.d.ts"} {
			want, err := os.ReadFile("../../web/" + name)
			if err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(dir, name)
			if got, err := os.ReadFile(out); err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s is not the one in the project: %v", name, err)
			}
			// The second run must replace this whole file, although it is longer.
			if err := os.WriteFile(out, append(want, "old"...), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := js([]string{dir}); err == nil {
		t.Error("a folder without -d was ignored")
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
		_, _, pix, space, _, err := read(filepath.Join(out, "a.default.png"))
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
		w, h, got, space, _, err := read(path)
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
			if _, _, _, _, _, err := read(name); err != nil {
				b.Fatal(err)
			}
		}
	}
}
