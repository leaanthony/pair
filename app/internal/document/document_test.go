package document

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/leaanthony/pair"
)

const repo = "../../../"

func picture(w, h int, c color.NRGBA) *Picture {
	p := &Picture{W: w, H: h}
	for range w * h {
		p.pix = append(p.pix, c.R, c.G, c.B, c.A)
	}
	return p
}

var (
	white = color.NRGBA{255, 255, 255, 255}
	black = color.NRGBA{0, 0, 0, 255}
)

func build(t *testing.T, files ...string) *Document {
	t.Helper()
	d := New()
	var in []Loaded
	for i, f := range files {
		in = append(in, Loaded{f, picture(8, 6, color.NRGBA{uint8(i * 20), 9, 9, 255})})
	}
	if err := d.Edit("Add", func(s *State) error { _, err := s.Import(in, 0); return err }); err != nil {
		t.Fatal(err)
	}
	return d
}

func edit(t *testing.T, d *Document, f func(*State) error) {
	t.Helper()
	if err := d.Edit("x", f); err != nil {
		t.Fatal(err)
	}
}

// same checks that two files hold the same images, names, modes and space.
func same(t *testing.T, got, want []byte) {
	t.Helper()
	a, err := pair.Decode(got)
	if err != nil {
		t.Fatal(err)
	}
	b, err := pair.Decode(want)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a.Images, b.Images) || !slices.Equal(a.Modes, b.Modes) || a.Space.String() != b.Space.String() {
		t.Fatalf("%v %v %v, want %v %v %v", a.Images, a.Modes, a.Space, b.Images, b.Modes, b.Space)
	}
	for i := range a.Images {
		for m := range a.Modes {
			x, _ := a.RGBA(i, m)
			y, _ := b.RGBA(i, m)
			if !bytes.Equal(x, y) {
				t.Fatalf("image %d mode %d differs", i, m)
			}
		}
	}
}

// A file opened and saved with no change holds what it did.
func TestOpenAndSave(t *testing.T) {
	src := filepath.Join(repo, "web/dialogs.pair")
	d, err := Open(src)
	if err != nil {
		t.Fatal(err)
	}
	if d.Dirty() || len(d.State().Problems()) != 0 {
		t.Fatalf("dirty %v, problems %v", d.Dirty(), d.State().Problems())
	}
	p, err := Pack(d.State(), nil)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out.pair")
	if err := Write(out, p.Bytes); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	want, _ := os.ReadFile(src)
	same(t, got, want)
	if int64(len(p.Bytes)) >= p.PNGs {
		t.Errorf("%d bytes, no smaller than %d of PNGs", len(p.Bytes), p.PNGs)
	}
}

// Values in a wide space keep their meaning and their exact numbers.
func TestDisplayP3(t *testing.T) {
	im := pair.Image{Name: "red", W: 2, H: 1, Pix: [][]byte{{255, 0, 0, 255, 10, 200, 30, 255}}}
	raw, err := pair.EncodeSpace(pair.DisplayP3(), []string{"light"}, []pair.Image{im}, 4)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "p3.pair")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Pack(d.State(), nil)
	if err != nil {
		t.Fatal(err)
	}
	same(t, p.Bytes, raw)

	pic := d.State().Images[0].Pics[0]
	before := bytes.Clone(pic.Pix())
	if bytes.Equal(pic.Show().Pix, before) {
		t.Error("shown as if it were sRGB")
	}
	if !bytes.Equal(pic.Pix(), before) {
		t.Error("showing it changed it")
	}
	// Out as a PNG and in again, it is the same colour.
	var b bytes.Buffer
	if err := pic.WritePNG(&b); err != nil {
		t.Fatal(err)
	}
	back, err := decode(b.Bytes(), new(atomic.Int64))
	if err != nil {
		t.Fatal(err)
	}
	if back.Space.String() != "Display P3" || !bytes.Equal(back.Pix(), before) {
		t.Errorf("came back in %v", back.Space)
	}
	// An sRGB picture put in the file does not have its numbers taken as P3.
	edit(t, d, func(s *State) error {
		_, err := s.Import([]Loaded{{"plain.light.png", picture(2, 1, color.NRGBA{255, 0, 0, 255})}}, 0)
		return err
	})
	if p, err = Pack(d.State(), nil); err != nil {
		t.Fatal(err)
	}
	f, _ := pair.Decode(p.Bytes)
	if px, _ := f.RGBA(1, 0); px[0] == 255 && px[1] == 0 {
		t.Errorf("sRGB red was stored as P3 red: %v", px[:4])
	}
}

