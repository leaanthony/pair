package document

import (
	"bytes"
	"cmp"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/leaanthony/pair"
)

// trouble is an error in words to show, over the one that it came from.
type trouble struct {
	text string
	err  error
}

func (t *trouble) Error() string { return t.text }
func (t *trouble) Unwrap() error { return t.err }

// cannot says what can't be done to a file, and why.
func cannot(what, path string, err error) error {
	return &trouble{Quoted(filepath.Base(path)) + " can't be " + what + ": " + reason(err), err}
}

// reason is why something failed, for someone who knows neither Go nor the file's format.
func reason(err error) string {
	var at *fs.PathError
	var link *os.LinkError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "it is not there"
	case errors.Is(err, fs.ErrPermission):
		return "you don't have permission"
	case errors.Is(err, pair.ErrFormat):
		return "it is not a PAIR file, or it is damaged"
	case errors.Is(err, pair.ErrVersion), errors.Is(err, pair.ErrOperation):
		return "it is damaged, or made by a newer version of PAIR"
	case errors.Is(err, pair.ErrChecksum):
		return "it is damaged"
	case errors.Is(err, pair.ErrTooLarge):
		return "its images are too large"
	case errors.As(err, &at):
		return at.Err.Error()
	case errors.As(err, &link):
		return link.Err.Error()
	}
	return strings.TrimPrefix(strings.TrimPrefix(err.Error(), "pair: "), "png: ")
}

// Open reads a PAIR file whole, so nothing later depends on the file staying
// as it is.
func Open(path string) (*Document, error) {
	at, _ := stampOf(path) // first, so that a change while it is read is noticed
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, cannot("opened", path, err)
	}
	f, err := pair.Open(bytes.NewReader(raw))
	if err != nil {
		return nil, cannot("opened", path, err)
	}
	reels, total, work := reelsOf(f), 0, 0
	for i := range f.Images {
		w, h := f.Size(i)
		if work += w * h * len(f.Modes); reels[i] == nil {
			total += w * h * len(f.Modes)
		}
	}
	tooMuch := fmt.Errorf("%s holds more pixels than this app can edit", Quoted(filepath.Base(path)))
	if total > maxTotal || work > maxWork {
		return nil, tooMuch
	}
	d := New()
	s := d.state
	s.Modes = slices.Clone(f.Modes)
	if f.Space != nil {
		// Its values are in a space of its own. Kept, a file saved again without
		// a change comes back the same.
		s.Colour = pair.KeepProfile
	}
	pics := make([][]*Picture, len(f.Images))
	err = f.Walk(func(i, m int, pix []byte) error {
		w, h := f.Size(i)
		var p *Picture
		if r := reels[i]; r != nil {
			film := &r.films[m]
			held := film.Size
			p = film.Add(w, h, pix)
			if total += (film.Size - held) / 4; total > maxTotal {
				return tooMuch
			}
		} else {
			p = NewPicture(w, h, pix)
		}
		if p.Space = f.Space; pics[i] == nil {
			pics[i] = make([]*Picture, len(f.Modes))
		}
		pics[i][m] = p
		return nil
	})
	if errors.Is(err, tooMuch) {
		return nil, err
	} else if err != nil {
		return nil, cannot("opened", path, err)
	}
	for i, name := range f.Images {
		im := Image{Name: name, Pics: pics[i]}
		if r := reels[i]; r != nil {
			if r.Frames[0] != i {
				continue // it is in the clip already
			}
			frames := make([]Frame, len(r.Frames))
			for j, at := range r.Frames {
				frames[j] = Frame{r.Starts[j], pics[at]}
			}
			if im.Clip, err = NewClip(frames, r.End, r.Plays); err != nil {
				return nil, cannot("opened", path, err)
			}
			im.settle()
		}
		d.ids++
		im.ID = d.ids
		s.Images = append(s.Images, im)
	}
	for _, r := range f.Info().Frames {
		s.Depth = max(s.Depth, r.Depth) // at least as deep as it was packed
	}
	d.path, d.stamp = path, at
	return d, nil
}

// reel is a clip that is being read.
type reel struct {
	pair.Clip
	films []Film // one for each mode
}

