package main

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// A recording is a film of one window. It goes on until its hotkey is pressed again, and
// then it is a clip in the file. One that is made step by step has a frame for each press
// of the other hotkeys, and each of those is taken in light and in dark.

// recorder makes one recording at a time. What it does is on goroutines of its own.
type recorder struct {
	doing atomic.Int32 // filming, stepping, or neither
	stop  chan struct{}
	steps atomic.Pointer[reel] // belongs to whoever holds the eye
}

const (
	filming int32 = iota + 1
	stepping
)

const (
	perSecond = 25
	longest   = 10 * time.Minute
	mostFilm  = 1 << 30 // bytes
	stepLasts = 1000    // milliseconds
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
}

func (s *studio) recording() bool { return s.recorder.doing.Load() != 0 }

// toggleRecording starts to film the window in front, or ends what is being recorded.
func (s *studio) toggleRecording() {
	if s.recorder.doing.CompareAndSwap(0, filming) {
		select {
		case <-s.recorder.stop: // which was meant for the one before
		default:
		}
		go s.film(s.coming.add())
		return
	}
	s.endRecording()
}

// toggleSteps starts a clip that is made step by step, or ends what is being recorded.
func (s *studio) toggleSteps() {
	if !s.recording() && !s.camera.allowed() { // there would be no steps
		s.post(func() { s.missed(errNotAllowed) })
		return
	}
	if !s.recorder.doing.CompareAndSwap(0, stepping) {
		s.endRecording()
		return
	}
	s.recorder.steps.Store(&reel{both: s.camera.setDark != nil, turn: s.coming.add()})
	s.post(func() {
		s.toast.stay("Step by step", "Press "+s.stepKeys()+" for each picture of the clip.", "footprints", "End", s.toggleSteps)
	})
}

// stepping takes both themes where that is possible, so this command stands for it.
func (s *studio) nextStep() string {
	if s.camera.setDark == nil {
		return "shoot"
	}
	return "both"
}

// stepKeys are those that take the next step.
func (s *studio) stepKeys() string {
	for _, name := range []string{s.nextStep(), "shoot", "both"} {
		if keys := s.keysFor(name); keys != "" {
			return human(keys)
		}
	}
	return "the hotkey for a screenshot"
}

// forClip has the hotkeys for pictures do what a clip needs while one is being made. It
// says whether that is so.
func (s *studio) forClip() bool {
	switch s.recorder.doing.Load() {
	case filming:
		s.toast.say("There can be no screenshot meanwhile.", 2*time.Second)
	case stepping:
		s.step()
	default:
		return false
	}
	return true
}

func (s *studio) endRecording() {
	if s.recorder.doing.Load() == stepping {
		go s.lastStep()
		return
	}
	select {
	case s.recorder.stop <- struct{}{}:
	default: // it has been told so already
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

// film records the window in front until it is told to stop.
func (s *studio) film(turn int) {
	if !s.mine(func() {}) { // the theme may be swapped just now
		s.eye.Lock()
	}
	r, err := s.filmed()
	s.eye.Unlock()
	s.recorder.doing.Store(0)
	if err == nil {
		r.draw()
	}
	s.post(func() {
		if err != nil {
			s.missed(err)
			s.arrived(turn)
			return
		}
		r.turn = turn
		s.wrap(r)
	})
}

func (s *studio) filmed() (*reel, error) {
	if !s.camera.allowed() {
		return nil, errNotAllowed
	}
	w, err := s.camera.front()
	if err != nil {
		return nil, err
	}
	r := &reel{of: w, dark: s.camera.dark()}
	last, err := s.camera.take(w)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	r.add(0, s.pointer(w), last)
	s.post(func() {
		if s.recorder.doing.Load() == filming {
			s.toast.stay("Recording "+w.app, s.howToStop(0), "circle-dot", "Stop", s.endRecording)
		}
	})
	tick := time.NewTicker(time.Second / perSecond)
	defer tick.Stop()
	for said := 0; ; {
		select {
		case <-s.recorder.stop:
			r.long = int(time.Since(start).Milliseconds())
			return r, nil
		case <-tick.C:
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
			return r, nil
		case p.W != last.W || p.H != last.H:
			r.why = "The window has another size now."
			return r, nil
		case at > longest:
			r.why = fmt.Sprintf("It can be %.0f minutes long.", longest.Minutes())
			return r, nil
		}
		r.add(r.long, pointer, p)
		if why := r.full(); why != "" {
			r.why = why + "."
			return r, nil
		}
		last = p
		if n := int(at.Seconds()); n != said {
			said = n
			s.toast.say(s.howToStop(n), 0)
		}
	}
}

func (s *studio) howToStop(seconds int) string {
	at := fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
	if keys := s.keysFor("record"); keys != "" {
		return at + "  ·  " + human(keys) + " ends it."
	}
	return at
}

// step takes the next picture of a clip that is made step by step.
func (s *studio) step() {
	if !s.eye.TryLock() {
		return // the one before is still being taken
	}
	defer s.eye.Unlock()
	r := s.recorder.steps.Load()
	if r == nil { // it was the last
		return
	}
	first, err := s.snap()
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
			places = len(document.Alike(first.pic, second.pic).Places)
			if pics = append(pics, second.pic); first.dark {
				pics[0], pics[1] = pics[1], pics[0]
			}
		}
	}
	if err != nil {
		s.post(func() {
			if errors.Is(err, errNotAllowed) || errors.Is(err, errNever) {
				s.missed(err)
				return
			}
			s.toast.stay("That step was not taken", sentence(err), "circle-alert", "End", s.toggleSteps)
		})
		return
	}
	if len(r.frames) == 0 {
		r.of, r.dark = first.of, first.dark
	}
	r.add(r.long, pointer, pics...)
	r.long += stepLasts
	n := r.long / stepLasts
	s.post(func() {
		title, sign := "Step "+thousands(n), "circle-check"
		if places > 0 {
			title, sign = title+", with "+count(places, "place")+" that differ in dark", "triangle-alert"
			if places == 1 {
				title = strings.Replace(title, "differ", "differs", 1)
			}
		}
		s.toast.stay(title, "Do the next one, and press "+s.stepKeys()+".", sign, "End", s.toggleSteps)
	})
}

