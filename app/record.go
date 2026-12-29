package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// A recording is a film of one window. It goes on until it is told to end, and then it is a clip
// in the file. For one in light and dark the theme is swapped after that, and the same is recorded
// again. The two are put together by the clock, just as they are. One that is made step by step has
// a frame for each press of a hotkey, and each of those is taken in both themes.

// recorder makes one recording at a time. What it does is on goroutines of its own.
type recorder struct {
	doing  atomic.Int32 // one of the following, or nothing
	orders chan order
	paused atomic.Bool
	steps  atomic.Pointer[reel] // belongs to whoever holds the eye
	next   atomic.Pointer[plan] // what is recorded once more, while the theme is swapped for that
}

const (
	filming int32 = iota + 1
	stepping
	turned // the theme is swapped, and it waits until the same is to be recorded again
)

// order is what a recording can be told.
type order int

const (
	finish order = iota
	restart
	discard
)

// plan is what a recording is to be of.
type plan struct {
	of   aim // the window in front, if there is none in it
	in   wish
	half half   // the clip that waits for this one,
	dark bool   // which theme this one is in,
	only func() // and what there is to say if that one stays alone
}

// half is a clip that waits for the same in the other theme.
type half struct {
	doc *document.Document
	id  int
}

const (
	perSecond = 25
	longest   = 10 * time.Minute
	mostFilm  = 1 << 30 // bytes
	stepLasts = 1000    // milliseconds
	toRead    = 1800 * time.Millisecond
)

// reel is what has been recorded.
type reel struct {
	of     aim
	dark   bool // the system was, at the start
	both   bool // each frame is in light and in dark
	films  [2]document.Film
	frames []document.Frame
	points []document.Pointer // where the pointer was in each of them
	long   int                // in milliseconds
	why    string             // it ended before it was told to
	turn   int                // for when it has arrived
	agent  bool               // which makes it, step by step
	steps  int
}

func (s *studio) recording() bool { return s.recorder.doing.Load() != 0 }

// tell gives an order to the film that is being recorded. The last one counts.
func (r *recorder) tell(o order) {
	r.hush()
	select {
	case r.orders <- o:
	default: // there was another one just now
	}
}

// hush takes back what has not been heard, such as one that was meant for the film before.
func (r *recorder) hush() {
	select {
	case <-r.orders:
	default:
	}
}

// record starts to film a window. It does nothing, and says so, if something is being recorded.
func (s *studio) record(p plan) bool {
	if !s.recorder.doing.CompareAndSwap(0, filming) {
		return false
	}
	s.films(p)
	return true
}

func (s *studio) films(p plan) {
	s.recorder.hush()
	s.recorder.paused.Store(false)
	go s.film(p, s.coming.add())
}

// recordAgain starts to record the same in the other theme.
func (s *studio) recordAgain() {
	if s.recorder.doing.CompareAndSwap(turned, filming) {
		s.films(*s.recorder.next.Swap(nil))
	}
}

// noAgain leaves a clip with the one theme that it has.
func (s *studio) noAgain() {
	if !s.recorder.doing.CompareAndSwap(turned, filming) { // until the theme is as it was
		return
	}
	only := s.recorder.next.Swap(nil).only
	s.post(func() {
		s.picker.done()
		only()
	})
	go func() {
		s.swapBack()
		s.recorder.doing.Store(0)
	}()
}

// toggleRecording starts to film the window in front, or ends what is being recorded.
func (s *studio) toggleRecording() {
	switch {
	case s.record(plan{}):
	case s.recorder.doing.Load() == turned:
		s.recordAgain()
	default:
		s.endRecording()
	}
}

// toggleSteps starts a clip that is made step by step, or ends what is being recorded.
func (s *studio) toggleSteps() {
	if s.recording() {
		s.endRecording()
		return
	}
	_ = s.stepwise(aim{}, s.anyWish(), false)
}

// What an agent hears. Someone at the computer sees how things are.
var (
	errBusy = errors.New("something is being recorded already. If it is a clip of yours, call finish first")
	errOver = errors.New("there is no clip to go on with. Either start was not called, or the person ended it in PAIR Studio")
	errNone = errors.New("no steps were taken, so there is no clip")
)

