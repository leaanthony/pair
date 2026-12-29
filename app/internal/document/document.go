// Package document is a PAIR file being edited: its images, its modes, how it
// is packed, and every step back to how it was. It knows nothing of windows.
package document

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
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
	// maxWork limits how many are read to open one. The frames of a clip have most of
	// theirs in common, and take less memory than time.
	maxWork = 1 << 36
)

// Image is one entry of the file. Pics has a place for every mode, nil where
// the image has no picture for it yet.
type Image struct {
	ID   int
	Name string
	Pics []*Picture
	Clip *Clip // nil for a still. Pics are those of the first frame, or else
}

// Frames is how many pictures the image has for each mode.
func (im Image) Frames() int {
	if im.Clip == nil {
		return 1
	}
	return len(im.Clip.Frames)
}

// At are the image's pictures in a frame.
func (im Image) At(frame int) []*Picture {
	if im.Clip == nil {
		return im.Pics
	}
	return im.Clip.Frames[max(0, min(frame, len(im.Clip.Frames)-1))].Pics
}

// NameAt is what a frame of the image is called in a file.
func (im Image) NameAt(frame int) string {
	if im.Clip != nil {
		if all, err := im.Clip.names(im.Name); err == nil {
			return all[max(0, min(frame, len(all)-1))]
		}
	}
	return im.Name
}

// change does something to the pictures of every frame. do gets a copy of them.
func (im *Image) change(do func(frame int, pics []*Picture) []*Picture) error {
	if im.Clip == nil {
		im.Pics = do(0, im.Pics)
		return nil
	}
	c, err := im.Clip.with(do)
	if err == nil {
		im.Clip = c
	}
	return err
}

// settle has Pics and Clip agree.
func (im *Image) settle() {
	if im.Clip == nil {
		return
	}
	im.Pics = slices.Clone(im.Clip.Frames[0].Pics)
	if len(im.Clip.Frames) == 1 {
		im.Clip = nil // nothing moves in it
	}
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

// Fits says why some pictures are too much for the file, if they are.
func (s *State) Fits(pics ...*Picture) error {
	n := s.Pixels()
	for _, p := range pics {
		size := p.W * p.H
		if p.W > maxSide || p.H > maxSide || size > pair.DefaultMaxPixels {
			return errors.New("the picture is too large for a PAIR file")
		}
		if n += size; n > maxTotal {
			return errors.New("the file would hold more pixels than this app can edit")
		}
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

// Pixels is how many pixels all the pictures have. A clip is packed, and counts for the
// memory that it takes.
func (s *State) Pixels() int {
	n := 0
	for _, im := range s.Images {
		if im.Clip != nil {
			n += im.Clip.Size() / 4
			continue
		}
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
	for _, im := range next.Images {
		if im.Clip == nil {
			for _, p := range im.Pics {
				if p != nil {
					p.Fold()
				}
			}
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range next.Images {
		next.Images[i].settle()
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

// Put sets an image's picture for a mode; nil takes it out. A clip can lose all of its
// pictures for a mode in this way, but one picture can't take their place.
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
	if im.Clip != nil && p != nil {
		return fmt.Errorf("%s is a clip, and one picture can't take its place", Quoted(im.Name))
	}
	return im.change(func(_ int, pics []*Picture) []*Picture { pics[mode] = p; return pics })
}

// Use gives an image the pictures in one mode that it has in another.
func (s *State) Use(id, from, mode int) error {
	im, err := s.image(id)
	if err != nil {
		return err
	}
	if err := errors.Join(s.mode(from), s.mode(mode)); err != nil {
		return err
	}
	if im.Pics[from] == im.Pics[mode] {
		return ErrNoChange
	}
	return im.change(func(_ int, pics []*Picture) []*Picture { pics[mode] = pics[from]; return pics })
}

// Film sets how an image moves.
func (s *State) Film(id int, c *Clip) error {
	im, err := s.image(id)
	if err != nil {
		return err
	}
	if im.Clip == c {
		return ErrNoChange
	}
	im.Clip = c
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
	return s.each(func(pics []*Picture) []*Picture { return append(pics, nil) })
}

// each changes the pictures of every image, in every frame.
func (s *State) each(do func(pics []*Picture) []*Picture) error {
	for i := range s.Images {
		if err := s.Images[i].change(func(_ int, pics []*Picture) []*Picture { return do(pics) }); err != nil {
			return err
		}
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
	return s.each(func(pics []*Picture) []*Picture { return slices.Delete(pics, m, m+1) })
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
	return s.each(func(pics []*Picture) []*Picture {
		p := pics[m]
		return slices.Insert(slices.Delete(pics, m, m+1), to, p)
	})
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

// names are those of all the pictures in the file: one for each image, and more for a clip.
func (s *State) names() []string {
	out := make([]string, 0, len(s.Images))
	for _, im := range s.Images {
		if im.Clip != nil {
			if all, err := im.Clip.names(im.Name); err == nil {
				out = append(out, all...)
				continue
			}
		}
		for range im.Frames() {
			out = append(out, im.Name)
		}
	}
	return out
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
	names := s.names()
	if len(names) > MaxImages {
		if len(s.Images) < len(names) {
			add(0, -1, "The images and the frames of the clips are %d, and a file can hold %d", len(names), MaxImages)
		} else {
			add(0, -1, "There are more than %d images", MaxImages)
		}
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
	taken, clips, frames := map[string]bool{}, map[string][]string{}, map[int]bool{}
	var sizes [][2]int
	for _, im := range s.Images {
		own := names[len(sizes) : len(sizes)+im.Frames()]
		if im.Clip != nil && own[1] != im.Name {
			clips[im.Name] = []string{im.Name, own[len(own)-1]}
		}
		w, h := im.Size()
		for range own {
			sizes = append(sizes, [2]int{w, h})
		}
	}
	for _, c := range clipsOf(names, func(i int) (w, h int) { return sizes[i][0], sizes[i][1] }) {
		for _, i := range c.Frames[1:] {
			frames[i] = true
		}
	}
	// joins says whether a name is one for a later image of a clip that is there. That would
	// get another image, or be none any more.
	joins := func(name string) bool {
		ends := clips[name[:max(0, strings.LastIndexByte(name, '@'))]]
		if ends == nil {
			return false
		}
		all := pair.Clips(append(ends[:2:2], name))
		return len(all) != 1 || len(all[0].Frames) != 2
	}
	at := 0
	for _, im := range s.Images {
		own := names[at : at+im.Frames()]
		switch {
		case im.Name == "":
			add(im.ID, -1, "An image has no name")
		case slices.ContainsFunc(own, func(name string) bool { return taken[name] }):
			add(im.ID, -1, "Two images are called %s", Quoted(im.Name))
		case im.Clip != nil && own[1] == im.Name:
			add(im.ID, -1, "A clip can't be called %s", Quoted(im.Name))
		case im.Clip == nil && (frames[at] || joins(im.Name)):
			add(im.ID, -1, "%s is a name for a frame of a clip", Quoted(im.Name)) // it would come back as one
		}
		for _, name := range own {
			taken[name] = true
		}
		at += len(own)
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