// lastStep ends a clip that was made step by step, once the step that is being taken is
// in it.
func (s *studio) lastStep() {
	s.eye.Lock()
	r := s.recorder.steps.Swap(nil)
	s.eye.Unlock()
	if r == nil { // it was ended already
		return
	}
	s.recorder.doing.Store(0)
	r.draw()
	s.post(func() {
		if len(r.frames) == 0 {
			s.toast.show("No steps were taken", "So there is no clip.", "footprints", "", nil)
			s.arrived(r.turn)
			return
		}
		s.wrap(r)
	})
}

// noSteps ends a clip that was to be made step by step and has no step yet, at once. That is
// nothing to wait for: an app that asks for a moment when the system wants it to quit is not
// opened again by it.
func (s *studio) noSteps() {
	if s.recorder.doing.Load() != stepping || !s.eye.TryLock() { // or one is being taken
		return
	}
	defer s.eye.Unlock()
	r := s.recorder.steps.Load()
	if r == nil || len(r.frames) > 0 {
		return
	}
	s.recorder.steps.Store(nil)
	s.recorder.doing.Store(0)
	s.coming.less(r.turn)
	s.post(func() {
		if !mayQuit.Load() {
			s.toast.show("No steps were taken", "So there is no clip.", "footprints", "", nil)
		}
	})
}

// wrap finds out what a recording belongs to. The pictures in the other theme can have been
// recorded before.
func (s *studio) wrap(r *reel) {
	night := r.dark
	if b := r.frames[0].Pics[0].Brightness(); !r.both && math.Abs(b-.5) > .1 { // an app can have a theme of its own
		night = b < .5
	}
	open := s.halves(r, night)
	if len(open) == 0 {
		s.wrapped(r, night)
		s.arrived(r.turn)
		return
	}
	s.toast.stay("Recorded "+brief(r.long), "Is it the same as before, in the other theme?", "circle-dot", "", nil)
	go func() {
		t := matched(r, open)
		s.post(func() {
			defer s.arrived(r.turn)
			if t == nil || !s.lay(t, night) {
				s.wrapped(r, night)
			}
		})
	}()
}

// half is a clip that waits for its pictures in one theme.
type half struct {
	doc  *document.Document
	id   int
	clip *document.Clip
	has  int // the mode for the other theme
}

// halves are the clips that a recording can be the other half of.
func (s *studio) halves(r *reel, night bool) (open []half) {
	if s.doc == nil || r.both {
		return nil
	}
	mine, its := sides(s.now.Modes)
	if night {
		mine, its = its, mine
	}
	if its < 0 {
		return nil
	}
	for _, im := range s.now.Images {
		if im.Clip == nil || im.Pics[its] == nil || mine >= 0 && im.Pics[mine] != nil {
			continue
		}
		if w, h := im.Clip.Dims(); w == r.films[0].W && h == r.films[0].H && len(im.Clip.Frames)*len(r.frames) <= document.MostMatched {
			open = append(open, half{s.doc, im.ID, im.Clip, its})
		}
	}
	return open
}

// twin is a clip together with the pictures that it waited for, one for each of its frames.
type twin struct {
	half
	pics   []*document.Picture
	all    int               // how many different things there are to see, whatever the pointer does
	unlike int               // and how many of them differ in more than the colours
	at     int               // when the first of these is seen,
	places []image.Rectangle // and where it differs
}