// stepwise starts a clip that is made step by step, by someone or by an agent.
func (s *studio) stepwise(of aim, in wish, agent bool) error {
	if !s.camera.allowed() { // there would be no steps
		s.post(func() { s.missed(errNotAllowed) })
		return errNotAllowed
	}
	if !s.recorder.doing.CompareAndSwap(0, stepping) {
		return errBusy
	}
	s.recorder.steps.Store(&reel{of: of, both: in == inBoth, turn: s.coming.add(), agent: agent})
	s.post(func() { s.picker.steps(of, agent) })
	if in != inLight && in != inDark {
		return nil
	}
	s.clears(of)
	if !s.mine(func() {}) {
		s.eye.Lock()
	}
	defer s.eye.Unlock()
	if s.recorder.steps.Load() == nil { // it is over already
		return errOver
	}
	s.picker.say(swapping, time.Minute)
	if err := s.turnTo(of, in == inDark); err != nil { // the steps would be in the other one
		s.unstep(func() { s.missed(err) })
		return err
	}
	s.post(func() { s.picker.stepped(0, 0, agent) })
	return nil
}

// clears has the small windows of this app go from what is to be taken, if they would be in it.
func (s *studio) clears(of aim) {
	if !of.part || s.camera.asSeen == nil {
		return
	}
	s.post(func() {
		if s.toast.close(); s.hides(of) {
			s.picker.hide()
		}
	})
}

const swapping = "Swapping the theme…"

// forClip has the hotkeys for pictures do what a clip needs while one is being made. It
// says whether that is so.
func (s *studio) forClip() bool {
	switch s.recorder.doing.Load() {
	case filming:
		s.picker.say("No screenshots meanwhile", 2*time.Second)
	case stepping:
		s.step()
	case turned:
		s.recordAgain()
	default:
		return false
	}
	return true
}

func (s *studio) endRecording() {
	switch s.recorder.doing.Load() {
	case stepping:
		go s.lastStep(finish)
	case turned:
		s.noAgain()
	default:
		s.recorder.tell(finish)
	}
}

// dropRecording ends it, and nothing of it is kept.
func (s *studio) dropRecording() {
	switch s.recorder.doing.Load() {
	case stepping:
		go s.lastStep(discard)
	case turned:
		s.noAgain()
	default:
		s.recorder.tell(discard)
	}
}

// add puts what a window looks like from a moment on in the film, if that is something new.
func (r *reel) add(at int, pointer document.Pointer, pics ...*document.Picture) {
	f := document.Frame{At: at}
	for i, p := range pics {
		q := r.films[i].Add(p.W, p.H, p.Pix())
		if q.Space == nil {
			q.Space, q.Profile = p.Space, p.Profile
		}
		f.Pics = append(f.Pics, q)
	}
	if !pointer.Shows(pics[0].W, pics[0].H) {
		pointer = document.Pointer{}
	}
	if n := len(r.frames); n > 0 && r.points[n-1] == pointer && slices.Equal(r.frames[n-1].Pics, f.Pics) {
		return
	}
	r.frames, r.points = append(r.frames, f), append(r.points, pointer)
}

// draw puts the pointer in the pictures. One that never moved has nothing to do with what is
// shown.
func (r *reel) draw() {
	if !slices.ContainsFunc(r.points, func(p document.Pointer) bool { return p != r.points[0] }) {
		return
	}
	for i, f := range r.frames {
		for m, p := range f.Pics {
			f.Pics[m] = p.Pointed(r.points[i])
		}
	}
}

// pointer is where the pointer is in the picture just taken of a window.
func (s *studio) pointer(w aim) document.Pointer {
	if s.camera.pointer == nil {
		return document.Pointer{}
	}
	return s.camera.pointer(w)
}

// full says why there can be no more frames in the film, if that is so.
func (r *reel) full() string {
	switch {
	case r.films[0].Size+r.films[1].Size > mostFilm:
		return "There is no more room for it in the computer's memory"
	case len(r.frames) >= document.MaxImages-1000:
		return "A file can't hold more pictures than it has"
	}
	return ""
}

