package main

import (
	"bytes"
	"errors"
	"image"
	"math"
	"slices"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
)

// A picture is of one window alone, or of what a screen shows. After the theme was swapped, the
// next one finds the picture that it is the other mode of: the one with the same things in the
// same places.

// shot is a picture that was just taken.
type shot struct {
	of   aim
	pic  *document.Picture
	dark bool // the system was in its dark theme
}

const (
	restless = 1500 * time.Millisecond // how long to wait for a window that moves
	between  = 60 * time.Millisecond   // two pictures of one that may
	settles  = 300 * time.Millisecond  // how long one has to look the same in a new theme, as a fade can stand still for a moment
)

var (
	errNotAllowed = errors.New("PAIR Studio may not see other windows yet") // the system has to be asked first
	errNever      = errors.New("no picture was wanted after all")
	errHangs      = errors.New("the app does not answer") // so its window stays as it is
)

// wish says in which themes something is to be taken.
type wish int

const (
	asItIs wish = iota
	inLight
	inDark
	inBoth
)

// anyWish is for both, where the theme can be swapped.
func (s *studio) anyWish() wish {
	if s.camera.setDark == nil {
		return asItIs
	}
	return inBoth
}

// looks says whether a shot has the theme that is wanted: from the system, or one of its own.
func looks(c shot, night bool) bool { return c.dark == night || c.night() == night }

// night says whether a shot is of the dark theme. An app can have one of its own. But a part of a
// window or of a screen can be dark in the light theme, too.
func (c shot) night() bool {
	if b := c.pic.Brightness(); !c.of.part && math.Abs(b-.5) > .1 {
		return b < .5
	}
	return c.dark
}