// matched finds the clip that a recording has the same things in, or none.
func matched(r *reel, open []half) (best *twin) {
	most := enough
	for _, h := range open {
		// The pointer went its own way each time. The one of the clip will be in both.
		these, goes := things(h.clip.Frames, h.has)
		those, _ := things(r.frames, 0)
		t, same := &twin{half: h, all: len(these)}, 0.
		twins := document.Twins(these, those)
		for i, p := range twins {
			l := document.Alike(these[i], p)
			if same += l.Same(); len(l.Places) == 0 {
				continue
			}
			if t.unlike++; t.unlike == 1 {
				t.at, t.places = h.clip.Frames[slices.Index(goes, i)].At, l.Places
			}
		}
		if same /= float64(len(these)); same <= most {
			continue
		}
		for i, f := range h.clip.Frames {
			t.pics = append(t.pics, twins[goes[i]].Pointed(f.Pics[h.has].Pointer()))
		}
		best, most = t, same
	}
	return best
}

// things are the pictures in one mode of some frames, without the pointer and each of them
// once, and which of them each frame has.
func things(frames []document.Frame, mode int) (all []*document.Picture, goes []int) {
	for _, f := range frames {
		if p := f.Pics[mode].Bare(); len(all) == 0 || all[len(all)-1] != p {
			all = append(all, p)
		}
		goes = append(goes, len(all)-1)
	}
	return all, goes
}

// lay puts the other half in a clip. The times stay those that the clip has. It says false
// if the clip is no longer what it was.
func (s *studio) lay(t *twin, night bool) bool {
	if s.doc != t.doc {
		return false
	}
	mode := 0
	if err := s.doc.Edit("Record Clip", func(st *document.State) (err error) {
		i := st.Index(t.id)
		if i < 0 || st.Images[i].Clip != t.clip {
			return errors.New("the clip has changed")
		}
		if mode, err = s.sideFor(st, night); err != nil {
			return err
		}
		frames := make([]document.Frame, len(t.pics))
		for k, f := range t.clip.Frames {
			frames[k] = document.Frame{At: f.At, Pics: make([]*document.Picture, len(st.Modes))}
			copy(frames[k].Pics, f.Pics)
			frames[k].Pics[mode] = t.pics[k]
		}
		c, err := document.NewClip(frames, t.clip.End, t.clip.Plays)
		if err != nil {
			return err
		}
		return st.Film(t.id, c)
	}); err != nil {
		return false
	}
	s.follow(false)
	s.choose(t.id)
	s.chooseMode(mode)
	name := document.Quoted(s.now.Images[s.now.Index(t.id)].Name)
	if t.unlike == 0 {
		s.toast.show("Light and dark line up", name+" has both now, all the way.", "circle-check", "", nil)
		return true
	}
	differ := " differ"
	if t.unlike == 1 {
		differ = " differs"
	}
	s.toast.show(thousands(t.unlike)+" of "+count(t.all, "picture")+differ, "Besides the colours, that is.", "triangle-alert", "Show", func() {
		s.front()
		s.choose(t.id)
		s.lines.seek(float64(t.at))
		s.stage.mark(t.places)
	})
	return true
}

// wrapped puts a recording in the file that is open, or in a new one. If it is of one theme,
// a new one has no place for the other.
func (s *studio) wrapped(r *reel, night bool) {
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
		s.missed(err)
		return
	}
	if fresh {
		s.show(doc)
	} else {
		s.follow(false)
	}
	im := s.now.Images[len(s.now.Images)-1]
	s.choose(im.ID)
	s.chooseMode(mode)
	s.recorded(r, im)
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
func (s *studio) recorded(r *reel, im document.Image) {
	look := func() {
		s.front()
		s.choose(im.ID)
	}
	where := "It is " + document.Quoted(im.Name) + " in " + document.Quoted(s.title.Get()) + "."
	if light, dark := sides(s.now.Modes); !r.both && (light >= 0 || dark >= 0) {
		where = "Swap the theme and record the same again, and it has both."
	}
	switch {
	case im.Clip == nil:
		s.toast.show("Nothing moved", "So "+document.Quoted(im.Name)+" is one picture.", "circle-check", "Show", look)
	case r.why != "":
		s.toast.show("It ended after "+brief(im.Clip.End), r.why, "triangle-alert", "Show", look)
	default:
		s.toast.show("Recorded "+brief(im.Clip.End), where, "circle-check", "Show", look)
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
	it := s.item(name)
	switch doing := s.recorder.doing.Load(); {
	case doing == 0:
	case doing == filming && name == "record", doing == stepping && name == "steps":
		it.Label = "End the Recording"
	case doing == stepping && name == s.nextStep():
		it.Label = "Take the Next Step"
	default:
		it.Disabled = true
	}
	return it
}