// film records a window until it is told to stop.
func (s *studio) film(p plan, turn int) {
	if !s.mine(func() {}) { // the theme may be swapped just now
		s.eye.Lock()
	}
	r, did, err := s.filmed(p)
	whole := err == nil && did == finish
	if whole {
		r.draw()
		if r.turn = turn; p.in == inBoth && r.why == "" && len(r.frames) > 1 {
			s.halfway(r)
			return
		}
	}
	s.filmEnds()
	s.post(func() {
		if whole {
			s.wrap(r, p.half) // and it has arrived
			return
		}
		if err != nil {
			s.missed(err)
		} else if p.only != nil {
			p.only()
		}
		s.arrived(turn)
	})
}

// filmEnds leaves everything as it was before a recording.
func (s *studio) filmEnds() {
	s.swapBack()
	s.eye.Unlock()
	s.recorder.doing.Store(0)
	s.post(s.picker.done)
}

// halfway puts a recording in the file, and swaps the theme, for the same to be recorded in that
// one. Then it waits for someone to begin.
func (s *studio) halfway(r *reel) {
	type first struct {
		half
		im document.Image
	}
	night, landed := r.night(), make(chan first, 1)
	s.post(func() {
		defer s.arrived(r.turn)
		im, err := s.enter(r, night)
		if err != nil {
			s.missed(err)
		}
		landed <- first{half{s.doc, im.ID}, im}
	})
	s.picker.turns()
	last := r.frames[len(r.frames)-1].Pics[0].Bare()
	_, follows, err := s.turnTheme(shot{of: r.of, pic: last, dark: r.dark})
	it := <-landed
	only := func() { s.recorded(r, it.im, false) }
	if err != nil || it.id == 0 {
		s.filmEnds()
		if it.id != 0 {
			s.post(only)
		}
		return
	}
	s.recorder.next.Store(&plan{of: r.of, half: it.half, dark: !night, only: only})
	s.eye.Unlock()
	s.recorder.doing.Store(turned)
	s.post(func() {
		if s.recorder.doing.Load() == turned {
			s.picker.again(r.of, !night, follows)
		}
	})
}

// filmed films a window, again if that is what it is told, and says how it ended.
func (s *studio) filmed(p plan) (r *reel, did order, err error) {
	if !s.camera.allowed() {
		return nil, finish, errNotAllowed
	}
	w := p.of
	if p.half.id != 0 && !w.part {
		if _, err := s.camera.take(w); err != nil { // someone has opened it anew for this
			w = aim{}
		}
	}
	if w.none() {
		if w, err = s.camera.front(""); err != nil {
			return nil, finish, err
		}
	}
	if p.in == inLight || p.in == inDark {
		if err = s.turnTo(w, p.in == inDark); err != nil {
			return nil, finish, err
		}
	}
	for did = restart; err == nil && did == restart; {
		wait, hides := time.Duration(0), s.hides(w)
		if hides {
			s.post(func() { s.picker.soon(w, p, s.camera.dark()) })
			wait = toRead
		}
		if did, early := s.recorder.early(wait); early {
			if did == finish && p.only == nil { // or that says what there is
				err = errors.New("it was ended before it began")
			}
			return nil, discard, err
		}
		if hides {
			s.post(s.picker.close)
		}
		r, did, err = s.reeled(w, p)
	}
	return r, did, err
}

// early waits for a while before a film begins, and says whether it was told to end by then.
func (r *recorder) early(wait time.Duration) (did order, told bool) {
	select {
	case did = <-r.orders:
		return did, true
	case <-time.After(wait):
	}
	select {
	case did = <-r.orders:
		return did, true
	default:
		return did, false
	}
}

