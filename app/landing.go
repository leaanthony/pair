package main

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/leaanthony/pair/app/internal/document"
)

// A shot goes to the picture that it is the other mode of: the one with the same things in the
// same places. One that is there already, but for a cursor, is not put there again. If another
// one has its place that is less like it, that one has to go: to an image of its own, or away,
// if only a cursor was different. Nothing else is ever lost.

const enough = .6 // of two pictures has to be the same, or they are not of the same thing

var errFull = errors.New("the file can't hold more images")

// landing is where a shot went, or two that belong together.
type landing struct {
	id, mode int
	again    bool                         // it was there already,
	close    bool                         // but for a cursor
	twin     bool                         // the image has its other mode now,
	level    bool                         // which looks the same,
	places   []image.Rectangle            // or differs here in more than the colours
	resized  string                       // it would be the other mode of this, but for its size,
	full     string                       // or this, but that has both
	gone     []string                     // the modes of those from before that are gone
	apart    string                       // the image that one from before is in now,
	whose    string                       // and its mode
	spare    map[string]*document.Picture // what is not in the file, but could be, by its modes
}

// caught puts a shot in the file that is open, or in a new one, or two that belong together.
func (s *studio) caught(shots ...shot) {
	doc, fresh := s.doc, s.doc == nil
	if fresh {
		doc = document.New("light", "dark")
	}
	var pics []*document.Picture
	for _, c := range shots {
		pics = append(pics, c.pic)
	}
	at, err := landing{}, doc.State().Fits(pics...)
	if err == nil {
		at, err = s.lands(doc, shots...)
	}
	if err != nil {
		s.missed(err)
		return
	}
	if shots[0].of.mixed { // where light and dark may well differ, as in the picture behind the windows
		at.places = nil
	}
	if at.again {
		s.unchanged(at, shots)
		return
	}
	if fresh {
		s.show(doc)
	} else {
		s.follow(false)
	}
	for _, c := range shots {
		s.taken[c.pic], s.last = c.dark, c
	}
	if at.id == 0 { // a new image, which has its number only now
		at.id = s.now.Images[len(s.now.Images)-1].ID
	}
	s.choose(at.id)
	s.chooseMode(at.mode)
	s.landed(at, shots)
}

// lands finds the place of a shot in a file, or of two, and puts them there.
func (s *studio) lands(doc *document.Document, shots ...shot) (at landing, err error) {
	err = doc.Edit("Take Screenshot", func(st *document.State) (err error) {
		if len(shots) == 2 {
			at, err = s.landBoth(st, shots[0], shots[1])
		} else {
			at, err = s.land(st, shots[0])
		}
		return err
	})
	return at, err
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
	ours bool              // which may go for a better one
}

func (m mate) seat(night bool) seat {
	if night {
		return m.night
	}
	return m.day
}

// gets says whether a shot that is so much like a mate gets its seat, and whether it could once
// it lines up. The seat is free, or what is there may go, and does not line up. Then someone
// takes that again, or it was of another page, and the shot is more like the mate.
func (m mate) gets(night bool, l document.Likeness) (now, later bool) {
	at := m.seat(night)
	if at.pic == nil || !at.ours {
		return at.pic == nil, at.pic == nil
	}
	return better(l, document.Alike(m.pic, at.pic))
}

// better says whether two pictures belong together more than two others, which do not line up,
// and whether they could once a cursor is right.
func better(l, than document.Likeness) (now, later bool) {
	if len(than.Places) == 0 || l.Moved > than.Moved {
		return false, false
	}
	now = len(l.Places) == 0 || l.Closer(than)
	return now, now || area(l.Places) <= area(than.Places)
}

// area is how much some places cover.
func area(places []image.Rectangle) (n int) {
	for _, at := range places {
		n += at.Dx() * at.Dy()
	}
	return n
}

// there finds a shot in a file, and says whether every pixel of it is the same. If not, no more
// than a cursor or a scroll bar is different. im is -1 if it is not there.
func (s *studio) there(st *document.State, c shot) (im, mode int, exact bool) {
	im = -1
	for i, in := range st.Images {
		if in.Clip != nil {
			continue
		}
		for m, p := range in.Pics {
			if p == nil || p.W != c.pic.W || p.H != c.pic.H {
				continue
			}
			if was, known := s.taken[p]; known && was != c.dark { // it can look the same in both
				continue
			}
			if p.Equal(c.pic) {
				return i, m, true
			}
			if im < 0 && document.Steady(p, c.pic) {
				im, mode = i, m
			}
		}
	}
	return im, mode, false
}