func TestSplit(t *testing.T) {
	for _, c := range []struct{ path, name, mode string }{
		{"/a/login.dark.png", "login", "dark"}, {"login-Dark.png", "login", "dark"}, {"login_light.PNG", "login", "light"},
		{"login.png", "login", ""}, {"dark.png", "dark", ""}, {"spotlight.png", "spotlight", ""}, {"v1.2.sepia.png", "v1.2", "sepia"},
	} {
		if n, m := Split(c.path, []string{"sepia"}); n != c.name || m != c.mode {
			t.Errorf("%s: %q in %q", c.path, n, m)
		}
	}
	// One mode's name may end in another's.
	for _, modes := range [][]string{{"light", "high-contrast-light"}, {"high-contrast-light", "light"}} {
		if n, m := Split("login.high-contrast-light.png", modes); n != "login" || m != "high-contrast-light" {
			t.Errorf("of %v: %q in %q", modes, n, m)
		}
	}
}

// What goes wrong is said in words for people, and the error is still the one it was.
func TestTroubles(t *testing.T) {
	dir := t.TempDir()
	file := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	whole, err := Pack(build(t, "a.light.png", "a.dark.png").State(), nil)
	if err != nil {
		t.Fatal(err)
	}
	bent := bytes.Clone(whole.Bytes)
	bent[len(bent)-1] ^= 1
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	open := func(p string) error { _, err := Open(p); return err }
	load := func(p string) error {
		_, errs := Load([]string{p}, 0, nil)
		return errs[0]
	}
	for _, c := range []struct {
		got  error
		want string
		is   error
	}{
		{open(filepath.Join(dir, "none.pair")), "“none.pair” can't be opened: it is not there", fs.ErrNotExist},
		{open(file("text.pair", "some text")), "“text.pair” can't be opened: it is not a PAIR file, or it is damaged", pair.ErrFormat},
		{open(file("bent.pair", string(bent))), "“bent.pair” can't be opened: it is damaged", pair.ErrChecksum},
		{load(filepath.Join(dir, "none.png")), "“none.png” can't be read: it is not there", fs.ErrNotExist},
		{load(file("text.png", "some text")), "“text.png” is not a PNG image", nil},
		{Write(filepath.Join(dir, "nowhere", "new.pair"), nil), "“new.pair” can't be saved: it is not there", fs.ErrNotExist},
	} {
		if c.got == nil || c.got.Error() != c.want || c.is != nil && !errors.Is(c.got, c.is) {
			t.Errorf("%v, want %s", c.got, c.want)
		}
	}
	if err := Write(locked, nil); err == nil || strings.Contains(err.Error(), dir) {
		t.Errorf("in place of a folder: %v", err)
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return // nothing is locked there
	}
	if err := Write(filepath.Join(locked, "new.pair"), nil); err == nil || err.Error() != "“new.pair” can't be saved: you don't have permission" {
		t.Errorf("in a locked folder: %v", err)
	}
}

func TestImport(t *testing.T) {
	d := build(t, "b.dark.png", "a.dark.png", "a.light.png", "b.light.png")
	s := d.State()
	if !slices.Equal(s.Modes, []string{"light", "dark"}) || len(s.Images) != 2 || len(s.Problems()) != 0 {
		t.Fatalf("%v, %d images, %v", s.Modes, len(s.Images), s.Problems())
	}
	// Taken again: replaced where it was, and the old state still has the old one.
	again := picture(8, 6, white)
	var a Added
	edit(t, d, func(s *State) (err error) {
		a, err = s.Import([]Loaded{{"a.dark.png", again}, {"c.png", again}}, 0)
		return
	})
	if a.Replaced != 1 || a.Images != 1 || a.Pictures != 1 {
		t.Errorf("%+v", a)
	}
	id := s.Images[1].ID
	if d.State().Picture(id, 1) != again && d.State().Picture(s.Images[0].ID, 1) != again {
		t.Error("not replaced")
	}
	if s.Images[0].Pics[1] == again || s.Images[1].Pics[1] == again || len(s.Images) != 2 {
		t.Error("an edit changed a state given out before it")
	}
	if p := d.State().Problems(); len(p) != 1 || p[0].Mode != 1 || !strings.Contains(p[0].Text, "no dark picture") {
		t.Errorf("c has only light: %v", p)
	}
	if err := New().Edit("x", func(s *State) error {
		_, err := s.Import([]Loaded{{"x/a.png", again}, {"y/a.png", again}}, 0)
		return err
	}); err == nil {
		t.Error("two files for one place")
	}
}

