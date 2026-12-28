// Command pair packs similar screenshots into one PAIR file and back.
package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"hash/crc32"
	"hash/maphash"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/leaanthony/pair"
	"github.com/leaanthony/pair/web"
)

const usage = `usage:
  pair pack [-modes light,dark] [-depth 4] -o out.pair image.png...
  pair pack -every 100ms [-name demo] [-plays 1] -o out.pair image.png...
  pair unpack [-d dir] [-image name] file.pair
  pair info file.pair
  pair js [-d dir]

Files named NAME.MODE.png (login.light.png, login.dark.png) are stored as one
image with several modes. Without mode names, each file is its own image.

The images of a clip say in their names when they are shown, and when the last one
ends, in milliseconds: demo.png, demo@0120.png, demo@1080-1500.png. With -every, the
images become one clip in the order given, whatever their names are. It is called
like the output file, or -name, and plays for ever, or -plays times.

js writes the decoder for web pages, pair.min.js, and its TypeScript types.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "pack":
		err = pack(os.Args[2:])
	case "unpack":
		err = unpack(os.Args[2:])
	case "info":
		err = info(os.Args[2:])
	case "js":
		err = js(os.Args[2:])
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "pair:", err)
		os.Exit(1)
	}
}

// each calls f for 0 to n-1, several at once, and returns the first error in
// that order. It starts nothing new after an error.
func each(n int, f func(i int) error) error {
	errs := make([]error, n)
	var next atomic.Int64
	var failed atomic.Bool
	var wg sync.WaitGroup
	for range min(n, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for !failed.Load() {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				if errs[i] = f(i); errs[i] != nil {
					failed.Store(true)
				}
			}
		})
	}
	wg.Wait()
	return first(errs)
}

// first returns the first error in the list, or nil if there are none.
func first(errs []error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// picture is one PNG file.
type picture struct {
	w, h    int
	pix     []byte
	space   *pair.ColourSpace
	warning string
	sum     uint64 // of the pixels, if they are not kept
}

func load(path string) (picture, error) {
	w, h, pix, space, warning, err := read(path)
	return picture{w: w, h: h, pix: pix, space: space, warning: warning}, err
}

func read(path string) (w, h int, pix []byte, space *pair.ColourSpace, warning string, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, nil, nil, "", err
	}
	im, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return 0, 0, nil, nil, "", fmt.Errorf("%s: %w", path, err)
	}
	if space, err = pair.PNGSpace(raw); err != nil {
		warning = fmt.Sprintf("warning: %s has colour information that PAIR cannot use, so its colours are treated as sRGB", path)
		err = nil
	}
	b := im.Bounds()
	w, h = b.Dx(), b.Dy()
	switch m := im.(type) {
	case *image.RGBA:
		if m.Stride == w*4 && m.Opaque() {
			return w, h, m.Pix[:w*h*4], space, warning, nil
		}
	case *image.NRGBA:
		if m.Stride == w*4 {
			return w, h, m.Pix[:w*h*4], space, warning, nil
		}
	case *image.Paletted:
		var colours [256][4]byte
		for i, c := range m.Palette {
			c := color.NRGBAModel.Convert(c).(color.NRGBA)
			colours[i] = [4]byte{c.R, c.G, c.B, c.A}
		}
		pix = make([]byte, 0, w*h*4)
		for y := range h {
			for _, i := range m.Pix[y*m.Stride:][:w] {
				pix = append(pix, colours[i][:]...)
			}
		}
		return w, h, pix, space, warning, nil
	case *image.NRGBA64, *image.RGBA64, *image.Gray16:
		return 0, 0, nil, nil, "", fmt.Errorf("%s: 16-bit PNGs are not supported, because packing them would lose detail", path)
	}
	pix = make([]byte, 0, w*h*4)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
			pix = append(pix, c.R, c.G, c.B, c.A)
		}
	}
	return w, h, pix, space, warning, nil
}

func pack(args []string) error {
	fs := flag.NewFlagSet("pack", flag.ExitOnError)
	out := fs.String("o", "", "output file")
	list := fs.String("modes", "light,dark", "mode names to look for in file names")
	depth := fs.Int("depth", pair.DefaultDepth, "most other images any one image may depend on")
	colour := fs.String("colour", "auto", "colour profiles: auto, srgb or keep")
	every := fs.Duration("every", 0, "make one clip of the images, and show each for this long, such as 100ms")
	clip := fs.String("name", "", "with -every: the name of the clip, if not that of the output file")
	plays := fs.Int("plays", 0, "with -every: how often the clip plays; 0 is for ever")
	fs.Parse(args)
	policy, ok := map[string]pair.Policy{"auto": pair.Auto, "srgb": pair.ForceSRGB, "keep": pair.KeepProfile}[*colour]
	if !ok {
		return fmt.Errorf("-colour must be auto, srgb or keep, not %q", *colour)
	}
	if *out == "" || fs.NArg() == 0 {
		return errors.New("pack needs -o and at least one image")
	}
	if *every == 0 && (*clip != "" || *plays != 0) {
		return errors.New("-name and -plays need -every")
	}
	known := strings.Split(*list, ",")
	if !slices.ContainsFunc(fs.Args(), func(p string) bool { return !strings.HasSuffix(p, ".default.png") }) {
		known = append(known, "default") // unpack has written them, from a file without modes
	}
	var names, modes []string
	files := map[[2]string]string{}
	var in int64
	for _, p := range fs.Args() {
		name, mode := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)), "default"
		if e := strings.TrimPrefix(filepath.Ext(name), "."); e != "" && slices.Contains(known, e) {
			name, mode = strings.TrimSuffix(name, "."+e), e
		}
		if files[[2]string{name, mode}] != "" {
			return fmt.Errorf("two files for image %q in mode %q", name, mode)
		}
		files[[2]string{name, mode}] = p
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
		if !slices.Contains(modes, mode) {
			modes = append(modes, mode)
		}
		if st, err := os.Stat(p); err == nil {
			in += st.Size()
		}
	}
	slices.SortStableFunc(modes, func(a, b string) int { return slices.Index(known, a) - slices.Index(known, b) })
	for _, n := range names {
		for _, m := range modes {
			if files[[2]string{n, m}] == "" {
				return fmt.Errorf("image %q has no %q version", n, m)
			}
		}
	}
	shots := make([]shot, len(names))
	for i, n := range names {
		shots[i] = shot{name: n, pictures: make([]picture, len(modes))}
		for _, m := range modes {
			shots[i].files = append(shots[i].files, files[[2]string{n, m}])
		}
	}
	if *every != 0 {
		if *clip == "" {
			*clip = strings.TrimSuffix(filepath.Base(*out), filepath.Ext(*out))
		}
		if err := film(shots, *clip, *every, *plays); err != nil {
			return err
		}
	}
	shots = inTime(shots)
	if err := each(len(shots)*len(modes), func(k int) error {
		s, m := &shots[k/len(modes)], k%len(modes)
		p, err := load(s.files[m])
		if s.clip > 0 {
			p.sum, p.pix = maphash.Bytes(seed, p.pix), nil
		}
		s.pictures[m] = p
		return err
	}); err != nil {
		return err
	}
	warned := map[int]bool{} // one warning is enough for a clip
	for _, s := range shots {
		for _, p := range s.pictures {
			if p.warning != "" && !warned[s.clip] {
				fmt.Fprintln(os.Stderr, p.warning)
				warned[s.clip] = s.clip > 0
			}
		}
	}
	shots = fewer(shots)
	var images []pair.Image
	var spaces [][]*pair.ColourSpace
	for _, s := range shots {
		im := pair.Image{Name: s.name}
		var own []*pair.ColourSpace
		for i, p := range s.pictures {
			if i > 0 && (p.w != im.W || p.h != im.H) {
				return fmt.Errorf("image %q is a different size in mode %q", s.name, modes[i])
			}
			im.W, im.H = p.w, p.h
			im.Pix = append(im.Pix, p.pix)
			own = append(own, p.space)
		}
		if s.clip > 0 {
			im.Pix, im.Load = nil, func(mode int) ([]byte, error) {
				p, err := load(s.files[mode])
				return p.pix, err
			}
		}
		images = append(images, im)
		spaces = append(spaces, own)
	}
	match, err := pair.MatchSpaces(images, spaces, policy)
	if err != nil {
		return err
	}
	sums := make([]atomic.Uint64, len(images)*len(modes)) // of the pixels that are packed
	for i, im := range images {
		if im.Load != nil {
			images[i].Load = func(mode int) ([]byte, error) {
				pix, err := im.Load(mode)
				sums[i*len(modes)+mode].Store(maphash.Bytes(seed, pix))
				return pix, err
			}
		}
	}
	b, err := pair.EncodeSpace(match.Space, modes, images, *depth)
	if err != nil {
		return err
	}
	// Never write a file that does not come back exactly.
	f, err := pair.Open(bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("self-check failed: %w", err)
	}
	if f.Space.String() != match.Space.String() {
		return errors.New("self-check failed: the colour space does not match")
	}
	check := func(i, m int, got []byte) error {
		if p := images[i].Pix; p != nil && !bytes.Equal(got, p[m]) || p == nil && maphash.Bytes(seed, got) != sums[i*len(modes)+m].Load() {
			return fmt.Errorf("image %q does not match", images[i].Name)
		}
		return nil
	}
	if clips := f.Clips(); len(clips) > 0 {
		err = f.Walk(check)
	} else if f, err = pair.Decode(b); err == nil {
		err = each(len(images)*len(modes), func(k int) error {
			got, err := f.RGBA(k/len(modes), k%len(modes))
			if err != nil {
				return err
			}
			return check(k/len(modes), k%len(modes), got)
		})
	}
	if err != nil {
		return fmt.Errorf("self-check failed: %w", err)
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		return err
	}
	fmt.Printf("%s: %d images x %d modes, %d bytes (%.1f%% of the %d-byte originals)\n", *out, len(images), len(modes), len(b), 100*float64(len(b))/float64(in), in)
	for _, c := range f.Clips() {
		fmt.Println(describeClip(c, sizes(f)))
		if s := unsuited(c, sizes(f)); s != "" {
			fmt.Fprintln(os.Stderr, s)
		}
	}
	for _, s := range shots {
		if s.left > 0 {
			fmt.Printf("images of %q left out, as they look like the one before: %d\n", s.name, s.left)
		}
	}
	if match.Profiles {
		fmt.Println("colours:", describe(match))
	}
	return nil
}

// describe says in one line what happened to the colour profiles.
func describe(m pair.Match) string {
	lost := fmt.Sprintf("%d colours are outside sRGB and %d would merge", m.Clipped, m.Merged)
	switch {
	case m.Mixed && m.Space != nil:
		return "the images had different profiles, so all were converted to Display P3; " + lost
	case m.Space != nil && m.Clipped+m.Merged > 0:
		return fmt.Sprintf("kept the original values and their profile (%s); %s", m.Space, lost)
	case m.Space != nil:
		return fmt.Sprintf("kept the original values and their profile (%s)", m.Space)
	case m.Clipped+m.Merged > 0:
		return fmt.Sprintf("converted to sRGB; %d colours were clipped and %d merged", m.Clipped, m.Merged)
	}
	return "converted to sRGB; no colours were lost"
}

func unpack(args []string) error {
	fs := flag.NewFlagSet("unpack", flag.ExitOnError)
	dir := fs.String("d", ".", "output folder")
	only := fs.String("image", "", "extract just this image")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return errors.New("unpack needs one file")
	}
	in, err := os.Open(fs.Arg(0))
	if err != nil {
		return err
	}
	defer in.Close()
	f, err := pair.Open(in) // reads only what each image needs
	if err != nil {
		return err
	}
	wanted := func(i int) bool { return *only == "" || f.Images[i] == *only }
	// An image of a clip can build on hundreds of others, too many to keep in memory.
	walk := slices.ContainsFunc(f.Clips(), func(c pair.Clip) bool { return slices.ContainsFunc(c.Frames[1:], wanted) })
	if *only == "" && !walk {
		// Everything is needed, and that is quicker to decode all at once. If the
		// file is damaged, f can still give the images before the damage.
		if b, err := io.ReadAll(in); err == nil {
			if whole, err := pair.Decode(b); err == nil {
				f = whole
			}
		}
	}
	if *only != "" && f.Find(*only) < 0 {
		return fmt.Errorf("no image called %q", *only)
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		return err
	}
	for i, name := range f.Images {
		for _, mode := range f.Modes {
			// Names come from the file, so they must not reach outside dir.
			if full := name + "." + mode + ".png"; wanted(i) && strings.ContainsAny(full, "/\\:\x00") {
				return fmt.Errorf("unsafe image name %q", full)
			}
		}
	}
	// Files are created in order. So nothing is written after a damaged image, and
	// if two images have the same name, the first one gets the file. Only the slow
	// part, making the PNG data, is done for several images at once.
	errs := make([]error, len(f.Images)*len(f.Modes)+1)
	busy := make(chan struct{}, runtime.GOMAXPROCS(0))
	var failed atomic.Bool
	var wg sync.WaitGroup
	write := func(i, m int, pix []byte) error {
		if !wanted(i) { // Walk gives all of them
			return nil
		}
		busy <- struct{}{} // waits if this many are being written already
		if failed.Load() {
			return errors.New("an image before could not be written")
		}
		o, err := os.OpenFile(filepath.Join(*dir, f.Images[i]+"."+f.Modes[m]+".png"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return quotePath(err)
		}
		wg.Go(func() {
			w, h := f.Size(i)
			err := writePNG(o, &image.NRGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}, f.Space)
			if e := o.Close(); err == nil {
				err = e
			}
			if err != nil {
				errs[i*len(f.Modes)+m] = quotePath(err)
				failed.Store(true)
			}
			<-busy
		})
		return nil
	}
	give := f.Walk
	if !walk {
		give = func(do func(i, m int, pix []byte) error) error {
			for k := range len(f.Images) * len(f.Modes) {
				i, m := k/len(f.Modes), k%len(f.Modes)
				if !wanted(i) {
					continue
				}
				pix, err := f.RGBA(i, m)
				if err == nil {
					err = do(i, m, pix)
				}
				if err != nil {
					return err
				}
			}
			return nil
		}
	}
	errs[len(errs)-1] = give(write)
	wg.Wait()
	return first(errs)
}

// writePNG writes an image, with a profile if it is not sRGB.
func writePNG(w io.Writer, im image.Image, space *pair.ColourSpace) error {
	if space == nil {
		return png.Encode(w, im)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		return err
	}
	chunk := bytes.NewBufferString("iCCPPAIR\x00\x00")
	z := zlib.NewWriter(chunk)
	z.Write(space.ICC())
	z.Close()
	// The profile goes after the signature and IHDR, which take 33 bytes.
	const at = 33
	out := binary.BigEndian.AppendUint32(bytes.Clone(b.Bytes()[:at]), uint32(chunk.Len()-4))
	out = append(out, chunk.Bytes()...)
	out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk.Bytes()))
	_, err := w.Write(append(out, b.Bytes()[at:]...))
	return err
}

// quotePath escapes the path in a file error, because names in a PAIR file can
// contain terminal control codes.
func quotePath(err error) error {
	var p *os.PathError
	if errors.As(err, &p) {
		return fmt.Errorf("%s %q: %w", p.Op, p.Path, p.Err)
	}
	return err
}

func info(args []string) error {
	if len(args) != 1 {
		return errors.New("info needs one file")
	}
	in, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer in.Close()
	f, err := pair.Open(in)
	if err != nil {
		return err
	}
	n := f.Info()
	kind := fmt.Sprintf("indexed, %d colours in %d bytes", n.Colours, n.TableBytes)
	if n.Direct {
		kind = "direct colour"
	}
	fmt.Printf("%s\ncolour space: %s\nmodes: %q\nheader %d bytes\n", kind, f.Space, f.Modes, n.Header)
	for _, c := range f.Clips() {
		fmt.Println(describeClip(c, sizes(f)))
	}
	name := func(i int) string {
		if n.Direct {
			return f.Images[i/len(f.Modes)] + "." + f.Modes[i%len(f.Modes)]
		}
		return f.Images[i]
	}
	for i, r := range n.Frames {
		from := "root"
		if r.Parent >= 0 {
			from = fmt.Sprintf("from %q", name(r.Parent))
		}
		fmt.Printf("  %q %dx%d, %s: %d copies, %d patches, %d bytes; %d bytes to extract alone\n",
			name(i), r.W, r.H, from, r.Copies, r.Patches, r.DataBytes, n.Header+n.TableBytes+r.PathBytes)
	}
	return nil
}

// js writes the JavaScript decoder that belongs to this version of the command.
func js(args []string) error {
	fs := flag.NewFlagSet("js", flag.ExitOnError)
	dir := fs.String("d", ".", "output folder")
	fs.Parse(args)
	if fs.NArg() != 0 {
		return errors.New("js takes no files; use -d to choose the folder")
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		return err
	}
	files, err := web.Files.ReadDir(".")
	if err != nil {
		return err
	}
	for _, f := range files {
		b, err := web.Files.ReadFile(f.Name())
		if err != nil {
			return err
		}
		// This replaces an older copy, so running it again is how to update.
		out := filepath.Join(*dir, f.Name())
		if err := os.WriteFile(out, b, 0o644); err != nil {
			return err
		}
		fmt.Printf("%s: %d bytes\n", out, len(b))
	}
	return nil
}