// ours says that a picture may go for a shot: it was taken here in the same theme, or it is the
// same but for a cursor.
func (s *studio) ours(p *document.Picture, c shot) bool {
	if was, known := s.taken[p]; known {
		return was == c.dark
	}
	return document.Steady(p, c.pic)
}

// mates are those of a shot. resized is the image that it would go to, but for its size.
func (s *studio) mates(st *document.State, c shot) (all []mate, resized string) {
	if ofAnotherKind(st.Modes) {
		return nil, ""
	}
	light, dark := sides(st.Modes)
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
			// Nobody knows which of two pictures of a screen is the better one.
			return seat{none: mine == m || c.of.mixed, pic: im.Pics[mine], ours: s.ours(im.Pics[mine], c)}
		}
		for m, q := range im.Pics {
			if q == nil {
				continue
			}
			was, known := s.taken[q]
			turned := known && was != c.dark
			if q.W != c.pic.W || q.H != c.pic.H {
				if q == s.last.pic && s.last.of.same(c.of) && turned {
					resized = im.Name
				}
				continue
			}
			all = append(all, mate{im: i, mode: m, pic: q, turned: turned, day: seatOf(m, light, dark), night: seatOf(m, dark, light)})
		}
	}
	return all, resized
}

// partner is the one of some pictures that a shot is the other mode of, or -1, and whether the shot
// is for the dark. That one may have its other mode already. Then there is none: the next best is
// another page.
func partner(all []mate, c shot) (best int, night bool, like document.Likeness) {
	best = -1
	for i, q := range all {
		l := document.Alike(q.pic, c.pic)
		by, other := lighter(q.pic, c.pic, l)
		other = other && !c.of.mixed
		if l.Same() < enough || !other && !q.turned {
			continue // another thing, or the same thing in the same theme
		}
		its := by > 0
		if !other || c.of.part { // an app can look much the same in both
			its = c.dark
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

// lighter is how much brighter a picture is than another one of the same thing, and whether
// that makes them the same thing in light and in dark.
func lighter(a, b *document.Picture, l document.Likeness) (by float64, other bool) {
	by = a.Brightness() - b.Brightness()
	return by, math.Abs(by) > .25 || l.Other()
}

func (s *studio) land(st *document.State, c shot) (landing, error) {
	if ofAnotherKind(st.Modes) {
		return landing{mode: s.mode}, s.landNew(st, c, s.mode)
	}
	same, mode, exact := s.there(st, c)
	if exact {
		return landing{id: st.Images[same].ID, again: true, places: differs(st, same)}, document.ErrNoChange
	}
	all, resized := s.mates(st, c)
	best, night, l := partner(all, c)
	gets := false
	if best >= 0 {
		gets, _ = all[best].gets(night, l)
	}
	if same >= 0 {
		if old := differs(st, same); !gets || area(l.Places) > area(old) { // it is better where it is
			spare := map[string]*document.Picture{st.Modes[mode]: c.pic}
			return landing{id: st.Images[same].ID, again: true, close: true, spare: spare, places: old}, document.ErrNoChange
		}
	}
	if !gets {
		at := landing{resized: resized}
		if best >= 0 && len(l.Places) == 0 {
			at.full = st.Images[all[best].im].Name
		} else {
			night = c.night()
		}
		var err error
		if at.mode, err = s.sideFor(st, night); err != nil {
			return landing{}, err
		}
		return at, s.landNew(st, c, at.mode)
	}
	with := all[best]
	at := landing{id: st.Images[with.im].ID, twin: true, places: l.Places, level: with.pic.Equal(c.pic)}
	was, spare := with.seat(night).pic, picsOf(st, with.im)
	var err error
	if at.mode, err = s.sit(st, with, night, c.pic); err != nil || was == nil {
		return at, err
	}
	at.spare = spare
	return at, s.makeWay(st, shot{of: c.of, pic: was, dark: c.dark}, at.mode, &at)
}

// landBoth puts two shots of one thing in one image, in light and in dark. They belong together,
// whatever else is in the file.
func (s *studio) landBoth(st *document.State, first, second shot) (landing, error) {
	if ofAnotherKind(st.Modes) {
		if err := s.landNew(st, first, s.mode); err != nil {
			return landing{}, err
		}
		return landing{mode: s.mode}, s.landNew(st, second, s.mode)
	}
	l, night := document.Alike(first.pic, second.pic), second.dark
	if by, other := lighter(first.pic, second.pic, l); other && !first.of.part {
		night = by > 0
	}
	shots, pics, seats := [2]shot{first, second}, [2]*document.Picture{first.pic, second.pic}, [2]int{}
	for i, dark := range [2]bool{!night, night} {
		m, err := s.sideFor(st, dark)
		if err != nil {
			return landing{}, err
		}
		seats[i] = m
	}
	in, has, is := s.home(st, first, second, l, seats)
	if in < 0 {
		if err := s.landNew(st, first, seats[0]); err != nil {
			return landing{}, err
		}
		st.Images[len(st.Images)-1].Pics[seats[1]] = second.pic
		return landing{mode: seats[1], twin: true, places: l.Places, level: first.pic.Equal(second.pic)}, nil
	}
	for i, p := range has { // one that is there can line up where the new one does not
		if p == nil || !document.Steady(p, shots[i].pic) {
			continue
		}
		q := pics
		q[i] = p
		if with := document.Alike(q[0], q[1]); area(with.Places) < area(l.Places) {
			pics, l = q, with
		}
	}
	id := st.Images[in].ID
	if old := differs(st, in); is == exact || is >= flawed && area(l.Places) >= area(old) {
		at := landing{id: id, again: true, close: is < exact, places: old}
		if at.close {
			at.spare = map[string]*document.Picture{st.Modes[seats[0]]: first.pic, st.Modes[seats[1]]: second.pic}
		}
		return at, document.ErrNoChange
	}
	at := landing{id: id, mode: seats[1], twin: true, places: l.Places, level: pics[0].Equal(pics[1]), spare: picsOf(st, in)}
	st.Images[in].Pics[seats[0]], st.Images[in].Pics[seats[1]] = pics[0], pics[1]
	for i, p := range has {
		if p == nil || p.Equal(pics[i]) {
			continue
		}
		if err := s.makeWay(st, shot{of: first.of, pic: p, dark: shots[i].dark}, seats[i], &at); err != nil {
			return landing{}, err
		}
	}
	return at, nil
}

// What an image can have of two shots, from the least to the most.
const (
	crowded = iota + 1 // one of them, but for a cursor, and one that is less like it than the other
	lone               // one, and nothing else
	flawed             // both, but they do not line up
	fine               // both
	exact              // the very same
)

// home is the image that has the most of two shots, what it has in their seats, and which of
// the above that is. in is -1 if there is none.
func (s *studio) home(st *document.State, first, second shot, l document.Likeness, seats [2]int) (in int, has [2]*document.Picture, is int) {
	in = -1
	for i, im := range st.Images {
		if im.Clip != nil {
			continue
		}
		a, b, n := im.Pics[seats[0]], im.Pics[seats[1]], 0
		x, y := a != nil && document.Steady(a, first.pic), b != nil && document.Steady(b, second.pic)
		switch {
		case x && y && a.Equal(first.pic) && b.Equal(second.pic):
			n = exact
		case x && y && len(differs(st, i)) == 0:
			n = fine
		case x && y:
			n = flawed
		case x && b == nil || y && a == nil:
			n = lone
		case x && s.ours(b, second) || y && s.ours(a, first):
			if now, _ := better(l, document.Alike(a, b)); now {
				n = crowded
			}
		}
		if n > is {
			in, has, is = i, [2]*document.Picture{a, b}, n
		}
	}
	return in, has, is
}

// sit puts a picture in the seat that it got with a mate, and says which mode that is.
func (s *studio) sit(st *document.State, with mate, night bool, p *document.Picture) (int, error) {
	m, err := s.sideFor(st, night)
	if err != nil {
		return 0, err
	}
	if with.mode == m {
		other, err := s.sideFor(st, !night)
		if err != nil {
			return 0, err
		}
		st.Images[with.im].Pics[other] = with.pic
	}
	st.Images[with.im].Pics[m] = p
	return m, nil
}

// makeWay finds another place for a picture that had to go for a better one: beside one that it
// lines up with, or in an image of its own. It is gone if it is there but for a cursor.
func (s *studio) makeWay(st *document.State, was shot, m int, at *landing) error {
	mode := st.Modes[m]
	if im, _, _ := s.there(st, was); im >= 0 {
		at.gone = append(at.gone, mode)
		return nil
	}
	all, _ := s.mates(st, was)
	if i, night, l := partner(all, was); i >= 0 && all[i].seat(night).pic == nil && len(l.Places) == 0 {
		if _, err := s.sit(st, all[i], night, was.pic); err != nil {
			return err
		}
		at.apart = st.Images[all[i].im].Name
	} else {
		if err := s.landNew(st, was, m); err != nil {
			return err
		}
		at.apart = st.Images[len(st.Images)-1].Name
	}
	at.whose = mode
	delete(at.spare, mode)
	return nil
}

func (s *studio) landNew(st *document.State, c shot, mode int) error {
	if len(st.Images) >= document.MaxImages {
		return errFull
	}
	im := document.Image{Name: nameFor(st, c.of.app), Pics: make([]*document.Picture, len(st.Modes))}
	im.Pics[mode] = c.pic
	st.Images = append(st.Images, im)
	return nil
}

// picsOf are the pictures of an image by the names of their modes.
func picsOf(st *document.State, im int) map[string]*document.Picture {
	pics := map[string]*document.Picture{}
	for m, p := range st.Images[im].Pics {
		if p != nil {
			pics[st.Modes[m]] = p
		}
	}
	return pics
}

// differs is where an image differs in light and in dark, if it has both.
func differs(st *document.State, im int) []image.Rectangle {
	light, dark := sides(st.Modes)
	if light < 0 || dark < 0 || st.Images[im].Pics[light] == nil || st.Images[im].Pics[dark] == nil {
		return nil
	}
	return document.Alike(st.Images[im].Pics[light], st.Images[im].Pics[dark]).Places
}

// sides are the modes for light and for dark, by their names, or -1.
func sides(modes []string) (light, dark int) {
	find := func(t tone) int {
		return slices.IndexFunc(modes, func(name string) bool { return byName(name) == t })
	}
	return find(daily), find(nightly)
}

// ofAnotherKind says that a file has modes, but none for light or dark.
func ofAnotherKind(modes []string) bool {
	light, dark := sides(modes)
	return light < 0 && dark < 0 && len(modes) > 0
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

// landed says what became of a shot, or of two, and what is next.
func (s *studio) landed(at landing, shots []shot) {
	name, mode := document.Quoted(s.now.Images[s.now.Index(at.id)].Name), s.modeName(at.mode)
	switch {
	case at.twin && len(at.places) > 0:
		text := cmp.Or(at.former(shots), "Besides the colours, that is.")
		s.toast.show("They differ in "+count(len(at.places), "place"), text, "triangle-alert", "Show", s.look(at))
	case at.twin:
		title, text, button, do := "Light and dark line up", name+" has both now.", "", (func())(nil)
		if shots[0].of.mixed {
			title = "Taken in light and dark"
		}
		if at.level {
			title, text = "It looks the same in both", name+" has light and dark now."
		}
		if len(at.gone) > 0 {
			button, do = "Keep Both", s.keeps(shots, at.spare)
		}
		s.toast.show(title, cmp.Or(at.former(shots), text), "circle-check", button, do)
	case at.full != "":
		s.toast.show("Taken in "+mode, document.Quoted(at.full)+" has a "+mode+" one already, so this is a new image.", "camera", "", nil)
	case at.resized != "":
		s.toast.show("Not the same size", "The window was larger or smaller for "+document.Quoted(at.resized)+", so this is a new image.", "triangle-alert", "", nil)
	default:
		more := "It is in " + document.Quoted(s.title.Get()) + "."
		if light, _, open := s.twinless(at.id); open {
			more = s.forOther(at.mode == light, false)
		}
		s.toast.show("Taken in "+mode, more, "camera", "", nil)
	}
}

// canSwap says whether the bar can take something in a theme that the system does not have now.
func (s *studio) canSwap() bool { return s.camera.setDark != nil && s.camera.front != nil }

// forOther says how to get in the other theme, dark or not, what was just taken or recorded.
func (s *studio) forOther(dark, film bool) string {
	keys, theme := s.keysFor("capture"), "Light"
	if dark {
		theme = "Dark"
	}
	switch swaps := s.canSwap(); {
	case film && swaps:
		return "Record the same again in " + theme + ", and it has both."
	case film:
		return "Swap the theme and record the same again, and it has both."
	case swaps && keys != "":
		return "Press " + human(keys) + " and choose " + theme + " for the other one."
	case swaps:
		return "Take it again in " + theme + ", and it has both."
	case keys != "":
		return "Swap the theme and press " + human(keys) + " again for the other one."
	}
	return "Swap the theme and take it again for the other one."
}

// former says what became of the picture that had the place before, or of both, if there was one.
func (at landing) former(shots []shot) string {
	if len(at.gone) == 0 {
		if at.apart == "" {
			return ""
		}
		return "The " + at.whose + " one from before is in " + document.Quoted(at.apart) + " now."
	}
	who, which := "This one replaces the ", at.gone[0]+" one"
	if len(shots) > 1 {
		who = "They replace the "
	}
	if len(at.gone) > 1 {
		which = "ones"
	}
	text := who + which + " from before."
	if at.apart != "" {
		text += " The " + at.whose + " one is in " + document.Quoted(at.apart) + " now."
	}
	return text
}

// unchanged says that a shot is there already, or both.
func (s *studio) unchanged(at landing, shots []shot) {
	what, title := "It is", "Nothing has changed"
	if len(shots) > 1 {
		what = "Both are"
	}
	switch {
	case len(at.places) > 0:
		text := "They still differ in " + count(len(at.places), "place") + "."
		if at.close {
			text = "The new one is no better. " + text
		}
		s.toast.show(title, text, "triangle-alert", "Show", s.look(at))
	case at.close:
		s.toast.show(title, what+" there already, but for a cursor or scroll bar.", "circle-check", "Keep Both", s.keeps(shots, at.spare))
	default:
		s.toast.show(title, what+" there already.", "circle-check", "", nil)
	}
}

// look shows where an image differs in light and in dark.
func (s *studio) look(at landing) func() {
	return func() {
		s.front()
		s.choose(at.id)
		s.stage.mark(at.places)
	}
}

// keeps is for the button that brings back what would be gone.
func (s *studio) keeps(shots []shot, spare map[string]*document.Picture) func() {
	doc := s.doc
	return func() {
		if s.doc != doc { // another file is open by now
			return
		}
		if err := keepBoth(doc, shots[0].of.app, spare); err != nil {
			s.missed(err)
			return
		}
		for _, c := range shots {
			s.taken[c.pic] = c.dark
		}
		s.follow(false)
	}
}

// keepBoth puts pictures in an image of their own, by the names of their modes, unless there is
// one that has them.
func keepBoth(doc *document.Document, app string, pics map[string]*document.Picture) error {
	return doc.Edit("Keep Both", func(st *document.State) error {
		for _, name := range slices.Sorted(maps.Keys(pics)) { // a mode can have another name by now
			if !slices.Contains(st.Modes, name) {
				if err := st.AddMode(name); err != nil {
					return err
				}
			}
		}
		im := document.Image{Name: nameFor(st, app), Pics: make([]*document.Picture, len(st.Modes))}
		for name, p := range pics {
			im.Pics[slices.Index(st.Modes, name)] = p
		}
		if slices.ContainsFunc(st.Images, func(is document.Image) bool {
			if is.Clip != nil {
				return false
			}
			for m, p := range im.Pics {
				if q := is.Pics[m]; p != nil && (q == nil || q != p && !q.Equal(p)) {
					return false
				}
			}
			return true
		}) {
			return document.ErrNoChange
		}
		if len(st.Images) >= document.MaxImages {
			return errFull
		}
		if err := st.Fits(slices.Collect(maps.Values(pics))...); err != nil {
			return err
		}
		st.Images = append(st.Images, im)
		return nil
	})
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