func TestEditsAndUndo(t *testing.T) {
	d := build(t, "a.light.png", "b.light.png", "c.light.png")
	names := func() (out []string) {
		for _, im := range d.State().Images {
			out = append(out, im.Name)
		}
		return
	}
	id := func(n string) int {
		for _, im := range d.State().Images {
			if im.Name == n {
				return im.ID
			}
		}
		return 0
	}
	start := d.State()
	d.Saved(start, "x.pair")
	edit(t, d, func(s *State) error { return s.Move(id("a"), 2) })
	if got := names(); !slices.Equal(got, []string{"b", "c", "a"}) {
		t.Errorf("moved: %v", got)
	}
	edit(t, d, func(s *State) error { return s.Rename(s.Images[0].ID, " z ") })
	edit(t, d, func(s *State) error { return s.Remove(s.Images[1].ID) })
	if got := names(); !slices.Equal(got, []string{"z", "a"}) || !d.Dirty() {
		t.Errorf("then: %v", got)
	}
	if err := d.Edit("x", func(s *State) error { return s.Rename(s.Images[0].ID, "a") }); err == nil {
		t.Error("two images with one name")
	}
	edit(t, d, func(s *State) error { return s.Rename(s.Images[0].ID, "z") }) // no change, no step
	for range 3 {
		if _, ok := d.Undo(); !ok {
			t.Fatal("too few steps")
		}
	}
	if d.State() != start || d.Dirty() {
		t.Error("undone to what was saved, it is still dirty")
	}
	for range 3 {
		d.Redo()
	}
	if got := names(); !slices.Equal(got, []string{"z", "a"}) {
		t.Errorf("redone: %v", got)
	}
	if _, ok := d.Redo(); ok {
		t.Error("redid more than there was")
	}
}

func TestModes(t *testing.T) {
	d := build(t, "a.light.png", "a.dark.png")
	light, dark := d.State().Images[0].Pics[0], d.State().Images[0].Pics[1]
	edit(t, d, func(s *State) error { return s.AddMode("sepia") })
	if p := d.State().Problems(); len(p) != 1 || p[0].Mode != 2 {
		t.Fatalf("%v", p)
	}
	if _, err := Pack(d.State(), nil); err == nil {
		t.Error("packed with a picture missing")
	}
	edit(t, d, func(s *State) error { return s.Put(s.Images[0].ID, 2, light) })
	edit(t, d, func(s *State) error { return s.MoveMode(2, 0) })
	edit(t, d, func(s *State) error { return s.RenameMode(0, "warm") })
	s := d.State()
	if !slices.Equal(s.Modes, []string{"warm", "light", "dark"}) || s.Images[0].Pics[2] != dark {
		t.Errorf("%v", s.Modes)
	}
	if _, err := Pack(s, nil); err != nil {
		t.Error(err)
	}
	edit(t, d, func(s *State) error { return s.RemoveMode(0) })
	edit(t, d, func(s *State) error { return s.RemoveMode(0) })
	if err := d.Edit("x", func(s *State) error { return s.RemoveMode(0) }); err == nil {
		t.Error("removed the last mode")
	}
	if s := d.State(); len(s.Images[0].Pics) != 1 || s.Images[0].Pics[0] != dark {
		t.Error("the pictures did not follow their modes")
	}
	if err := d.Edit("x", func(s *State) error { return s.RenameMode(0, "  ") }); err == nil {
		t.Error("a mode with no name")
	}
}

func TestProblems(t *testing.T) {
	d := build(t, "a.light.png", "a.dark.png")
	edit(t, d, func(s *State) error { return s.Put(s.Images[0].ID, 1, picture(9, 6, black)) })
	if p := d.State().Problems(); len(p) != 1 || !strings.Contains(p[0].Text, "9 × 6 in dark, not 8 × 6") {
		t.Errorf("%v", p)
	}
	if p := New().State().Problems(); len(p) != 1 {
		t.Errorf("empty: %v", p)
	}
}

