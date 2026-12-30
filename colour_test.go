package pair

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/leaanthony/pair/internal/speccheck"
)

// wideSpace is like Adobe RGB, with a gamma of 2.2, and has one odd curve if
// asked, so both forms of the header field are used.
func wideSpace(odd bool) *ColourSpace {
	s := newSpace(matrix3{.60974, .20528, .14919, .31111, .62567, .06322, .01947, .06087, .74457})
	for c := range s.curve {
		for i := range s.curve[c] {
			g := 2.2
			if odd && c == 1 {
				g = 2
			}
			s.curve[c][i] = uint16(math.Round(math.Pow(float64(i)/255, g) * 65535))
		}
	}
	return s
}

// rows makes an image whose rows are the given colours.
func rows(name string, colours ...[3]byte) Image {
	var p []byte
	for _, c := range colours {
		p = append(p, bytes.Repeat([]byte{c[0], c[1], c[2], 255}, 8)...)
	}
	return Image{Name: name, W: 8, H: len(colours), Pix: [][]byte{p}}
}

func offBy(a, b []byte) int {
	worst := 0
	for i := range a {
		worst = max(worst, int(a[i])-int(b[i]), int(b[i])-int(a[i]))
	}
	return worst
}

func TestColourSpaceInFile(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	for name, s := range map[string]*ColourSpace{"p3": DisplayP3(), "custom": wideSpace(false), "three curves": wideSpace(true)} {
		images := []Image{}
		for _, n := range []string{"a", "b"} {
			images = append(images, Image{Name: n, W: 60, H: 40, Pix: [][]byte{synth(r, 60, 40, 200), synth(r, 60, 40, 200)}})
		}
		b, err := EncodeSpace(s, both, images, DefaultDepth)
		if err != nil {
			t.Fatal(err)
		}
		f, err := Decode(b)
		if err != nil {
			t.Fatal(err)
		}
		if f.Space == nil || *f.Space != *s {
			t.Fatalf("%s: the space changed", name)
		}
		plain, _ := Encode(both, images)
		t.Logf("%s: %d bytes more", name, len(b)-len(plain))
		checkSpec(t, b, images)
		_, spec, _ := speccheck.Decode(b)
		for i, im := range images {
			for m := range both {
				got := rgba(t, f, i, m)
				if !bytes.Equal(got, im.Pix[m]) {
					t.Fatalf("%s: stored pixels changed", name)
				}
				f.Space.ToSRGB(got)
				if d := offBy(got, spec[i].SRGB[m]); d > 1 {
					t.Fatalf("%s: conversion differs from the specification by %d", name, d)
				}
			}
		}
		// Every shortened or unknown form of the field must be refused.
		h := header{space: s}
		field := h.space.marshal(nil)
		for n := range field {
			if r := (&reader{b: field[:n]}); r.space() != nil && !r.bad {
				t.Fatalf("%s: a field of %d bytes was accepted", name, n)
			}
		}
	}
	for _, bad := range [][]byte{{0}, {3}, {2, 0}, {2, 2}, {2, 4}} {
		r := &reader{b: append(bad, make([]byte, 2000)...)}
		if r.space(); !r.bad {
			t.Errorf("field % x was accepted", bad)
		}
	}
}

func TestICC(t *testing.T) {
	var none *ColourSpace
	for _, s := range []*ColourSpace{none, DisplayP3(), wideSpace(false), wideSpace(true)} {
		icc := s.ICC()
		got, err := ParseICC(icc)
		if err != nil || (got == nil) != (s == nil) || s != nil && *got != *s {
			t.Fatalf("%v came back as %v, %v", s, got, err)
		}
		for n := 0; n < len(icc)-4; n++ { // the last bytes may be padding
			if _, err := ParseICC(icc[:n]); err == nil {
				t.Fatalf("a profile cut to %d of %d bytes was accepted", n, len(icc))
			}
		}
		r := rand.New(rand.NewSource(12))
		for range 3000 { // damage must not crash the reader
			b := bytes.Clone(icc)
			for range 1 + r.Intn(4) {
				b[r.Intn(min(len(b), 600))] = byte(r.Intn(256))
			}
			ParseICC(b)
		}
	}
	// Each kind of curve, checked at points worked out by hand.
	para := func(kind int, v ...float64) []byte {
		b := binary.BigEndian.AppendUint16([]byte("para\x00\x00\x00\x00"), uint16(kind))
		b = append(b, 0, 0)
		for _, x := range v {
			b = binary.BigEndian.AppendUint32(b, uint32(int32(math.Round(x*65536))))
		}
		return b
	}
	for _, c := range []struct {
		tag  []byte
		x, y float64
	}{
		{para(0, 2), .5, .25},
		{para(1, 2, 2, -1), .75, .25},
		{para(1, 2, 2, -1), .25, 0},
		{para(2, 2, 2, -1, .125), .75, .375},
		{para(2, 2, 2, -1, .125), .25, .125},
		{para(3, 2.4, 1/1.055, .055/1.055, 1/12.92, .04045), .5, .21404},
		{para(3, 2.4, 1/1.055, .055/1.055, 1/12.92, .04045), .02, .001548},
		{para(4, 2, 1, 0, .5, .25, .125, .0625), .5, .375},
		{para(4, 2, 1, 0, .5, .25, .125, .0625), .125, .125},
		{[]byte("curv\x00\x00\x00\x00\x00\x00\x00\x00"), .3, .3},
		{[]byte("curv\x00\x00\x00\x00\x00\x00\x00\x01\x02\x00"), .5, .25},
		{[]byte("curv\x00\x00\x00\x00\x00\x00\x00\x03\x00\x00\x40\x00\xff\xff"), .25, .125},
	} {
		f := iccCurve(c.tag)
		if f == nil || math.Abs(f(c.x)-c.y) > 1e-4 {
			t.Errorf("curve % x is wrong at %v", c.tag, c.x)
		}
	}
}

