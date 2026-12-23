// Command pair packs similar screenshots into one PAIR file and back.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leaanthony/pair"
)

const usage = `usage:
  pair pack [-modes light,dark] [-depth 4] -o out.pair image.png...
  pair unpack [-d dir] [-image name] file.pair
  pair info file.pair

Files named NAME.MODE.png (login.light.png, login.dark.png) are stored as one
image with several modes. Without mode names, each file is its own image.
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
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "pair:", err)
		os.Exit(1)
	}
}

func load(path string) (w, h int, pix []byte, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, nil, err
	}
	if bytes.Contains(raw[:min(len(raw), 1<<16)], []byte("iCCP")) {
		fmt.Fprintf(os.Stderr, "warning: %s has a colour profile, which PAIR does not store; convert it to sRGB first if colours look different\n", path)
	}
	im, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return 0, 0, nil, fmt.Errorf("%s: %w", path, err)
	}
	b := im.Bounds()
	w, h = b.Dx(), b.Dy()
	switch m := im.(type) {
	case *image.NRGBA:
		if m.Stride == w*4 {
			return w, h, m.Pix[:w*h*4], nil
		}
	case *image.NRGBA64, *image.RGBA64, *image.Gray16:
		return 0, 0, nil, fmt.Errorf("%s: 16-bit PNGs are not supported, because packing them would lose detail", path)
	}
	pix = make([]byte, 0, w*h*4)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
			pix = append(pix, c.R, c.G, c.B, c.A)
		}
	}
	return w, h, pix, nil
}

func pack(args []string) error {
	fs := flag.NewFlagSet("pack", flag.ExitOnError)
	out := fs.String("o", "", "output file")
	list := fs.String("modes", "light,dark", "mode names to look for in file names")
	depth := fs.Int("depth", pair.DefaultDepth, "most other images any one image may depend on")
	fs.Parse(args)
	if *out == "" || fs.NArg() == 0 {
		return errors.New("pack needs -o and at least one image")
	}
	known := strings.Split(*list, ",")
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
	var images []pair.Image
	for _, n := range names {
		im := pair.Image{Name: n}
		for i, m := range modes {
			p := files[[2]string{n, m}]
			if p == "" {
				return fmt.Errorf("image %q has no %q version", n, m)
			}
			w, h, pix, err := load(p)
			if err != nil {
				return err
			}
			if i > 0 && (w != im.W || h != im.H) {
				return fmt.Errorf("image %q is a different size in mode %q", n, m)
			}
			im.W, im.H = w, h
			im.Pix = append(im.Pix, pix)
		}
		images = append(images, im)
	}
	b, err := pair.EncodeDepth(modes, images, *depth)
	if err != nil {
		return err
	}
	// Never write a file that does not come back exactly.
	f, err := pair.Open(bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("self-check failed: %w", err)
	}
	for i, im := range images {
		for m := range modes {
			if got, err := f.RGBA(i, m); err != nil || !bytes.Equal(got, im.Pix[m]) {
				return fmt.Errorf("self-check failed: image %q does not match", im.Name)
			}
		}
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		return err
	}
	fmt.Printf("%s: %d images x %d modes, %d bytes (%.1f%% of the %d-byte originals)\n", *out, len(images), len(modes), len(b), 100*float64(len(b))/float64(in), in)
	return nil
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
	f, err := pair.Open(in)
	if err != nil {
		return err
	}
	if *only != "" && f.Find(*only) < 0 {
		return fmt.Errorf("no image called %q", *only)
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		return err
	}
	for i, name := range f.Images {
		if *only != "" && name != *only {
			continue
		}
		w, h := f.Size(i)
		for m, mode := range f.Modes {
			// Names come from the file, so they must not reach outside dir.
			full := name + "." + mode + ".png"
			if strings.ContainsAny(full, "/\\:\x00") {
				return fmt.Errorf("unsafe image name %q", full)
			}
			pix, err := f.RGBA(i, m)
			if err != nil {
				return err
			}
			o, err := os.OpenFile(filepath.Join(*dir, full), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			if err != nil {
				return quotePath(err)
			}
			err = png.Encode(o, &image.NRGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)})
			if e := o.Close(); err == nil {
				err = e
			}
			if err != nil {
				return quotePath(err)
			}
		}
	}
	return nil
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
	fmt.Printf("%s\nmodes: %q\nheader %d bytes\n", kind, f.Modes, n.Header)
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
