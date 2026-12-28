// Package document is a PAIR file being edited: its images, its modes, how it
// is packed, and every step back to how it was. It knows nothing of windows.
package document

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/leaanthony/pair"
)

// The format's own limits (docs/specification.md).
const (
	MaxModes  = 16
	MaxImages = 16384
	maxName   = 1 << 12
	maxSide   = 1 << 16
	// maxTotal limits the pixels of a whole open file, because a small file can
	// describe pictures that no computer has the memory for.
	maxTotal = 1 << 30
)

// Picture is one image in one mode. It never changes: an edit puts another in
// its place, so undo needs to keep no copies.
type Picture struct {
	W, H  int
	Pix   []byte            // RGBA, straight alpha, in Space
	Space *pair.ColourSpace // nil for sRGB
	// Profile is set when the PNG had colour information that PAIR cannot use,
	// so its colours are taken as sRGB.
	Profile bool

	file   atomic.Int64 // the size of the PNG it came from, or 0 if that is not known yet
	size   sync.Once
	opaque sync.Once
	solid  bool
}

// PNGSize is the size of the PNG the picture came from. If it came from a PAIR
// file, it is the size of the PNG it would make.
func (p *Picture) PNGSize() int64 {
	p.size.Do(func() {
		if p.file.Load() == 0 {
			var n counter
			_ = png.Encode(&n, p.raw())
			p.file.Store(int64(n))
		}
	})
	return p.file.Load()
}

// KnownPNGSize is PNGSize if that has been worked out, which takes time, or else 0.
func (p *Picture) KnownPNGSize() int64 { return p.file.Load() }

type counter int64

func (c *counter) Write(b []byte) (int, error) { *c += counter(len(b)); return len(b), nil }

// Opaque says that no pixel lets anything through.
func (p *Picture) Opaque() bool {
	p.opaque.Do(func() {
		p.solid = true
		for i := 3; i < len(p.Pix); i += 4 {
			if p.Pix[i] != 255 {
				p.solid = false
				return
			}
		}
	})
	return p.solid
}

func (p *Picture) raw() *image.NRGBA {
	return &image.NRGBA{Pix: p.Pix, Stride: p.W * 4, Rect: image.Rect(0, 0, p.W, p.H)}
}

// Show is the picture in sRGB, for a screen. The stored values stay as they are.
func (p *Picture) Show() *image.NRGBA {
	if p.Space == nil {
		return p.raw()
	}
	im := p.raw()
	im.Pix = slices.Clone(im.Pix)
	p.Space.ToSRGB(im.Pix)
	return im
}

// Image is one entry of the file. Pics has a place for every mode, nil where
// the image has no picture for it yet.
type Image struct {
	ID   int
	Name string
	Pics []*Picture
}

// Size is the size of the image's first picture.
func (im Image) Size() (w, h int) {
	for _, p := range im.Pics {
		if p != nil {
			return p.W, p.H
		}
	}
	return 0, 0
}

// State is everything a file holds, and how it is packed. A State that a
// Document gave out never changes.
type State struct {
	Modes  []string
	Images []Image
	Depth  int
	Colour pair.Policy
}

func (s *State) clone() *State {
	c := *s
	c.Modes = slices.Clone(s.Modes)
	c.Images = slices.Clone(s.Images)
	for i := range c.Images {
		c.Images[i].Pics = slices.Clone(c.Images[i].Pics)
	}
	return &c
}

// Fits says why a picture is too much for the file, if it is.
func (s *State) Fits(p *Picture) error {
	switch size := p.W * p.H; {
	case p.W > maxSide || p.H > maxSide || size > pair.DefaultMaxPixels:
		return errors.New("the picture is too large for a PAIR file")
	case s.Pixels()+size > maxTotal:
		return errors.New("the file would hold more pixels than this app can edit")
	}
	return nil
}

// Index is the place of the image with an ID, or -1.
func (s *State) Index(id int) int {
	return slices.IndexFunc(s.Images, func(im Image) bool { return im.ID == id })
}

// Picture is an image in a mode, or nil.
func (s *State) Picture(id, mode int) *Picture {
	i := s.Index(id)
	if i < 0 || mode < 0 || mode >= len(s.Images[i].Pics) {
		return nil
	}
	return s.Images[i].Pics[mode]
}

// Pixels is how many pixels all the pictures have.
func (s *State) Pixels() int {
	n := 0
	for _, im := range s.Images {
		for _, p := range im.Pics {
			if p != nil {
				n += p.W * p.H
			}
		}
	}
	return n
}

type step struct {
	label string
	state *State
}

