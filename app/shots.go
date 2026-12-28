package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/leaanthony/pair/app/internal/document"
)

// A hotkey takes a picture of the window in front, that window alone. After the theme was
// swapped, the next one finds the picture that it is the other mode of: the one with the
// same things in the same places.

// shot is a picture that was just taken.
type shot struct {
	of   aim
	pic  *document.Picture
	dark bool // the system was in its dark theme
}

const (
	restless = 1500 * time.Millisecond // how long to wait for a window that moves
	between  = 60 * time.Millisecond   // two pictures of one that may

	enough = .6 // of two pictures has to be the same, or they are not of the same thing
	small  = 12 // squares in which two of them differ are no more than a cursor
)

var (
	errNotAllowed = errors.New("PAIR Studio may not see other windows yet") // the system has to be asked first
	errNever      = errors.New("no picture was wanted after all")
)

// shoot takes a picture of the window in front, on the goroutine of the hotkey: it is of
// this moment, whatever the app's own window is doing. What is asked for meanwhile comes next.
func (s *studio) shoot() {
	if s.forClip() || !s.mine(s.everywhere("shoot")) {
		return
	}
	defer func() {
		next := s.next.Swap(nil)
		if s.eye.Unlock(); next != nil {
			(*next)()
		}
	}()
	turn := s.coming.add()
	c, err := s.snap()
	if err == nil {
		c = s.outwait(c)
	}
	s.post(func() {
		defer s.arrived(turn)
		if err != nil {
			s.missed(err)
			return
		}
		s.caught(c)
	})
}

// shootBoth takes the window in front as it is, swaps the system's theme, takes it again,
// and swaps back.
func (s *studio) shootBoth() {
	if s.forClip() || !s.mine(s.everywhere("both")) {
		return
	}
	defer s.eye.Unlock()
	turn := s.coming.add()
	first, err := s.snap()
	var second shot
	if err == nil {
		second, err = s.swapped(first)
	}
	s.post(func() {
		defer s.arrived(turn)
		if first.pic != nil {
			s.caught(first)
		}
		if err != nil {
			s.missed(err)
			return
		}
		s.caught(second)
	})
}

// snap is a picture of the window in front, once it rests.
func (s *studio) snap() (shot, error) {
	if !s.camera.allowed() {
		return shot{}, errNotAllowed
	}
	w, err := s.camera.front()
	if err != nil {
		return shot{}, err
	}
	p, err := s.rest(w)
	return shot{of: w, pic: p, dark: s.camera.dark()}, err
}

// rest takes pictures of a window until two in a row are the same. A theme fades in, and
// lists go on rolling for a moment. One that never rests is taken as it is.
func (s *studio) rest(w aim) (*document.Picture, error) {
	p, err := s.camera.take(w)
	if s.camera.chosen {
		return p, err
	}
	for start := time.Now(); err == nil && time.Since(start) < restless; {
		time.Sleep(between)
		was := p
		if p, err = s.camera.take(w); err == nil && was.Equal(p) {
			break
		}
	}
	return p, err
}

// swapped is a shot of the same window in the system's other theme.
func (s *studio) swapped(first shot) (shot, error) {
	if s.camera.setDark == nil {
		return shot{}, errors.New("the theme can't be swapped from here")
	}
	if err := s.camera.setDark(!first.dark); err != nil {
		return shot{}, err
	}
	s.ownTheme.Store(&first.dark)
	defer s.swapBack()
	c := shot{of: first.of, dark: !first.dark}
	for start := time.Now(); time.Since(start) < 2*restless; time.Sleep(between) {
		p, err := s.camera.take(c.of)
		if err != nil {
			return shot{}, err
		}
		if _, turned := lighter(first.pic, p, document.Alike(first.pic, p)); turned { // some apps never do
			break
		}
	}
	var err error
	if c.pic, err = s.rest(c.of); err != nil {
		return shot{}, err
	}
	c = s.lineUp(c, first.pic)
	if s.ownTheme.Load() == nil { // it was given back meanwhile, as nobody waits for this any more
		return shot{}, errNever
	}
	return c, nil
}