// clipsOf finds the clips among images with these names and sizes. One with images of
// different sizes is none here: they are images on their own.
func clipsOf(names []string, size func(i int) (w, h int)) []pair.Clip {
	return slices.DeleteFunc(pair.Clips(names), func(c pair.Clip) bool {
		w, h := size(c.Frames[0])
		return slices.ContainsFunc(c.Frames, func(i int) bool { x, y := size(i); return x != w || y != h })
	})
}

// reelsOf has the clip of each picture in a file that belongs to one, by its place.
func reelsOf(f *pair.File) map[int]*reel {
	out := map[int]*reel{}
	for _, c := range clipsOf(f.Images, f.Size) {
		r := &reel{Clip: c, films: make([]Film, len(f.Modes))}
		for _, i := range c.Frames {
			out[i] = r
		}
	}
	return out
}

// stamp tells whether a file is still as it was.
type stamp struct{ size, at int64 }

func stampOf(path string) (s stamp, ok bool) {
	st, err := os.Stat(path)
	if err != nil {
		return s, false
	}
	return stamp{st.Size(), st.ModTime().UnixNano()}, true
}

// Overtaken says that something else has written to the document's file since it was
// opened or saved here.
func (d *Document) Overtaken() bool {
	d.mu.Lock()
	path, was := d.path, d.stamp
	d.mu.Unlock()
	now, ok := stampOf(path)
	return ok && now != was
}

// Load reads PNGs, several at a time, into a document that already has held pixels.
// It returns those it could read, in the order of paths, and why it could not read
// each of the others. read, if not nil, is called after each one, on any goroutine.
func Load(paths []string, held int, read func()) ([]Loaded, []error) {
	pics, errs := make([]*Picture, len(paths)), make([]error, len(paths))
	var total, next atomic.Int64
	total.Store(int64(held))
	var workers sync.WaitGroup
	for range min(len(paths), max(1, runtime.NumCPU()-1), 8) {
		workers.Go(func() {
			for i := int(next.Add(1)) - 1; i < len(paths); i = int(next.Add(1)) - 1 {
				raw, err := os.ReadFile(paths[i])
				if err != nil {
					err = cannot("read", paths[i], err)
				} else if pics[i], err = decode(raw, &total); err != nil {
					err = fmt.Errorf("%s %w", Quoted(filepath.Base(paths[i])), err)
				}
				errs[i] = err
				if read != nil {
					read()
				}
			}
		})
	}
	workers.Wait()
	var out []Loaded
	for i, p := range pics {
		if p != nil {
			out = append(out, Loaded{paths[i], p})
		}
	}
	return out, slices.DeleteFunc(errs, func(err error) bool { return err == nil })
}

// decode reads a PNG, and adds its pixels to total. It looks at the size first: a
// small file can hold a picture that no computer has the memory for.
func decode(raw []byte, total *atomic.Int64) (*Picture, error) {
	conf, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("is not a PNG image")
	}
	switch conf.ColorModel {
	case color.NRGBA64Model, color.RGBA64Model, color.Gray16Model:
		return nil, errors.New("is a 16-bit PNG, and PAIR holds 8 bits, so packing it would lose detail")
	}
	if conf.Width > maxSide || conf.Height > maxSide || conf.Width*conf.Height > pair.DefaultMaxPixels {
		return nil, errors.New("is too large for a PAIR file")
	}
	size := int64(conf.Width * conf.Height)
	for { // take the room only if it is there, as others may be taking some too
		held := total.Load()
		if held+size > maxTotal {
			return nil, errors.New("does not fit: the file would hold more pixels than this app can edit")
		}
		if total.CompareAndSwap(held, held+size) {
			break
		}
	}
	im, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		total.Add(-size)
		return nil, &trouble{"is damaged: " + reason(err), err}
	}
	b := im.Bounds()
	p := &Picture{W: b.Dx(), H: b.Dy()}
	p.file.Store(int64(len(raw)))
	if p.Space, err = pair.PNGSpace(raw); err != nil {
		p.Space, p.Profile = nil, true
	}
	if m, ok := im.(*image.NRGBA); ok && m.Stride == p.W*4 {
		p.pix = m.Pix[:p.W*p.H*4]
		return p, nil
	}
	p.pix = make([]byte, 0, p.W*p.H*4)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
			p.pix = append(p.pix, c.R, c.G, c.B, c.A)
		}
	}
	return p, nil
}