// Files come in the order that a file manager shows them in, an image's modes together.
func TestPNGs(t *testing.T) {
	dir := t.TempDir()
	want := []string{"a.png", "B.png", "login.dark.png", "login.light.png", "login 2.light.png",
		"step 2.light.png", "step 007.png", "step 10.dark.png", "step 10.light.png", "step 10b.png", "stop.PNG"}
	for _, name := range append([]string{"notes.txt", ".hidden.png"}, want...) {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := PNGs([]string{filepath.Join(dir, "step 10b.png"), dir})
	if err != nil {
		t.Fatal(err)
	}
	for i := range got {
		got[i] = filepath.Base(got[i])
	}
	if !slices.Equal(got, want) {
		t.Errorf("they come as\n%q, want\n%q", got, want)
	}
}

func TestRefusedPNGs(t *testing.T) {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewNRGBA64(image.Rect(0, 0, 2, 2)))
	if _, err := decode(b.Bytes(), new(atomic.Int64)); err == nil || !strings.Contains(err.Error(), "16-bit") {
		t.Errorf("16 bits: %v", err)
	}
	if _, err := decode([]byte("GIF89a"), new(atomic.Int64)); err == nil {
		t.Error("not a PNG")
	}
}

func TestExport(t *testing.T) {
	d := build(t, "a.light.png", "a.dark.png")
	dir := t.TempDir()
	if n, err := d.State().Export(dir); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	files, err := PNGs([]string{dir})
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	got, errs := Load([]string{filepath.Join(dir, "a.dark.png")}, 0, nil)
	if len(got) != 1 || !bytes.Equal(got[0].Picture.Pix(), d.State().Images[0].Pics[1].Pix()) {
		t.Errorf("it came back changed: %v", errs)
	}
	os.Remove(filepath.Join(dir, "a.light.png"))
	if n, err := d.State().Export(dir); n != 0 || err == nil {
		t.Errorf("over a file already there: %d, %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.light.png")); !errors.Is(err, os.ErrNotExist) {
		t.Error("wrote some of the files")
	}
	edit(t, d, func(s *State) error { s.Images[0].Name = "../a"; return nil })
	if _, err := d.State().Export(t.TempDir()); err == nil {
		t.Error("exported out of the folder")
	}
}