// lineUp goes on taking pictures of a window whose theme was just swapped until one lines up
// with the one in the other theme. A cursor may blink, and a page may build itself up again.
func (s *studio) lineUp(c shot, first *document.Picture) shot {
	// What still fades in is another picture each time, so one has to be seen twice. But
	// something in a window can move for ever. Then it is the best one since it began to.
	best, last, moving, near := document.Alike(first, c.pic), c.pic, (*document.Picture)(nil), document.Likeness{}
	start := time.Now()
	for better := start; len(best.Places) > 0 && !slices.Equal(best.Places, s.differ); {
		if t := time.Since(start); t > 2*restless || t > restless && time.Since(better) > restless/4 {
			break
		}
		time.Sleep(between)
		p, err := s.camera.take(c.of)
		if err != nil {
			break
		}
		l := document.Alike(first, p)
		switch {
		case last.Equal(p):
			if moving = nil; nearer(l, best) {
				c.pic, best, better = p, l, time.Now()
			}
		case moving == nil || nearer(l, near):
			moving, near, better = p, l, time.Now()
		}
		last = p
	}
	if moving != nil && nearer(near, best) {
		c.pic, best = moving, near
	}
	s.differ = best.Places
	return c
}

// nearer says that a picture of a window lines up better with one in the other theme than one
// before did: less of it does not, or as much, and it is more like it in all.
func nearer(l, than document.Likeness) bool {
	area := func(l document.Likeness) (n int) {
		for _, at := range l.Places {
			n += at.Dx() * at.Dy()
		}
		return n
	}
	a, b := area(l), area(than)
	return a < b || a == b && l.Closer(than)
}

// rests says whether two pictures of one size are the same in some places.
func rests(a, b *document.Picture, at []image.Rectangle) bool {
	p, q := a.Pix(), b.Pix()
	for _, r := range at {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			if from, to := (y*a.W+r.Min.X)*4, (y*a.W+r.Max.X)*4; !bytes.Equal(p[from:to], q[from:to]) {
				return false
			}
		}
	}
	return true
}

// mine says whether nobody else is taking a picture. If someone is, do comes after that, if it
// is a single one, which then does not wait for anything any more.
func (s *studio) mine(do func()) bool {
	if s.eye.TryLock() {
		s.next.Store(nil)
		return true
	}
	s.next.Store(&do)
	return false
}

// outwait has a cursor be as it is in the picture that a shot is the other mode of. But the
// window may show another page by now. So another picture of it counts only if the window then
// is as it was again: that comes and goes by itself.
func (s *studio) outwait(c shot) shot {
	q := s.other(c)
	if q == nil || s.camera.chosen {
		return c
	}
	was := document.Alike(q, c.pic)
	best, better, last := was, c.pic, c.pic
	if len(was.Places) == 0 || slices.Equal(was.Places, s.differ) {
		return c
	}
	for start := time.Now(); time.Since(start) < restless; {
		time.Sleep(between)
		p, err := s.camera.take(c.of)
		if err != nil || s.next.Load() != nil || p.W != q.W || p.H != q.H {
			return c
		}
		switch l := document.Alike(q, p); {
		case nearer(l, best) && rests(last, p, was.Places): // or it fades. Scroll bars may do that all the while
			best, better = l, p
		case better != c.pic && slices.Equal(l.Places, was.Places):
			c.pic, s.differ = better, best.Places
			return c
		}
		last = p
	}
	s.differ = was.Places
	return c
}

// other asks for the picture in the file that a shot will be the other mode of, if there is
// one. That thread may be busy, or not be there yet, and a picture does not depend on it.
func (s *studio) other(c shot) *document.Picture {
	got := make(chan []mate, 1)
	s.post(func() {
		if s.doc == nil {
			got <- nil
			return
		}
		all, _, _ := s.mates(s.doc.State(), c)
		got <- all
	})
	select {
	case all := <-got:
		if i, night, l := partner(all, c.pic, c.dark); i >= 0 && all[i].yields(night, l) {
			return all[i].pic
		}
	case <-time.After(restless):
	}
	return nil
}

// swapBack gives the system its own theme again, if it has the other one for a picture.
func (s *studio) swapBack() {
	if dark := s.ownTheme.Swap(nil); dark != nil {
		_ = s.camera.setDark(*dark)
	}
}

