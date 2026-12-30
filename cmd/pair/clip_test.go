package main

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/leaanthony/pair"
)

// scene draws picture n in a mode: something moves along a text.
func scene(n, mode int) []byte {
	pix := make([]byte, 40*30*4)
	for i := range len(pix) / 4 {
		c := byte(240 - 200*mode)
		if x, y := i%40, i/40; x > n && x < n+5 && y > 9 && y < 15 {
			c = 128
		} else if y%6 > 3 && (x*7+y)%5 > 2 {
			c = byte(20 + 200*mode)
		}
		copy(pix[i*4:], []byte{c, c, c / 2, 255})
	}
	return pix
}

// draw writes PNGs. Each name in the list stands for the scene of the number after "=".
func draw(t *testing.T, dir string, modes []string, names ...string) (files []string, pix map[string][]byte) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pix = map[string][]byte{}
	for _, s := range names {
		name, no, _ := strings.Cut(s, "=")
		n := 0
		fmt.Sscan(no, &n)
		for m, mode := range modes {
			full, p := name, scene(n, m)
			if mode != "" {
				full += "." + mode
			}
			path := filepath.Join(dir, full+".png")
			o, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := writePNG(o, &image.NRGBA{Pix: p, Stride: 160, Rect: image.Rect(0, 0, 40, 30)}, nil); err != nil {
				t.Fatal(err)
			}
			o.Close()
			files, pix[full] = append(files, path), p
		}
	}
	return files, pix
}

func open(t *testing.T, path string) ([]byte, *pair.File) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := pair.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	return b, f
}

// TestPackClip packs clips from files in any order. Their images are put together, and
// those that show nothing new are left out.
func TestPackClip(t *testing.T) {
	both := []string{"light", "dark"}
	for _, c := range []struct {
		why   string
		modes []string
		names []string // =N is the number of the scene
		want  []string
	}{
		{"in any order", both,
			[]string{"a=30", "demo@0200=2", "b=31", "demo@0300-0450x2=3", "demo=0", "c=32", "demo@0100=1"},
			[]string{"a=30", "b=31", "demo=0", "demo@0100=1", "demo@0200=2", "demo@0300-0450x2=3", "c=32"}},
		{"nothing new in the middle", both,
			[]string{"demo=0", "demo@0100=1", "demo@0200=1", "demo@0300=1", "demo@0400-0500=3"},
			[]string{"demo=0", "demo@0100=1", "demo@0400-0500=3"}},
		{"nothing new at the end", []string{""},
			[]string{"de-mo=0", "de-mo@0100=1", "de-mo@0200=4", "de-mo@0300=4", "de-mo@0400-0500x3=4"},
			[]string{"de-mo=0", "de-mo@0100=1", "de-mo@0200-0500x3=4"}},
		{"nothing new after the first", both,
			[]string{"demo=0", "demo@1=0", "demo@3=5", "demo@4-9=5"},
			[]string{"demo=0", "demo@3-9=5"}},
		{"nothing new at all", both,
			[]string{"demo=0", "demo@0100=0", "demo@0200-0300=0", "a=0", "a@1-2=1"},
			[]string{"demo=0", "a=0", "a@1-2=1"}},
		{"the same start in two clips", both,
			[]string{"x=1", "x@5-7=2", "y=2", "y@5-7=3"},
			[]string{"x=1", "x@5-7=2", "y=2", "y@5-7=3"}},
		{"no clip, as it has no end", both,
			[]string{"demo=0", "demo@0200=1", "demo@0100=1"},
			[]string{"demo=0", "demo@0200=1", "demo@0100=1"}},
	} {
		dir := t.TempDir()
		files, _ := draw(t, dir, c.modes, c.names...)
		out := filepath.Join(dir, "x.pair")
		if err := pack(append([]string{"-o", out}, files...)); err != nil {
			t.Errorf("%s: %v", c.why, err)
			continue
		}
		b, f := open(t, out)
		var names []string
		for i, s := range c.want {
			name, no, _ := strings.Cut(s, "=")
			names = append(names, name)
			n := 0
			fmt.Sscan(no, &n)
			for m := range f.Modes {
				if got, err := f.RGBA(i, m); err != nil || !bytes.Equal(got, scene(n, m)) {
					t.Errorf("%s: %q has other pixels (%v)", c.why, name, err)
				}
			}
		}
		if !slices.Equal(f.Images, names) {
			t.Errorf("%s: got %q, want %q", c.why, f.Images, names)
		}
		// What unpack writes gives the same file again.
		again := filepath.Join(dir, "again")
		if err := unpack([]string{"-d", again, out}); err != nil {
			t.Fatal(err)
		}
		files = nil
		for _, n := range names {
			for _, m := range f.Modes {
				files = append(files, filepath.Join(again, n+"."+m+".png"))
			}
		}
		if err := pack(append([]string{"-o", out}, files...)); err != nil {
			t.Fatal(err)
		}
		if b2, _ := open(t, out); !bytes.Equal(b, b2) {
			t.Errorf("%s: unpack and pack give another file", c.why)
		}
		if err := info([]string{out}); err != nil {
			t.Error(err)
		}
	}
}