func TestWriteKeepsLinksAndModes(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	if err := os.WriteFile(real, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	if err := Write(link, []byte("new")); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Lstat(link)
	perm, _ := os.Stat(real)
	mode := perm.Mode().Perm() == 0o600 || runtime.GOOS == "windows" // it has no such modes
	if b, _ := os.ReadFile(real); string(b) != "new" || st.Mode()&os.ModeSymlink == 0 || !mode {
		t.Errorf("%q, link %v, mode %v", b, st.Mode(), perm.Mode())
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".pair-*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestWriteLeavesALockedFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("nothing is locked for root")
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	if err := os.WriteFile(locked, []byte("old"), 0o400); err != nil {
		t.Fatal(err)
	}
	if err := Write(locked, []byte("new")); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("a file that may not be written to: %v", err)
	}
	if b, _ := os.ReadFile(locked); string(b) != "old" {
		t.Errorf("it is now %q", b)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".pair-*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestChanged(t *testing.T) {
	a, b := picture(3, 2, white), picture(2, 2, white)
	b.pix[0] = 0
	got, n := Changed([]*Picture{a}, []*Picture{b})
	if n != 3 || !slices.Equal(got, []bool{true, false, true, false, false, true}) {
		t.Errorf("%d changed: %v", n, got)
	}
	// A pixel that differs in one mode only has changed too.
	light, dark := picture(2, 1, white), picture(2, 1, white)
	dark.pix[4] = 9
	got, n = Changed([]*Picture{light, dark}, []*Picture{light, picture(2, 1, white)})
	if n != 1 || !slices.Equal(got, []bool{false, true}) {
		t.Errorf("in the second mode: %d changed, %v", n, got)
	}
	if got, n := Changed([]*Picture{nil}, []*Picture{light}); got != nil || n != 0 {
		t.Errorf("without a picture: %d changed, %v", n, got)
	}
}

func TestLoadSeveral(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := range 20 {
		var b bytes.Buffer
		_ = picture(i+1, 1, white).WritePNG(&b)
		paths = append(paths, filepath.Join(dir, fmt.Sprintf("%02d.png", i)))
		if err := os.WriteFile(paths[i], b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bad := filepath.Join(dir, "bad.png")
	_ = os.WriteFile(bad, []byte("no"), 0o644)
	paths = slices.Insert(paths, 3, bad, filepath.Join(dir, "gone.png"))
	var read atomic.Int64
	got, errs := Load(paths, 0, func() { read.Add(1) })
	if len(got) != 20 || len(errs) != 2 || read.Load() != 22 {
		t.Fatalf("read %d, refused %d, told of %d", len(got), len(errs), read.Load())
	}
	for i, l := range got {
		if l.Picture.W != i+1 {
			t.Errorf("at %d is %s, %d wide", i, l.Path, l.Picture.W)
		}
	}
	// The document is nearly full: only what still fits is read.
	got, errs = Load(paths[:3], maxTotal-2, nil)
	if len(got) == 0 || len(errs) == 0 || !strings.Contains(errs[0].Error(), "does not fit") {
		t.Errorf("with room for two pixels: read %d, %v", len(got), errs)
	}
}

// What the interface says of where a file's bytes go must be true of both ways that
// PAIR stores images.
func TestPackedFacts(t *testing.T) {
	d := build(t, "a.light.png", "a.dark.png", "b.light.png", "b.dark.png")
	if d.State().Pixels() == 0 {
		t.Error("no pixels")
	}
	check := func(name string, p *Packed, err error, direct bool) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if p.Info.Direct != direct {
			t.Fatalf("%s is direct: %v", name, p.Info.Direct)
		}
		total := p.Info.Header + p.Info.TableBytes
		for i := range p.State.Images {
			total += p.Share(i)
			for m := range p.State.Modes {
				if base, ok := p.Base(Place{i, 0, m}); ok && (base.Image > i || base.Frame != 0 || base.Mode < 0 || base.Mode >= len(p.State.Modes) || base == Place{i, 0, m}) {
					t.Errorf("%s: %d in %d builds on %d in %d", name, i, m, base.Image, base.Mode)
				}
			}
		}
		if total != len(p.Bytes) {
			t.Errorf("%s: the parts are %d bytes of %d", name, total, len(p.Bytes))
		}
	}
	p, err := Pack(d.State(), nil)
	check("indexed", p, err, false)
	noise := New("light", "dark")
	edit(t, noise, func(s *State) error {
		s.Images = []Image{{Name: "n"}, {Name: "o"}}
		for i := range s.Images {
			for m := range 2 {
				q := picture(400, 400, white)
				for j := range q.pix {
					if j%4 != 3 {
						q.pix[j] = byte((j*2654435761 + j*j*(m+3)*(i+1)) >> 7)
					}
				}
				s.Images[i].Pics = append(s.Images[i].Pics, q)
			}
		}
		return nil
	})
	p, err = Pack(noise.State(), nil)
	check("direct", p, err, true)
}

func TestImportRest(t *testing.T) {
	d := New("light", "dark")
	p := picture(1, 1, color.NRGBA{1, 2, 3, 255})
	if err := d.Edit("Add", func(s *State) error {
		_, err := s.Import([]Loaded{{"a.png", p}, {"b.light.png", p}}, 1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s := d.State()
	if s.Images[0].Pics[0] != nil || s.Images[0].Pics[1] != p {
		t.Error("a picture whose name gives no mode did not go in the one asked for")
	}
	if s.Images[1].Pics[0] != p || s.Images[1].Pics[1] != nil {
		t.Error("a picture did not go in the mode that its name gives")
	}
}

// Some pictures fit in a file one by one, but not all of them.
func TestFits(t *testing.T) {
	st, large := New("light", "dark").State(), &Picture{W: 1 << 14, H: 1 << 14}
	if err := st.Fits(large, large, large, large); err != nil {
		t.Error("four of them are as much as fits:", err)
	}
	if st.Fits(large, large, large, large, &Picture{W: 1, H: 1}) == nil || st.Fits(&Picture{W: 1<<16 + 1, H: 1}) == nil {
		t.Error("too much fits")
	}
	st.Images = append(st.Images, Image{Pics: []*Picture{large, large}})
	if st.Fits(large) != nil || st.Fits(large, large) != nil || st.Fits(large, large, large) == nil {
		t.Error("what is there already does not count, or too much")
	}
}