// lighter is how much brighter a picture is than another one of the same thing, and whether
// that makes them the same thing in light and in dark.
func lighter(a, b *document.Picture, l document.Likeness) (by float64, other bool) {
	by = a.Brightness() - b.Brightness()
	return by, math.Abs(by) > .25 || l.Other()
}

// landing is where a shot went.
type landing struct {
	id, mode int
	again    bool              // it was there already
	twin     bool              // the image has its other mode now,
	level    bool              // which looks the same,
	places   []image.Rectangle // or differs here in more than the colours
	resized  string            // it would be the other mode of this, but for its size,
	full     string            // or this, but that has both
	instead  shot              // what it replaces
	apart    string            // or where that is now
}

// caught puts a shot in the file that is open, or in a new one.
func (s *studio) caught(c shot) {
	doc, fresh := s.doc, s.doc == nil
	if fresh {
		doc = document.New("light", "dark")
	}
	if err := doc.State().Fits(c.pic); err != nil {
		s.missed(err)
		return
	}
	var at landing
	err := doc.Edit("Take Screenshot", func(st *document.State) (err error) {
		at, err = s.land(st, c)
		return err
	})
	if err != nil {
		s.missed(err)
		return
	}
	if at.again {
		s.toast.show("Nothing has changed", "That picture is there already.", "circle-check", "", nil)
		return
	}
	if fresh {
		s.show(doc)
	} else {
		s.follow(false)
	}
	s.taken[c.pic], s.last = c.dark, c
	if at.id == 0 { // a new image, which has its number only now
		at.id = s.now.Images[len(s.now.Images)-1].ID
	}
	s.choose(at.id)
	s.chooseMode(at.mode)
	s.landed(at)
}

// mate is a picture in a file that a shot can be the other mode of.
type mate struct {
	im, mode   int // whose it is
	pic        *document.Picture
	turned     bool // the system had its other theme then
	day, night seat // for a shot that turns out to be the light one, or the dark one
}

// seat is where a shot goes with a mate.
type seat struct {
	none bool              // there is none,
	pic  *document.Picture // or this one is there already,
	ours bool              // which was taken here, in the theme that the shot is in
}

func (m mate) seat(night bool) seat {
	if night {
		return m.night
	}
	return m.day
}

// yields says whether a shot that is so much like a mate could get its seat: it is free, or what
// is there was taken here, does not line up, and is no more like it. Someone takes that again,
// or it was of another page.
func (m mate) yields(night bool, l document.Likeness) bool {
	at := m.seat(night)
	if at.pic == nil || !at.ours {
		return at.pic == nil
	}
	was := document.Alike(m.pic, at.pic)
	return len(was.Places) > 0 && !was.Closer(l)
}

// mates are those of a shot. again says that it is there already, and resized is the image
// that it would go to, but for its size.
func (s *studio) mates(st *document.State, c shot) (all []mate, resized string, again bool) {
	light, dark := sides(st.Modes)
	if light < 0 && dark < 0 && len(st.Modes) > 0 { // modes of another kind
		return nil, "", false
	}
	for i, im := range st.Images {
		if im.Clip != nil {
			continue
		}
		free := func(m int) bool { return m < 0 || im.Pics[m] == nil }
		seatOf := func(m, mine, its int) seat {
			// It may turn out only now that the first one was not of the mode it is in.
			if free(mine) || mine == m && free(its) {
				return seat{}
			}
			was, known := s.taken[im.Pics[mine]]
			return seat{none: mine == m, pic: im.Pics[mine], ours: known && was == c.dark}
		}
		for m, q := range im.Pics {
			if q == nil {
				continue
			}
			was, known := s.taken[q]
			turned := known && was != c.dark
			if q.W != c.pic.W || q.H != c.pic.H {
				if q == s.last.pic && s.last.of == c.of && turned {
					resized = im.Name
				}
				continue
			}
			if !turned && q.Equal(c.pic) {
				return nil, "", true
			}
			all = append(all, mate{im: i, mode: m, pic: q, turned: turned, day: seatOf(m, light, dark), night: seatOf(m, dark, light)})
		}
	}
	return all, resized, false
}