// Decode reads a PNG for a document that already has held pixels.
func Decode(raw []byte, held int) (*Picture, error) {
	var total atomic.Int64
	total.Store(int64(held))
	p, err := decode(raw, &total)
	if err != nil {
		return nil, fmt.Errorf("the picture %w", err)
	}
	return p, nil
}

// usual are the modes looked for in file names whether or not a document has
// them, in the order they go in a new one.
var usual = []string{"light", "dark"}

// Split takes the mode off the end of a file name: login.dark.png, and also
// login-dark.png and login_dark.png, are login in dark. mode is "" if the name
// has none of the modes. The longest that fits is the one, so that high-contrast-dark
// is not taken for dark.
func Split(path string, modes []string) (name, mode string) {
	whole := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	name = whole
	for _, m := range slices.Concat(modes, usual) {
		cut := len(whole) - len(m) - 1
		if len(m) > len(mode) && cut > 0 && strings.EqualFold(whole[cut+1:], m) && strings.ContainsRune(".-_ ", rune(whole[cut])) {
			name, mode = whole[:cut], m
		}
	}
	return name, mode
}

// PNGs lists the PNG files among paths, and those directly in any folders among
// them, in the order of the images' names.
func PNGs(paths []string) ([]string, error) {
	var out []string
	isPNG := func(p string) bool {
		return strings.EqualFold(filepath.Ext(p), ".png") && !strings.HasPrefix(filepath.Base(p), ".")
	}
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			return nil, cannot("read", p, err)
		}
		if !st.IsDir() {
			if isPNG(p) {
				out = append(out, p)
			}
			continue
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return nil, cannot("read", p, err)
		}
		for _, e := range entries {
			if !e.IsDir() && isPNG(e.Name()) {
				out = append(out, filepath.Join(p, e.Name()))
			}
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		x, _ := Split(a, nil)
		y, _ := Split(b, nil)
		return cmp.Or(byNumber(filepath.Dir(a), filepath.Dir(b)), byNumber(x, y), byNumber(a, b), strings.Compare(a, b))
	})
	return slices.Compact(out), nil
}

// byNumber compares names as file managers do: 2 comes before 10, and a before B.
func byNumber(a, b string) int {
	digits := func(s string) int { return len(s) - len(strings.TrimLeft(s, "0123456789")) }
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		if n, m := digits(a), digits(b); n > 0 && m > 0 {
			x, y := strings.TrimLeft(a[:n], "0"), strings.TrimLeft(b[:m], "0")
			if c := cmp.Or(len(x)-len(y), strings.Compare(x, y)); c != 0 {
				return c
			}
			a, b = a[n:], b[m:]
			continue
		}
		if a[0] != b[0] {
			return cmp.Compare(a[0], b[0])
		}
		a, b = a[1:], b[1:]
	}
	return len(a) - len(b)
}

// Loaded is a PNG that has been read, ready to go into a document.
type Loaded struct {
	Path    string
	Picture *Picture
}

// Added is what Import did.
type Added struct {
	First    string // the name of the first image that got a picture
	Images   int    // images that are new
	Pictures int    // pictures that filled an empty place, or a new image's
	Replaced int    // pictures that took another's place
}