func TestMatchSpaces(t *testing.T) {
	p3 := DisplayP3()
	soft := rows("soft", [3]byte{0, 0, 0}, [3]byte{90, 110, 160}, [3]byte{200, 190, 180}, [3]byte{255, 255, 255})
	vivid := rows("vivid", [3]byte{255, 255, 255}, [3]byte{0, 255, 0})
	// A smooth ramp has neighbours that become equal when rounded again.
	var ramp []byte
	for i := range 256 {
		ramp = append(ramp, 128, byte(i), 128, 255)
	}
	close := Image{Name: "close", W: 256, H: 1, Pix: [][]byte{ramp}}
	hidden := rows("hidden", [3]byte{255, 255, 255}, [3]byte{0, 255, 0})
	for i := hidden.W * 4; i < len(hidden.Pix[0]); i += 4 {
		hidden.Pix[0][i+3] = 0
	}
	for _, c := range []struct {
		name      string
		images    []Image
		spaces    []*ColourSpace
		policy    Policy
		want      *ColourSpace
		converted bool
		lossy     bool
	}{
		{"no profiles", []Image{soft, vivid}, []*ColourSpace{nil, nil}, Auto, nil, false, false},
		{"colours that fit", []Image{soft}, []*ColourSpace{p3}, Auto, nil, true, false},
		{"colours that do not fit", []Image{soft, vivid}, []*ColourSpace{p3, p3}, Auto, p3, false, true},
		{"transparent colours do not count", []Image{hidden}, []*ColourSpace{p3}, Auto, nil, true, false},
		{"forced", []Image{vivid}, []*ColourSpace{p3}, ForceSRGB, nil, true, true},
		{"kept", []Image{soft}, []*ColourSpace{p3}, KeepProfile, p3, false, false},
		{"mixed, fits", []Image{soft, vivid}, []*ColourSpace{p3, nil}, Auto, nil, true, false},
		{"mixed, does not fit", []Image{soft, vivid}, []*ColourSpace{nil, p3}, Auto, p3, true, true},
		{"mixed, kept", []Image{soft, vivid}, []*ColourSpace{wideSpace(false), p3}, KeepProfile, p3, true, true},
	} {
		images := append([]Image(nil), c.images...)
		later := loading(images)
		var spaces [][]*ColourSpace
		var before [][]byte
		for i := range images {
			spaces = append(spaces, []*ColourSpace{c.spaces[i]})
			before = append(before, bytes.Clone(images[i].Pix[0]))
		}
		m, err := MatchSpaces(images, spaces, c.policy)
		if err != nil {
			t.Fatal(err)
		}
		if m.Space.String() != c.want.String() || m.Converted != c.converted || (m.Clipped+m.Merged > 0) != c.lossy {
			t.Errorf("%s: got %v, %+v", c.name, m.Space, m)
		}
		for i := range images {
			if !bytes.Equal(before[i], c.images[i].Pix[0]) {
				t.Errorf("%s: the caller's pixels were changed", c.name)
			}
			if !c.converted && !bytes.Equal(before[i], images[i].Pix[0]) {
				t.Errorf("%s: pixels changed", c.name)
			}
		}
		// The same for images that are read when they are needed.
		if again, err := MatchSpaces(later, spaces, c.policy); err != nil || again.Space.String() != m.Space.String() || again.Converted != m.Converted || again.Clipped != m.Clipped || again.Merged != m.Merged {
			t.Errorf("%s: got %+v and %v when loaded, want %+v", c.name, again, err, m)
		}
		var wg sync.WaitGroup
		for i := range images {
			for range 4 {
				wg.Go(func() {
					if p, err := later[i].Load(0); err != nil || !bytes.Equal(p, images[i].Pix[0]) {
						t.Errorf("%s: image %d is another one when loaded (%v)", c.name, i, err)
					}
				})
			}
		}
		wg.Wait()
	}
	// Colours can be lost by merging alone.
	from := wideSpace(false)
	m, err := MatchSpaces([]Image{close}, [][]*ColourSpace{{from}}, ForceSRGB)
	if err != nil || m.Merged == 0 {
		t.Errorf("merged colours were not noticed: %+v, %v", m, err)
	}
	if _, err := MatchSpaces([]Image{soft}, nil, Auto); err == nil {
		t.Error("missing spaces were accepted")
	}
	broken := Image{Name: "broken", W: 1, H: 1, Load: func(int) ([]byte, error) { return nil, io.ErrUnexpectedEOF }}
	if _, err := MatchSpaces([]Image{broken}, [][]*ColourSpace{{p3}}, Auto); err != io.ErrUnexpectedEOF {
		t.Errorf("an image that cannot be read gives %v", err)
	}
	// An image that is read later does not say how many modes it has.
	few := loading([]Image{soft})
	if _, err := MatchSpaces(few, [][]*ColourSpace{{p3}}, ForceSRGB); err != nil {
		t.Fatal(err)
	}
	if _, err := Encode(both, few); err == nil {
		t.Error("a missing space was accepted")
	}
}