// partner is the one of some pictures that another one is the other mode of, or -1, and whether
// that is for the dark. dark is whether the system is. That one may have its other mode already.
// Then there is none: the next best is another page.
func partner(all []mate, p *document.Picture, dark bool) (best int, night bool, like document.Likeness) {
	best = -1
	for i, q := range all {
		l := document.Alike(q.pic, p)
		by, other := lighter(q.pic, p, l)
		if l.Same() < enough || !other && !q.turned {
			continue // another thing, or the same thing in the same theme
		}
		its := by > 0
		if !other { // an app can look much the same in both
			its = dark
		}
		at := q.seat(its)
		if at.none {
			continue
		}
		if best < 0 || l.Closer(like) || at.pic == nil && all[best].seat(night).pic != nil && !like.Closer(l) {
			best, night, like = i, its, l
		}
	}
	return best, night, like
}

// land finds the place of a shot in a file, and puts it there.
func (s *studio) land(st *document.State, c shot) (landing, error) {
	if light, dark := sides(st.Modes); light < 0 && dark < 0 && len(st.Modes) > 0 {
		return s.landNew(st, c, s.mode)
	}
	all, resized, again := s.mates(st, c)
	if again {
		return landing{again: true}, document.ErrNoChange
	}
	best, night, l := partner(all, c.pic, c.dark)
	var full string
	if best >= 0 {
		if there := all[best].seat(night).pic; there != nil && (len(l.Places) > 0 || !all[best].yields(night, l)) {
			if hardly(there, c.pic) {
				full = st.Images[all[best].im].Name
			}
			best = -1
		}
	}
	if best < 0 {
		night = c.dark
		if b := c.pic.Brightness(); math.Abs(b-.5) > .1 { // an app can have a theme of its own
			night = b < .5
		}
		m, err := s.sideFor(st, night)
		if err != nil {
			return landing{}, err
		}
		at, err := s.landNew(st, c, m)
		at.resized, at.full = resized, full
		return at, err
	}
	m, err := s.sideFor(st, night)
	if err != nil {
		return landing{}, err
	}
	its := all[best]
	im := &st.Images[its.im]
	if its.mode == m {
		other, err := s.sideFor(st, !night)
		if err != nil {
			return landing{}, err
		}
		im.Pics[other] = its.pic
	}
	at := landing{id: im.ID, mode: m, twin: true, places: l.Places, level: its.pic.Equal(c.pic)}
	im.Pics[m] = c.pic
	if was := its.seat(night).pic; was != nil {
		at.instead, at.apart, err = s.makeWay(st, shot{of: c.of, pic: was, dark: c.dark}, c)
	}
	return at, err
}

// makeWay finds another place for a picture that had to go for a shot that lines up better,
// and says which image that is. If the two hardly differ, it gets none, and is gone.
func (s *studio) makeWay(st *document.State, was, c shot) (gone shot, apart string, err error) {
	all, _, _ := s.mates(st, was)
	if i, night, _ := partner(all, was.pic, was.dark); (i < 0 || all[i].seat(night).pic != nil) && hardly(was.pic, c.pic) {
		return was, "", nil
	}
	at, err := s.land(st, was) // which may have another one go
	if err != nil && !errors.Is(err, document.ErrNoChange) {
		return shot{}, "", err
	}
	if i := has(st, was.pic); i >= 0 {
		apart = st.Images[i].Name
	}
	return at.instead, apart, nil
}

// hardly says that two pictures in one theme differ in no more than a cursor, or something else
// that is as small. Someone took the same thing twice. If another button or tab is chosen, that
// is another page, however small it is.
func hardly(a, b *document.Picture) bool {
	l := document.Alike(a, b)
	return l.Moved == 0 && l.Unlike <= small
}

// has is the image that a picture is in, or -1.
func has(st *document.State, p *document.Picture) int {
	return slices.IndexFunc(st.Images, func(im document.Image) bool { return slices.Contains(im.Pics, p) })
}

func (s *studio) landNew(st *document.State, c shot, mode int) (landing, error) {
	if len(st.Images) >= document.MaxImages {
		return landing{}, errors.New("the file can't hold more images")
	}
	im := document.Image{Name: nameFor(st, c.of.app), Pics: make([]*document.Picture, len(st.Modes))}
	im.Pics[mode] = c.pic
	st.Images = append(st.Images, im)
	return landing{mode: mode}, nil
}

// sides are the modes for light and for dark, by their names, or -1.
func sides(modes []string) (light, dark int) {
	find := func(t tone) int {
		return slices.IndexFunc(modes, func(name string) bool { return byName(name) == t })
	}
	return find(daily), find(nightly)
}