func (s *studio) reeled(w aim, p plan) (*reel, order, error) {
	r := &reel{of: w, dark: s.camera.dark()}
	last, err := s.camera.take(w)
	if err != nil {
		return nil, finish, err
	}
	start, rests := time.Now(), time.Time{}
	r.add(0, s.pointer(w), last)
	s.recorder.paused.Store(false)
	s.post(func() {
		if s.recorder.doing.Load() == filming {
			s.picker.films(w, p, r.night())
		}
	})
	tick := time.NewTicker(time.Second / perSecond)
	defer tick.Stop()
	for said := 0; ; {
		select {
		case did := <-s.recorder.orders:
			if !rests.IsZero() {
				start = start.Add(time.Since(rests))
			}
			r.long = int(time.Since(start).Milliseconds())
			return r, did, nil
		case <-tick.C:
		}
		switch paused := s.recorder.paused.Load(); {
		case paused && rests.IsZero():
			rests = time.Now()
			continue
		case paused:
			continue
		case !rests.IsZero(): // that time never was
			start, rests = start.Add(time.Since(rests)), time.Time{}
		}
		pointer := s.pointer(w)
		p, err := s.camera.take(w)
		if errors.Is(err, errHangs) { // and maybe goes on in a moment
			p, err = last, nil
		}
		at := time.Since(start) // an app that is busy draws its window later than it was asked to
		r.long = int(at.Milliseconds())
		switch {
		case err != nil:
			r.why = sentence(err)
			return r, finish, nil
		case p.W != last.W || p.H != last.H:
			r.why = "The window has another size now."
			return r, finish, nil
		case at > longest:
			r.why = fmt.Sprintf("It can be %.0f minutes long.", longest.Minutes())
			return r, finish, nil
		}
		r.add(r.long, pointer, p)
		if why := r.full(); why != "" {
			r.why = why + "."
			return r, finish, nil
		}
		last = p
		if n := int(at.Seconds()); n != said {
			said = n
			s.picker.tick(n)
		}
	}
}

// step takes the next picture of a clip that is made step by step, unless the one before is still
// being taken.
func (s *studio) step() {
	if s.eye.TryLock() {
		defer s.eye.Unlock()
		_, _ = s.nextStep(stepLasts)
	}
}

// oneStep is what became of a step.
type oneStep struct {
	n, long int  // how many there are now, and how many milliseconds they last
	same    bool // it looks like the one before
	places  int  // in light and in dark it differs in so many
}

// nextStep takes one that lasts for so many milliseconds in the clip. Whoever calls it holds the eye.
func (s *studio) nextStep(lasts int) (oneStep, error) {
	r := s.recorder.steps.Load()
	if r == nil { // the one before was the last
		return oneStep{}, errOver
	}
	if why := r.full(); why != "" {
		s.post(func() { s.toast.show("That step was not taken", why+".", "circle-alert", "", nil) })
		return oneStep{}, errors.New(why)
	}
	s.clears(r.of)
	if r.both {
		s.picker.say("Taking it in light and dark…", time.Minute)
	}
	first, err := s.snap(r.of)
	if err != nil && r.of.id != 0 { // it may be another window by now
		app := ""
		if r.agent { // the one in front can be the agent's own
			app = r.of.app
		}
		if again, none := s.camera.front(app); none == nil {
			first, err = s.snap(again)
		}
	}
	pointer := s.pointer(first.of)
	if err == nil && len(r.frames) > 0 && (first.pic.W != r.films[0].W || first.pic.H != r.films[0].H) {
		err = errors.New("the window has another size than for the steps before")
	}
	pics, places := []*document.Picture{first.pic}, 0
	if err == nil && r.both {
		var second shot
		if second, err = s.swapped(first); err == nil && (second.pic.W != first.pic.W || second.pic.H != first.pic.H) {
			err = errors.New("the window has another size in the other theme")
		}
		if err == nil {
			if !first.of.mixed {
				places = len(document.Alike(first.pic, second.pic).Places)
			}
			if pics = append(pics, second.pic); first.dark {
				pics[0], pics[1] = pics[1], pics[0]
			}
			s.returned(first)
		}
	}
	n, agent := r.steps, r.agent
	if err != nil {
		s.post(func() {
			s.picker.stepped(n, 0, agent)
			if errors.Is(err, errNotAllowed) || errors.Is(err, errNever) {
				s.missed(err)
				return
			}
			s.toast.show("That step was not taken", sentence(err), "circle-alert", "", nil)
		})
		return oneStep{}, err
	}
	if len(r.frames) == 0 {
		r.of, r.dark = first.of, first.dark
	}
	were := len(r.frames)
	r.add(r.long, pointer, pics...)
	r.long += lasts
	r.steps++
	n++
	s.post(func() { s.picker.stepped(n, places, agent) })
	return oneStep{n, r.long, len(r.frames) == were, places}, nil
}