// Import puts pictures where their file names say, and those whose names give no mode
// in the mode at rest. An image that is already there gets the new picture in place of
// its old one, so screenshots taken again update a file.
func (s *State) Import(files []Loaded, rest int) (Added, error) {
	var a Added
	if len(files) == 0 {
		return a, ErrNoChange
	}
	type place struct{ name, mode string }
	seen := map[place]string{}
	places := make([]place, len(files))
	wanted := map[string]bool{}
	for i, f := range files {
		name, mode := Split(f.Path, s.Modes)
		places[i] = place{name, mode}
		if mode != "" {
			wanted[mode] = true
		}
	}
	for _, m := range usual { // in their usual order, whatever order the files came in
		if wanted[m] && !slices.Contains(s.Modes, m) {
			if err := s.AddMode(m); err != nil {
				return a, err
			}
		}
	}
	if len(s.Modes) == 0 {
		if err := s.AddMode("default"); err != nil {
			return a, err
		}
	}
	rest = max(0, min(rest, len(s.Modes)-1))
	for i, f := range files {
		p := places[i]
		if p.mode == "" {
			p.mode = s.Modes[rest]
		}
		if other, ok := seen[p]; ok {
			return a, fmt.Errorf("%s and %s are both %s in %s", filepath.Base(other), filepath.Base(f.Path), Quoted(p.name), p.mode)
		}
		seen[p] = f.Path
		m := slices.Index(s.Modes, p.mode)
		at := slices.IndexFunc(s.Images, func(im Image) bool { return im.Name == p.name })
		if at < 0 {
			at = len(s.Images)
			s.Images = append(s.Images, Image{Name: p.name, Pics: make([]*Picture, len(s.Modes))})
			a.Images++
		}
		if a.First == "" {
			a.First = p.name
		}
		if s.Images[at].Clip != nil {
			return a, fmt.Errorf("%s is a clip, and one picture can't take its place", Quoted(p.name))
		}
		if s.Images[at].Pics[m] != nil {
			a.Replaced++
		} else {
			a.Pictures++
		}
		s.Images[at].Pics[m] = f.Picture
	}
	return a, nil
}

// Packed is a document as the bytes of a PAIR file.
type Packed struct {
	State *State // what was packed
	Bytes []byte
	Info  pair.Info
	Match pair.Match
	PNGs  int64 // what the same pictures take as PNG files, or 0 if there are clips
	Took  time.Duration
	first []int // where each image has its first picture among those of the file
}

// ErrStopped is what Pack returns when it was told to stop.
var ErrStopped = pair.ErrStopped