// sideFor is the mode for light or for dark. A file that doesn't have it gets it.
func (s *studio) sideFor(st *document.State, night bool) (int, error) {
	light, dark := sides(st.Modes)
	m, name := light, "light"
	if night {
		m, name = dark, "dark"
	}
	if m >= 0 {
		return m, nil
	}
	return len(st.Modes), st.AddMode(name)
}

// nameFor is a name for a picture of an app, that no image has: safari, safari-2.
func nameFor(st *document.State, app string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(app) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			gap = b.Len() > 0
			continue
		}
		if gap {
			b.WriteByte('-')
		}
		gap = false
		b.WriteRune(r)
	}
	base := b.String()
	if base == "" {
		base = "window"
	}
	name := base
	for n := 2; slices.ContainsFunc(st.Images, func(im document.Image) bool { return im.Name == name }); n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	return name
}

// landed says what became of a shot, and what is next.
func (s *studio) landed(at landing) {
	i := s.now.Index(at.id)
	mode := s.modeName(at.mode)
	look := func() {
		s.front()
		s.choose(at.id)
		s.stage.mark(at.places)
	}
	switch {
	case at.twin && at.level:
		s.toast.show("It looks the same in both", document.Quoted(s.now.Images[i].Name)+" has light and dark now.", "circle-check", "", nil)
	case at.instead.pic != nil:
		s.toast.show("Light and dark line up", "This one replaces the "+mode+" one from before.", "circle-check", "Keep Both", func() { s.keepToo(at.instead, at.mode) })
	case at.apart != "":
		s.toast.show("Light and dark line up", "The "+mode+" one from before is in "+document.Quoted(at.apart)+" now.", "circle-check", "", nil)
	case at.twin && len(at.places) == 0:
		s.toast.show("Light and dark line up", document.Quoted(s.now.Images[i].Name)+" has both now.", "circle-check", "", nil)
	case at.twin:
		s.toast.show("They differ in "+count(len(at.places), "place"), "Besides the colours, that is.", "triangle-alert", "Show", look)
	case at.full != "":
		s.toast.show("Taken in "+mode, document.Quoted(at.full)+" has a "+mode+" one already, so this is a new image.", "camera", "", nil)
	case at.resized != "":
		s.toast.show("Not the same size", "The window was larger or smaller for "+document.Quoted(at.resized)+", so this is a new image.", "triangle-alert", "", nil)
	default:
		more := "It is in " + document.Quoted(s.title.Get()) + "."
		if _, _, open := s.twinless(at.id); open {
			more = "Swap the theme and take it again for the other one."
			if keys := s.keysFor("shoot"); keys != "" {
				more = "Swap the theme and press " + human(keys) + " again for the other one."
			}
		}
		s.toast.show("Taken in "+mode, more, "camera", "", nil)
	}
}

// keepToo brings back a picture that a better one has replaced, as an image of its own.
func (s *studio) keepToo(c shot, mode int) {
	if _, known := s.taken[c.pic]; !known || mode >= len(s.now.Modes) || has(s.now, c.pic) >= 0 {
		return // another file is open by now, or it was brought back
	}
	err := s.doc.Edit("Keep Both", func(st *document.State) error {
		_, err := s.landNew(st, c, mode)
		return err
	})
	if err != nil {
		s.missed(err)
		return
	}
	s.follow(false)
}

// twinless says whether an image waits for its picture in light or in dark.
func (s *studio) twinless(id int) (light, dark int, open bool) {
	light, dark = sides(s.now.Modes)
	i := s.now.Index(id)
	if i < 0 || light < 0 || dark < 0 {
		return light, dark, false
	}
	return light, dark, s.now.Images[i].Pics[light] == nil || s.now.Images[i].Pics[dark] == nil
}

// missed says why there is no picture.
func (s *studio) missed(err error) {
	switch {
	case errors.Is(err, errNever):
		return
	case errors.Is(err, errNotAllowed):
		s.toast.show("PAIR Studio can't see other windows yet", "The system lets it once you say so.", "eye-off", "Allow…", s.camera.ask)
		return
	}
	s.toast.show("No picture was taken", sentence(err), "circle-alert", "", nil)
}