// returned waits until a window looks as it did before the theme went and came back. The next step
// can follow at once, and would have it in the wrong one. If the window goes on by itself, that is
// not for long.
func (s *studio) returned(first shot) {
	for start := time.Now(); time.Since(start) < restless; time.Sleep(between) {
		if p, err := s.camera.take(first.of); err != nil || document.Steady(first.pic, p) {
			return
		}
	}
}

// made is a clip that was made step by step, once it is in the file.
type made struct {
	r   *reel
	im  document.Image
	err error
}

// lastStep ends a clip that was made step by step, once the step that is being taken is
// in it.
func (s *studio) lastStep(did order) <-chan made {
	out := make(chan made, 1)
	s.eye.Lock()
	r := s.recorder.steps.Swap(nil)
	s.eye.Unlock()
	if r == nil { // it was ended already
		out <- made{err: errOver}
		return out
	}
	s.swapBack()
	s.recorder.doing.Store(0)
	r.draw()
	s.post(func() {
		s.picker.done()
		if did == finish && len(r.frames) > 0 {
			im, err := s.wrap(r, half{})
			out <- made{r, im, err}
			return
		}
		m := made{r: r}
		if did == finish {
			s.toast.show("No steps were taken", "So there is no clip.", "footprints", "", nil)
			m.err = errNone
		}
		s.arrived(r.turn)
		out <- m
	})
	return out
}

// noSteps ends a clip that was to be made step by step and has no step yet, at once. That is
// nothing to wait for: an app that asks for a moment when the system wants it to quit is not
// opened again by it.
func (s *studio) noSteps() {
	if s.recorder.doing.Load() != stepping || !s.eye.TryLock() { // or one is being taken
		return
	}
	defer s.eye.Unlock()
	if r := s.recorder.steps.Load(); r == nil || len(r.frames) > 0 {
		return
	}
	s.unstep(func() {
		if !mayQuit.Load() {
			s.toast.show("No steps were taken", "So there is no clip.", "footprints", "", nil)
		}
	})
}

// unstep ends one that has no step yet, and says why. Whoever calls it holds the eye.
func (s *studio) unstep(why func()) {
	r := s.recorder.steps.Swap(nil)
	s.swapBack()
	s.recorder.doing.Store(0)
	s.coming.less(r.turn)
	s.post(func() {
		s.picker.done()
		why()
	})
}

// night says whether a recording is of the dark theme.
func (r *reel) night() bool {
	if r.both {
		return r.dark
	}
	return shot{of: r.of, pic: r.frames[0].Pics[0], dark: r.dark}.night()
}

// wrap puts a recording in the file: beside the clip that waits for it, or in an image of its own.
func (s *studio) wrap(r *reel, other half) (im document.Image, err error) {
	defer s.arrived(r.turn)
	night := r.night()
	if other.id != 0 && s.join(r, night, other) {
		return s.now.Images[s.now.Index(other.id)], nil
	}
	if im, err = s.enter(r, night); err != nil {
		s.missed(err)
		return im, err
	}
	s.recorded(r, im, other.id != 0)
	return im, nil
}

// join puts a recording in the clip of the one before, for the other theme. Nobody looks whether
// they show the same: they go together by the clock. It says false if there is no such clip any
// more, or if the window has another size now.
func (s *studio) join(r *reel, night bool, other half) bool {
	if s.doc == nil || s.doc != other.doc {
		return false
	}
	mode := 0
	if s.doc.Edit("Record Clip", func(st *document.State) (err error) {
		i, had := st.Index(other.id), len(st.Modes)
		if i < 0 || st.Images[i].Clip == nil {
			return errors.New("the first recording is gone")
		}
		if mode, err = s.sideFor(st, night); err != nil {
			return err
		}
		if st.Images[i].Clip.Frames[0].Pics[mode] != nil {
			return errors.New("the clip has that theme already")
		}
		c, err := st.Images[i].Clip.Along(mode, r.frames, r.long, 1000/perSecond)
		if err != nil {
			return err
		}
		if err := st.Film(other.id, c); err != nil || night || had == len(st.Modes) {
			return err
		}
		new := mode
		_, mode = sides(st.Modes) // light goes before dark, also in a file that began with that
		return st.MoveMode(new, mode)
	}) != nil {
		return false
	}
	s.follow(false)
	s.choose(other.id)
	s.chooseMode(mode)
	name := document.Quoted(s.now.Images[s.now.Index(other.id)].Name) + " has both now."
	if r.why != "" {
		s.toast.show("It ended after "+brief(r.long), r.why+" "+name, "triangle-alert", "", nil)
		return true
	}
	s.toast.show("Recorded in light and dark", name, "circle-check", "", nil)
	return true
}