// Document is a file being edited. It is safe for concurrent use.
type Document struct {
	// changing is held for the whole of a change, and mu only while the fields are
	// read or set, so that a change can look at the document it is changing.
	changing   sync.Mutex
	mu         sync.Mutex
	state      *State
	saved      *State
	path       string
	stamp      stamp // of the file at path, as it was when it was opened or saved
	undo, redo []step
	ids        int
}

// New is a document with modes and no images.
func New(modes ...string) *Document {
	s := &State{Modes: modes, Depth: pair.DefaultDepth, Colour: pair.Auto}
	return &Document{state: s, saved: s}
}

// State is the document as it is now.
func (d *Document) State() *State {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state
}

// Path is the file the document was opened from or saved to, or "".
func (d *Document) Path() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.path
}

// Dirty says that the document has changes that are in no file. Undoing them
// all makes it clean again.
func (d *Document) Dirty() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state != d.saved
}

// Saved records that state is in the file at path. The document may have
// moved on since that state.
func (d *Document) Saved(state *State, path string) {
	at, _ := stampOf(path)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.saved, d.path, d.stamp = state, path, at
}

// ErrNoChange is what an edit returns when it leaves everything as it was. The
// document then records no step.
var ErrNoChange = errors.New("nothing changed")

// Edit changes the document in one step, which Undo takes back. If change
// returns an error, the document stays as it was.
func (d *Document) Edit(label string, change func(*State) error) error {
	d.changing.Lock()
	defer d.changing.Unlock()
	next := d.State().clone()
	if err := change(next); err != nil {
		if errors.Is(err, ErrNoChange) {
			return nil
		}
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range next.Images {
		if next.Images[i].ID == 0 {
			d.ids++
			next.Images[i].ID = d.ids
		}
	}
	d.undo = append(d.undo, step{label, d.state})
	d.redo = nil
	d.state = next
	return nil
}

// Undo takes back the last step, and names it.
func (d *Document) Undo() (label string, ok bool) { return d.travel(&d.undo, &d.redo) }

// Redo does again the last step taken back.
func (d *Document) Redo() (label string, ok bool) { return d.travel(&d.redo, &d.undo) }

func (d *Document) travel(from, to *[]step) (string, bool) {
	d.changing.Lock()
	defer d.changing.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	n := len(*from)
	if n == 0 {
		return "", false
	}
	s := (*from)[n-1]
	*from = (*from)[:n-1]
	*to = append(*to, step{s.label, d.state})
	d.state = s.state
	return s.label, true
}

// Steps names what Undo and Redo would do, "" for nothing.
func (d *Document) Steps() (undo, redo string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if n := len(d.undo); n > 0 {
		undo = d.undo[n-1].label
	}
	if n := len(d.redo); n > 0 {
		redo = d.redo[n-1].label
	}
	return
}

// What follows changes a State inside Edit.

func (s *State) image(id int) (*Image, error) {
	if i := s.Index(id); i >= 0 {
		return &s.Images[i], nil
	}
	return nil, errors.New("that image is no longer in the file")
}

func (s *State) mode(m int) error {
	if m < 0 || m >= len(s.Modes) {
		return errors.New("that mode is no longer in the file")
	}
	return nil
}

// Remove takes an image out.
func (s *State) Remove(id int) error {
	i := s.Index(id)
	if i < 0 {
		return ErrNoChange
	}
	s.Images = slices.Delete(s.Images, i, i+1)
	return nil
}

// Rename names an image. Another image must not have the name.
func (s *State) Rename(id int, name string) error {
	im, err := s.image(id)
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	switch {
	case name == im.Name:
		return ErrNoChange
	case name == "":
		return errors.New("an image needs a name")
	case len(name) > maxName:
		return errors.New("that name is too long")
	case slices.ContainsFunc(s.Images, func(o Image) bool { return o.Name == name }):
		return fmt.Errorf("there is already an image called %s", Quoted(name))
	}
	im.Name = name
	return nil
}

// Move puts an image at a place in the order.
func (s *State) Move(id, to int) error {
	i := s.Index(id)
	if i < 0 {
		return ErrNoChange
	}
	to = max(0, min(to, len(s.Images)-1))
	if to == i {
		return ErrNoChange
	}
	im := s.Images[i]
	s.Images = slices.Insert(slices.Delete(s.Images, i, i+1), to, im)
	return nil
}

// Put sets an image's picture for a mode; nil takes it out.
func (s *State) Put(id, mode int, p *Picture) error {
	im, err := s.image(id)
	if err != nil {
		return err
	}
	if err := s.mode(mode); err != nil {
		return err
	}
	if im.Pics[mode] == p {
		return ErrNoChange
	}
	im.Pics[mode] = p
	return nil
}

func (s *State) checkMode(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", errors.New("a mode needs a name")
	case len(name) > maxName:
		return "", errors.New("that name is too long")
	case slices.Contains(s.Modes, name):
		return "", fmt.Errorf("there is already a mode called %s", Quoted(name))
	}
	return name, nil
}