// Pack makes the file, and checks that every picture comes back from it exactly.
// progress, if not nil, hears now and then how much is done, from 0 to 1, on any
// goroutine. Pack stops once that returns false.
func Pack(s *State, progress func(done float64) bool) (*Packed, error) {
	start := time.Now()
	if p := s.Problems(); len(p) > 0 {
		return nil, errors.New(p[0].Text)
	}
	var images []pair.Image
	var spaces [][]*pair.ColourSpace
	var clips []pair.Clip
	names, moves := s.names(), slices.ContainsFunc(s.Images, func(im Image) bool { return im.Clip != nil })
	out := &Packed{State: s}
	for _, im := range s.Images {
		w, h := im.Size()
		out.first = append(out.first, len(images))
		if c := im.Clip; c != nil {
			clips = append(clips, pair.Clip{Name: im.Name, End: c.End, Plays: c.Plays})
		}
		for j := range im.Frames() {
			if im.Clip != nil {
				c := &clips[len(clips)-1]
				c.Frames, c.Starts = append(c.Frames, len(images)), append(c.Starts, im.Clip.Frames[j].At)
			}
			one, of, pics := pair.Image{Name: names[len(images)], W: w, H: h}, []*pair.ColourSpace(nil), im.At(j)
			if im.Clip != nil { // there can be thousands: too many to have them all whole at once
				one.Load = func(mode int) ([]byte, error) { return pics[mode].Pix(), nil }
			}
			for _, p := range pics {
				if of = append(of, p.Space); im.Clip == nil {
					one.Pix = append(one.Pix, p.Pix())
				}
				if !moves {
					out.PNGs += p.PNGSize()
				}
			}
			images, spaces = append(images, one), append(spaces, of)
		}
	}
	var err error
	if out.Match, err = pair.MatchSpaces(images, spaces, s.Colour); err == nil {
		e := pair.Encoder{Space: out.Match.Space, Depth: s.Depth}
		if s.Depth == 0 {
			e.Depth = -1 // which is 0 to Studio: every image on its own
		}
		if progress != nil {
			e.Progress = func(done, all int) bool { return progress(.85 * float64(done) / float64(max(1, all))) }
		}
		out.Bytes, err = e.Encode(s.Modes, images)
	}
	if errors.Is(err, ErrStopped) {
		return nil, err
	} else if err != nil {
		return nil, &trouble{"the file can't be packed: " + reason(err), err}
	}
	f, err := pair.Open(bytes.NewReader(out.Bytes))
	if err != nil {
		return nil, &trouble{"the packed file does not open, so it was not kept: " + reason(err), err}
	}
	if !slices.Equal(f.Modes, s.Modes) || !slices.Equal(f.Images, names) || f.Space.String() != out.Match.Space.String() ||
		!slices.EqualFunc(clipsOf(f.Images, f.Size), clips, func(a, b pair.Clip) bool { return reflect.DeepEqual(a, b) }) {
		return nil, errors.New("the packed file does not match, so it was not kept")
	}
	err = f.Walk(func(i, m int, got []byte) (err error) {
		var want []byte
		if one := images[i]; one.Load != nil {
			want, err = one.Load(m)
		} else {
			want = one.Pix[m]
		}
		if err == nil && !bytes.Equal(got, want) {
			err = fmt.Errorf("the packed file does not match in %s, so it was not kept", Quoted(images[i].Name))
		}
		if err == nil && progress != nil && !progress(.85+.15*float64(i)/float64(len(images))) {
			err = ErrStopped
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	out.Info = f.Info()
	out.Took = time.Since(start)
	return out, nil
}

// Share is how many bytes of the file are an image's own.
func (p *Packed) Share(i int) int {
	from, to := p.first[i], p.first[i]+p.State.Images[i].Frames()
	if p.Info.Direct {
		from, to = from*len(p.State.Modes), to*len(p.State.Modes)
	}
	total := 0
	for _, f := range p.Info.Frames[from:to] {
		total += f.DataBytes
	}
	return total
}

// Place is one picture of a file: an image, a frame of it and a mode, by their numbers.
type Place struct{ Image, Frame, Mode int }

// Base is what a picture is stored as changes from. ok is false for one that is stored
// whole.
func (p *Packed) Base(at Place) (base Place, ok bool) {
	i, n := p.first[at.Image]+at.Frame, len(p.State.Modes)
	parent, mode := -1, at.Mode
	if !p.Info.Direct { // the modes of an image are stored as one
		parent = p.Info.Frames[i].Parent
	} else if parent = p.Info.Frames[i*n+mode].Parent; parent >= 0 {
		parent, mode = parent/n, parent%n
	}
	if parent < 0 {
		return at, false
	}
	image, found := slices.BinarySearch(p.first, parent)
	if !found {
		image--
	}
	return Place{image, parent - p.first[image], mode}, true
}

// Colours says in one line what packing did to colour profiles, or "".
func (p *Packed) Colours() string {
	m := p.Match
	switch {
	case !m.Profiles:
		return ""
	case m.Mixed && m.Space != nil:
		return "The images had different profiles, so all are now in " + m.Space.String()
	case m.Space != nil:
		return "Kept the original values, in " + m.Space.String()
	case m.Clipped+m.Merged > 0:
		return fmt.Sprintf("Converted to sRGB: %d colours changed", m.Clipped+m.Merged)
	}
	return "Converted to sRGB with no colours lost"
}

// Write puts bytes in a file whole or not at all: the file at path is the old
// one until the new one is complete.
func Write(path string, b []byte) (err error) {
	if real, e := filepath.EvalSymlinks(path); e == nil {
		path = real // a link stays a link
	}
	mode, there := fs.FileMode(0o644), false
	if st, e := os.Stat(path); e == nil {
		mode, there = st.Mode().Perm(), true
		// A new file could take the place of one that may not be written to.
		f, e := os.OpenFile(path, os.O_WRONLY, 0)
		if e != nil {
			return cannot("saved", path, e)
		}
		f.Close()
	}
	t, err := os.CreateTemp(filepath.Dir(path), ".pair-*")
	if err != nil {
		return cannot("saved", path, err)
	}
	defer func() {
		if err != nil {
			t.Close()
			os.Remove(t.Name())
			err = cannot("saved", path, err)
		}
	}()
	if _, err = t.Write(b); err != nil {
		return err
	}
	if err = t.Chmod(mode); err != nil {
		return err
	}
	if err = t.Sync(); err != nil {
		return err
	}
	if err = t.Close(); err != nil {
		return err
	}
	if there {
		return replace(path, t.Name())
	}
	return os.Rename(t.Name(), path)
}

// WritePNG writes the picture's exact values, with a profile if they are not sRGB.
func (p *Picture) WritePNG(w io.Writer) error {
	var b bytes.Buffer
	if err := png.Encode(&b, p.raw()); err != nil {
		return err
	}
	if p.Space == nil {
		_, err := w.Write(b.Bytes())
		return err
	}
	chunk := bytes.NewBufferString("iCCPPAIR\x00\x00")
	z := zlib.NewWriter(chunk)
	if _, err := z.Write(p.Space.ICC()); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	const at = 33 // after the signature and IHDR
	out := binary.BigEndian.AppendUint32(bytes.Clone(b.Bytes()[:at]), uint32(chunk.Len()-4))
	out = append(out, chunk.Bytes()...)
	out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk.Bytes()))
	_, err := w.Write(append(out, b.Bytes()[at:]...))
	return err
}

// Export writes the picture to a file, in place of any that is there.
func (p *Picture) Export(path string) error {
	var b bytes.Buffer
	if err := p.WritePNG(&b); err != nil {
		return err
	}
	return Write(path, b.Bytes())
}

// ExportName is the file name of a picture as a PNG. Names can come from a file
// someone else made, so one that would reach another folder is refused.
func ExportName(image, mode string) (string, error) {
	full := image + "." + mode + ".png"
	if strings.ContainsAny(full, "/\\:\x00") {
		return "", fmt.Errorf("%s cannot be a file name: rename it first", Quoted(image+"."+mode))
	}
	return full, nil
}

// Export writes every picture as a PNG in dir. It replaces no files: if one is
// already there, nothing is written. It returns how many it wrote.
func (s *State) Export(dir string) (int, error) {
	type file struct {
		path string
		p    *Picture
	}
	var files []file
	seen := map[string]bool{}
	names := s.names()
	for _, im := range s.Images {
		for j := range im.Frames() {
			for m, p := range im.At(j) {
				if p == nil {
					continue
				}
				name, err := ExportName(names[j], s.Modes[m])
				if err != nil {
					return 0, err
				}
				if low := strings.ToLower(name); seen[low] {
					return 0, fmt.Errorf("two pictures would both be %s", Quoted(name))
				} else {
					seen[low] = true
				}
				path := filepath.Join(dir, name)
				if _, err := os.Lstat(path); err == nil {
					return 0, fmt.Errorf("%s is already in that folder. Nothing was exported", Quoted(name))
				}
				files = append(files, file{path, p})
			}
		}
		names = names[im.Frames():]
	}
	for i, f := range files {
		o, err := os.OpenFile(f.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return i, cannot("saved", f.path, err)
		}
		err = f.p.WritePNG(o)
		if e := o.Close(); err == nil {
			err = e
		}
		if err != nil {
			return i, cannot("saved", f.path, err)
		}
	}
	return len(files), nil
}

// Changed marks the pixels of a that differ from b in any of their pictures, taken in
// pairs, and counts them. The pictures of each must be of one size. Where b does not
// reach counts as changed.
func Changed(a, b []*Picture) (changed []bool, count int) {
	if len(a) == 0 || a[0] == nil {
		return nil, 0
	}
	w, h := a[0].W, a[0].H
	changed = make([]bool, w*h)
	for m, p := range a {
		if m >= len(b) || p == nil || b[m] == nil || p.W != w || p.H != h {
			continue
		}
		q := b[m]
		pp, qp := p.Pix(), q.Pix()
		for y := range h {
			for x := range w {
				i := y*w + x
				if x < q.W && y < q.H {
					j := (y*q.W + x) * 4
					if [4]byte(pp[i*4:i*4+4]) == [4]byte(qp[j:j+4]) {
						continue
					}
				}
				if !changed[i] {
					changed[i] = true
					count++
				}
			}
		}
	}
	return changed, count
}