// enter puts a recording in the file that is open, or in a new one. If it is of one theme, a new
// one has no place for the other.
func (s *studio) enter(r *reel, night bool) (document.Image, error) {
	doc, fresh := s.doc, s.doc == nil
	if fresh {
		modes := []string{"light", "dark"}
		switch {
		case r.both:
		case night:
			modes = modes[1:]
		default:
			modes = modes[:1]
		}
		doc = document.New(modes...)
	}
	mode := s.mode
	if err := doc.Edit("Record Clip", func(st *document.State) (err error) {
		mode, err = s.landClip(st, r, night)
		return err
	}); err != nil {
		return document.Image{}, err
	}
	if fresh {
		s.show(doc)
	} else {
		s.follow(false)
	}
	im := s.now.Images[len(s.now.Images)-1]
	s.choose(im.ID)
	s.chooseMode(mode)
	return im, nil
}

// landClip puts a recording at the end of a file, and says what mode it starts in.
func (s *studio) landClip(st *document.State, r *reel, night bool) (int, error) {
	places := []int{s.mode} // the modes that the pictures of a frame are for
	if light, dark := sides(st.Modes); r.both || light >= 0 || dark >= 0 || len(st.Modes) == 0 {
		want := []bool{night}
		if r.both {
			want = []bool{false, true}
		}
		places = places[:0]
		for _, dark := range want {
			m, err := s.sideFor(st, dark)
			if err != nil {
				return 0, err
			}
			places = append(places, m)
		}
	}
	frames := make([]document.Frame, len(r.frames))
	for i, f := range r.frames {
		frames[i] = document.Frame{At: f.At, Pics: make([]*document.Picture, len(st.Modes))}
		for j, p := range f.Pics {
			frames[i].Pics[places[j]] = p
		}
	}
	c, err := document.NewClip(frames, max(r.long, r.frames[len(frames)-1].At+1), 0)
	if err != nil {
		return 0, err
	}
	im := document.Image{Name: nameFor(st, r.of.app), Clip: c}
	st.Images = append(st.Images, im)
	if r.both && night {
		return places[1], nil
	}
	return places[0], nil
}

// recorded says what became of a recording.
func (s *studio) recorded(r *reel, im document.Image, other bool) {
	look := func() {
		s.front()
		s.choose(im.ID)
	}
	switch {
	case other:
		s.toast.show("The two don't go together", "So it is a clip of its own, "+document.Quoted(im.Name)+".", "triangle-alert", "Show", look)
	case im.Clip == nil:
		s.toast.show("Nothing moved", "So "+document.Quoted(im.Name)+" is one picture.", "circle-check", "Show", look)
	case r.why != "":
		s.toast.show("It ended after "+brief(im.Clip.End), r.why, "triangle-alert", "Show", look)
	default:
		s.toast.show("Recorded "+brief(im.Clip.End), "It is "+document.Quoted(im.Name)+" in "+document.Quoted(s.title.Get())+".", "circle-check", "Show", look)
	}
}

// brief is a time to read in a sentence.
func brief(ms int) string {
	if s := float64(ms) / 1000; s < 60 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", s), ".0") + " s"
	}
	return fmt.Sprintf("%d min %d s", ms/60000, ms/1000%60)
}

// captureItem is the item of a command that has to do with pictures, as it is while a clip
// is being made.
func (s *studio) captureItem(name string) ui.SelectOption {
	it, doing := s.item(name), s.recorder.doing.Load()
	switch {
	case doing == 0:
	case name == "capture":
		it.Label = map[int32]string{filming: "End the Recording", stepping: "Take the Next Step", turned: "Record the Same Again"}[doing]
	case name == "steps" && doing == stepping:
		it.Label = "End the Recording"
	default:
		it.Disabled = true
	}
	return it
}