// TestPackEvery makes a clip of images that have any names.
func TestPackEvery(t *testing.T) {
	dir := t.TempDir()
	files, _ := draw(t, dir, []string{"light", "dark"}, "0001=1", "0002=2", "0003=2", "0004=4")
	for _, c := range []struct {
		args []string
		want pair.Clip
	}{
		{[]string{"-every", "100ms"}, pair.Clip{Name: "typing", Frames: []int{0, 1, 2}, Starts: []int{0, 100, 300}, End: 400}},
		{[]string{"-every", "16.667ms", "-name", "demo", "-plays", "1"}, pair.Clip{Name: "demo", Frames: []int{0, 1, 2}, Starts: []int{0, 17, 50}, End: 67, Plays: 1}},
		{[]string{"-every", "0.4ms"}, pair.Clip{}},
		{[]string{"-every", "-1s"}, pair.Clip{}},
		{[]string{"-every", "1s", "-plays", "-1"}, pair.Clip{}},
		{[]string{"-every", "1s", "-name", "demo@7"}, pair.Clip{}},
		{[]string{"-name", "demo"}, pair.Clip{}},
		{[]string{"-plays", "2"}, pair.Clip{}},
	} {
		out := filepath.Join(dir, "typing.pair")
		os.Remove(out)
		err := pack(slices.Concat([]string{"-o", out}, c.args, files))
		if c.want.Name == "" {
			if err == nil {
				t.Errorf("%q was accepted", c.args)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, f := open(t, out); !reflect.DeepEqual(f.Clips(), []pair.Clip{c.want}) {
			t.Errorf("%q: got %+v, want %+v", c.args, f.Clips(), c.want)
		}
	}
}

// TestUnpackClip takes single images out of a clip, and stops at damage.
func TestUnpackClip(t *testing.T) {
	dir := t.TempDir()
	var names []string
	for i := range 20 {
		names = append(names, fmt.Sprintf("demo@%02d=%d", i, i))
	}
	names[0], names[19] = "demo=0", "demo@19-20=19"
	files, pix := draw(t, dir, []string{"light", "dark"}, names...)
	file := filepath.Join(dir, "x.pair")
	if err := pack(append([]string{"-o", file}, files...)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"demo", "demo@07", "demo@19-20"} {
		out := filepath.Join(dir, "one of "+name)
		if err := unpack([]string{"-d", out, "-image", name, file}); err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{"light", "dark"} {
			if _, _, got, _, _, err := read(filepath.Join(out, name+"."+mode+".png")); err != nil || !bytes.Equal(got, pix[name+"."+mode]) {
				t.Errorf("%s is wrong in %s (%v)", name, mode, err)
			}
		}
		if n, _ := os.ReadDir(out); len(n) != 2 {
			t.Errorf("%d files for %s", len(n), name)
		}
	}
	b, _ := open(t, file)
	b[len(b)-1] ^= 1
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "damaged")
	if err := unpack([]string{"-d", out, file}); err != pair.ErrChecksum {
		t.Errorf("a damaged file gives %v", err)
	}
	if n, _ := os.ReadDir(out); len(n) != 38 {
		t.Errorf("%d files before the damage, want 38", len(n))
	}
}

func TestDescribeClip(t *testing.T) {
	c := pair.Clip{Name: "a\x1b", Frames: []int{0, 2, 1}, Starts: []int{0, 100, 200}, End: 1500}
	sizes := []int{90000, 12000, 8002}
	for plays, want := range []string{"for ever", "once", "2 times"} {
		c.Plays = plays
		if got := describeClip(c, sizes); got != `clip "a\x1b": 3 images in 1.5s, plays `+want+`, 110002 bytes` {
			t.Error(got)
		}
	}
	if got := unsuited(c, sizes); !strings.Contains(got, `"a\x1b" takes 10001 bytes`) {
		t.Errorf("no warning: %q", got)
	}
	sizes[1] -= 2
	if got := unsuited(c, sizes); got != "" {
		t.Error(got)
	}
}