// AddMode adds a mode at the end, with no pictures yet.
func (s *State) AddMode(name string) error {
	name, err := s.checkMode(name)
	if err != nil {
		return err
	}
	if len(s.Modes) >= MaxModes {
		return fmt.Errorf("a PAIR file can have at most %d modes", MaxModes)
	}
	s.Modes = append(s.Modes, name)
	for i := range s.Images {
		s.Images[i].Pics = append(s.Images[i].Pics, nil)
	}
	return nil
}

// RenameMode names a mode.
func (s *State) RenameMode(m int, name string) error {
	if err := s.mode(m); err != nil {
		return err
	}
	if strings.TrimSpace(name) == s.Modes[m] {
		return ErrNoChange
	}
	name, err := s.checkMode(name)
	if err != nil {
		return err
	}
	s.Modes[m] = name
	return nil
}

// RemoveMode takes out a mode, with every image's picture for it.
func (s *State) RemoveMode(m int) error {
	if err := s.mode(m); err != nil {
		return err
	}
	if len(s.Modes) == 1 {
		return errors.New("a PAIR file needs at least one mode")
	}
	s.Modes = slices.Delete(s.Modes, m, m+1)
	for i := range s.Images {
		s.Images[i].Pics = slices.Delete(s.Images[i].Pics, m, m+1)
	}
	return nil
}

// MoveMode puts a mode at a place in the order.
func (s *State) MoveMode(m, to int) error {
	if err := s.mode(m); err != nil {
		return err
	}
	to = max(0, min(to, len(s.Modes)-1))
	if to == m {
		return ErrNoChange
	}
	name := s.Modes[m]
	s.Modes = slices.Insert(slices.Delete(s.Modes, m, m+1), to, name)
	for i := range s.Images {
		p := s.Images[i].Pics[m]
		s.Images[i].Pics = slices.Insert(slices.Delete(s.Images[i].Pics, m, m+1), to, p)
	}
	return nil
}

// Problem is a reason that the document cannot be saved yet.
type Problem struct {
	Image int // the ID of the image it is about, or 0
	Mode  int // the mode it is about, or -1
	Text  string
}

// Quoted is a name to put in a sentence: in quotes, and no longer than can be read at a
// glance.
func Quoted(name string) string {
	r := []rune(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, name))
	if len(r) > 48 {
		r = append(r[:47:47], '…')
	}
	return "“" + string(r) + "”"
}

// Problems lists what stops the document from being a PAIR file.
func (s *State) Problems() []Problem {
	var out []Problem
	add := func(image, mode int, format string, args ...any) {
		out = append(out, Problem{image, mode, fmt.Sprintf(format, args...)})
	}
	if len(s.Images) == 0 {
		add(0, -1, "There are no images yet")
		return out
	}
	if len(s.Images) > MaxImages {
		add(0, -1, "There are more than %d images", MaxImages)
	}
	if len(s.Modes) > MaxModes {
		add(0, -1, "There are more than %d modes", MaxModes)
	}
	modes := map[string]bool{}
	for m, name := range s.Modes {
		if name == "" {
			add(0, m, "Mode %d has no name", m+1)
		} else if modes[name] {
			add(0, m, "Two modes are called %s", Quoted(name))
		}
		modes[name] = true
	}
	names := map[string]bool{}
	for _, im := range s.Images {
		if im.Name == "" {
			add(im.ID, -1, "An image has no name")
		} else if names[im.Name] {
			add(im.ID, -1, "Two images are called %s", Quoted(im.Name))
		}
		names[im.Name] = true
		w, h := im.Size()
		if w > maxSide || h > maxSide || w*h > pair.DefaultMaxPixels {
			add(im.ID, -1, "%s is too large for a PAIR file", Quoted(im.Name))
		}
		for m, p := range im.Pics {
			switch {
			case p == nil:
				add(im.ID, m, "%s has no %s picture", Quoted(im.Name), s.Modes[m])
			case p.W != w || p.H != h:
				add(im.ID, m, "%s is %d × %d in %s, not %d × %d", Quoted(im.Name), p.W, p.H, s.Modes[m], w, h)
			}
		}
	}
	return out
}