func TestPNGSpace(t *testing.T) {
	chunk := func(kind, data string) string {
		return string(binary.BigEndian.AppendUint32(nil, uint32(len(data)))) + kind + data + "\x00\x00\x00\x00"
	}
	num := func(v ...uint32) string {
		var b []byte
		for _, x := range v {
			b = binary.BigEndian.AppendUint32(b, x)
		}
		return string(b)
	}
	standard := num(31270, 32900, 64000, 33000, 30000, 60000, 15000, 6000)
	for _, c := range []struct {
		name, chunks, want string
		bad                bool
	}{
		{"nothing", "", "sRGB", false},
		{"cICP sRGB", chunk("cICP", "\x01\x0d\x00\x01"), "sRGB", false},
		{"cICP P3", chunk("cICP", "\x0c\x0d\x00\x01"), "Display P3", false},
		{"cICP HDR", chunk("cICP", "\x09\x10\x00\x01"), "sRGB", true},
		{"cICP before iCCP", chunk("iCCP", "bad") + chunk("cICP", "\x0c\x0d\x00\x01"), "Display P3", false},
		{"damaged iCCP", chunk("iCCP", "x\x00\x00nonsense"), "sRGB", true},
		{"sRGB tag", chunk("sRGB", "\x00") + chunk("gAMA", num(100000)), "sRGB", false},
		{"usual gamma", chunk("gAMA", num(45455)) + chunk("cHRM", standard), "sRGB", false},
		{"other gamma", chunk("gAMA", num(100000)), "sRGB", true},
		{"other primaries", chunk("cHRM", num(31270, 32900, 68000, 32000, 26500, 69000, 15000, 6000)), "sRGB", true},
		{"after the pixels", chunk("IDAT", "") + chunk("cICP", "\x0c\x0d\x00\x01"), "sRGB", false},
	} {
		s, err := PNGSpace([]byte("\x89PNG\r\n\x1a\n" + c.chunks))
		if s.String() != c.want || errors.Is(err, ErrProfile) != c.bad {
			t.Errorf("%s: got %v, %v", c.name, s, err)
		}
	}
}

// TestColorSync compares profiles and conversions with those of macOS.
func TestColorSync(t *testing.T) {
	const dir = "/System/Library/ColorSync/Profiles/"
	srgb := dir + "sRGB Profile.icc"
	if _, err := os.Stat(srgb); err != nil {
		t.Skip("needs macOS")
	}
	if s, err := ParseICC(readFile(t, srgb)); s != nil || err != nil {
		t.Errorf("the sRGB profile gives %v, %v", s, err)
	}
	if s, err := ParseICC(readFile(t, dir+"Display P3.icc")); s.String() != "Display P3" || err != nil {
		t.Errorf("the Display P3 profile gives %v, %v", s, err)
	}
	if _, err := ParseICC(readFile(t, dir+"Generic CMYK Profile.icc")); !errors.Is(err, ErrProfile) {
		t.Errorf("a CMYK profile gives %v", err)
	}
	r := rand.New(rand.NewSource(13))
	pix := make([]byte, 64*64*4)
	for i := range pix {
		pix[i] = byte(r.Intn(256)) | byte(i&3/3*255)
	}
	tmp := t.TempDir()
	for i, s := range []*ColourSpace{DisplayP3(), wideSpace(false), wideSpace(true)} {
		in, out, icc := filepath.Join(tmp, "in.png"), filepath.Join(tmp, "out.png"), filepath.Join(tmp, "p.icc")
		savePNG(t, in, 64, 64, pix)
		os.WriteFile(icc, s.ICC(), 0o644)
		if b, err := exec.Command("sips", "--embedProfile", icc, "--matchTo", srgb, in, "--out", out).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		_, _, want := loadPNG(t, out)
		got := bytes.Clone(pix)
		s.ToSRGB(got)
		if d := offBy(got, want); d > 1 || bytes.Equal(got, pix) {
			t.Errorf("space %d differs from macOS by %d", i, d)
		}
	}
}