// shoot takes a picture of a window, or of the one in front, on the goroutine of the hotkey: it
// is of this moment, whatever the app's own window is doing. What is asked for meanwhile comes
// next.
func (s *studio) shoot(of aim, in wish) {
	if s.forClip() || !s.mine(func() { s.shoot(of, in) }) {
		return
	}
	defer func() {
		next := s.next.Swap(nil)
		if s.eye.Unlock(); next != nil && !mayQuit.Load() {
			(*next)()
		}
	}()
	turn := s.coming.add()
	c, err := s.snap(of)
	switch {
	case err != nil:
	case (in == inLight || in == inDark) && s.camera.setDark != nil && !looks(c, in == inDark):
		c, err = s.swapped(c)
	default:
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

// shootBoth takes a window as it is, or the one in front, swaps the system's theme, takes it
// again, and swaps back.
func (s *studio) shootBoth(of aim) {
	if s.forClip() || !s.mine(func() { s.shootBoth(of) }) {
		return
	}
	defer s.eye.Unlock()
	turn := s.coming.add()
	first, err := s.snap(of)
	var second shot
	if err == nil {
		second, err = s.swapped(first)
	}
	s.post(func() {
		defer s.arrived(turn)
		if err == nil && first.pic.W == second.pic.W && first.pic.H == second.pic.H {
			s.caught(first, second)
			return
		}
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

// snap is a picture of a window, or of the one in front, once it rests.
func (s *studio) snap(w aim) (shot, error) {
	if !s.camera.allowed() {
		return shot{}, errNotAllowed
	}
	if w.none() {
		var err error
		if w, err = s.camera.front(""); err != nil {
			return shot{}, err
		}
	}
	p, _, err := s.rest(w, restless, 0)
	return shot{of: w, pic: p, dark: s.camera.dark()}, err
}

// rest takes pictures of something until two in a row are the same, and it has been so for some
// time. A theme fades in, and lists go on rolling for a moment. What never rests is taken as it
// is after a while.
func (s *studio) rest(w aim, while, still time.Duration) (p *document.Picture, calm bool, err error) {
	p, err = s.camera.take(w)
	if s.camera.chosen {
		return p, true, err
	}
	start := time.Now()
	for since := start; !calm && err == nil && time.Since(start) < while; {
		time.Sleep(between)
		was := p
		if p, err = s.camera.take(w); err != nil {
			break
		}
		same := was.Equal(p)
		if !same && !document.Steady(was, p) { // or a cursor blinks
			since = time.Now()
		}
		calm = same && time.Since(since) >= still
	}
	return p, calm, err
}

// turnTheme swaps the system's theme, and waits for a window to follow. It says since when the desktop
// has the other one, and whether the window has. swapBack is the way back.
func (s *studio) turnTheme(first shot) (since time.Time, other bool, err error) {
	if s.camera.setDark == nil {
		return since, false, errors.New("the theme can't be swapped from here")
	}
	if err := s.setTheme(!first.dark, first.dark); err != nil {
		return since, false, err
	}
	since = time.Now()
	if first.of.mixed {
		err := s.repainted(first, since)
		return since, err == nil, err
	}
	for last := (*document.Picture)(nil); ; time.Sleep(between) {
		p, err := s.camera.take(first.of)
		if err != nil {
			return since, false, err
		}
		if _, other := lighter(first.pic, p, document.Alike(first.pic, p)); other {
			return since, true, nil
		}
		// Some apps never do. One that has rested for so long has no other theme.
		if t := time.Since(since); t > 2*restless || t > restless && last != nil && last.Equal(p) {
			return since, false, nil
		}
		last = p
	}
}

// repainted waits for a screen to be in the theme that it was just given. Each app there takes its
// own time for that. So something has to change, and then all of it to rest for a while.
func (s *studio) repainted(first shot, since time.Time) error {
	last, still, changed := first.pic, since, false
	for ; ; time.Sleep(between) {
		p, err := s.camera.take(first.of)
		if err != nil {
			return err
		}
		if !document.Steady(last, p) { // or a cursor blinks
			last, still, changed = p, time.Now(), true
		}
		if t := time.Since(since); t > 2*restless || time.Since(still) > restless/3 && (changed || t > restless) {
			return nil
		}
	}
}

// turnTo has the system's theme be the one that a window, or the one in front, is wanted in,
// unless that looks so already.
func (s *studio) turnTo(of aim, night bool) error {
	c, err := s.snap(of)
	if err != nil || looks(c, night) {
		return err
	}
	if _, _, err = s.turnTheme(c); err == nil && !c.of.mixed { // or a clip begins with the end of a fade
		_, _, err = s.rest(c.of, restless, settles)
	}
	return err
}

// swapped is a shot of the same window in the system's other theme.
func (s *studio) swapped(first shot) (shot, error) {
	defer s.swapBack()
	start, _, err := s.turnTheme(first)
	if err != nil {
		return shot{}, err
	}
	while := min(restless, 2*restless-time.Since(start))
	if first.of.mixed { // it has rested
		while = 0
	}
	p, calm, err := s.rest(first.of, while, settles)
	if err != nil {
		return shot{}, err
	}
	c := shot{of: first.of, pic: p, dark: !first.dark}
	if !c.of.mixed { // where not everything is to line up
		c = s.lineUp(c, first.pic, calm, start)
	}
	if s.ownTheme.Load() == nil { // it was given back meanwhile, as nobody waits for this any more
		return shot{}, errNever
	}
	return c, nil
}

// lineUp goes on taking pictures of a window whose theme was just swapped until one lines up
// with the one in the other theme. A cursor may blink, and a page may build itself up again.
// calm says that the window did rest, and since when the whole desktop has had the other theme,
// which is not to be for long.
func (s *studio) lineUp(c shot, first *document.Picture, calm bool, since time.Time) shot {
	// What still fades in is another picture each time, so one has to be seen twice. But
	// something in a window can move for ever. Then it is the best one since it began to.
	best, last, moving, near := document.Alike(first, c.pic), c.pic, (*document.Picture)(nil), document.Likeness{}
	was, start := best, time.Now()
	for better := start; len(best.Places) > 0 && !s.knows(first, best.Places); {
		if time.Since(since) > 2*restless || time.Since(start) > restless && time.Since(better) > restless/4 {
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
		case calm && !document.Steady(last, p, slices.Concat(was.Places, l.Places)...):
			// More of it changes than what does not line up, so something fades in. Until now it
			// was not all there.
			moving, better = nil, time.Now()
		case moving == nil || nearer(l, near):
			moving, near, better = p, l, time.Now()
		}
		last, was = p, l
	}
	if moving != nil && nearer(near, best) {
		c.pic, best = moving, near
	}
	s.differ = differing{first, best.Places}
	return c
}

// differing is a thing that is not the same in light and in dark in some places, however long
// one waits.
type differing struct {
	pic    *document.Picture
	places []image.Rectangle
}

// knows says that the last thing was not the same in just these places either. Each page of an
// app can have a sun in light, and a moon in dark. But someone may take the same page again to
// put that right.
func (s *studio) knows(pic *document.Picture, places []image.Rectangle) bool {
	return s.differ.pic != nil && slices.Equal(places, s.differ.places) && !document.Steady(pic, s.differ.pic)
}

// nearer says that a picture of a window lines up better with one in the other theme than one
// before did: less of it does not, or as much, and it is more like it in all.
func nearer(l, than document.Likeness) bool {
	a, b := area(l.Places), area(than.Places)
	return a < b || a == b && l.Closer(than)
}

// without is the places that are not among some others any more.
func without(places, left []image.Rectangle) (gone []image.Rectangle) {
	for _, r := range places {
		if !slices.ContainsFunc(left, r.Overlaps) {
			gone = append(gone, r)
		}
	}
	return gone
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

// outwait has a cursor be as it is in the picture that a shot is the other mode of. The window
// may show another page by now. So another picture of it counts only if no more than a cursor is
// different, or if the window then is as it was again: that comes and goes by itself. Something
// that still moves, such as a scroll bar that fades away, gets twice the time.
func (s *studio) outwait(c shot) shot {
	if c.of.mixed {
		return c
	}
	q := s.other(c)
	if q == nil || s.camera.chosen {
		return c
	}
	was := document.Alike(q, c.pic)
	best, better, last := was, (*document.Picture)(nil), c.pic
	start, moved, ever := time.Now(), time.Time{}, slices.Clone(was.Places)
	for len(was.Places) > 0 && !s.knows(q, was.Places) {
		if t := time.Since(start); t > 2*restless || t > restless && time.Since(moved) > restless/4 {
			break
		}
		time.Sleep(between)
		p, err := s.camera.take(c.of)
		if err != nil || s.next.Load() != nil || p.W != q.W || p.H != q.H {
			return c
		}
		if !rests(last, p, was.Places) {
			moved = time.Now()
		}
		l := document.Alike(q, p)
		for _, r := range l.Places {
			if !slices.Contains(ever, r) {
				ever = append(ever, r)
			}
		}
		again := without(was.Places, best.Places) // what came right, or all, if that is only smaller now
		if len(again) == 0 {
			again = was.Places
		}
		switch {
		case better != nil && rests(c.pic, p, again):
			c.pic, was = better, best
			s.differ = differing{q, was.Places}
			return c
		case !nearer(l, best) || !rests(last, p, without(ever, l.Places)): // it still fades
		case document.Steady(c.pic, p):
			c.pic, was, best, better = p, l, l, nil
		case document.Steady(c.pic, p, was.Places...):
			best, better = l, p
		}
		last = p
	}
	s.differ = differing{q, was.Places}
	return c
}

// other asks for the picture in the file that a shot can be the other mode of, if there is
// one. That thread may be busy, or not be there yet, and a picture does not depend on it.
func (s *studio) other(c shot) *document.Picture {
	got := make(chan []mate, 1)
	s.post(func() {
		if s.doc == nil {
			got <- nil
			return
		}
		all, _ := s.mates(s.doc.State(), c)
		got <- all
	})
	select {
	case all := <-got:
		if i, night, l := partner(all, c); i >= 0 {
			if _, later := all[i].gets(night, l); later {
				return all[i].pic
			}
		}
	case <-time.After(restless):
	}
	return nil
}

// setTheme gives the system the other theme, and remembers its own. As the app ends it does not.
func (s *studio) setTheme(dark, own bool) error {
	s.swaps.Lock()
	defer s.swaps.Unlock()
	if mayQuit.Load() {
		return errNever
	}
	if err := s.camera.setDark(dark); err != nil {
		return err
	}
	s.ownTheme.CompareAndSwap(nil, &own)
	return nil
}

// swapBack gives the system its own theme again, if it has the other one for a picture.
func (s *studio) swapBack() {
	s.swaps.Lock()
	defer s.swaps.Unlock()
	if dark := s.ownTheme.Swap(nil); dark != nil {
		_ = s.camera.setDark(*dark)
	}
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
