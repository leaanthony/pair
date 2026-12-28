package main

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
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
	quit  atomic.Bool // the app quits once the recording is in the file

	mu    sync.Mutex // held while a step is taken
	steps *reel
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
	long   int    // in milliseconds
	why    string // it ended before it was told to
}

func (s *studio) recording() bool { return s.recorder.doing.Load() != 0 }

// toggleRecording starts to film the window in front, or ends what is being recorded.
func (s *studio) toggleRecording() {
	if s.recorder.doing.CompareAndSwap(0, filming) {
		go s.film()
		return
	}
	s.endRecording()
}

// toggleSteps starts a clip that is made step by step, or ends what is being recorded.
func (s *studio) toggleSteps() {
	if !s.recorder.doing.CompareAndSwap(0, stepping) {
		s.endRecording()
		return
	}
	s.recorder.mu.Lock()
	s.recorder.steps = &reel{both: s.camera.setDark != nil}
	s.recorder.mu.Unlock()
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

// add puts what a window looks like from a moment on in the film.
func (r *reel) add(at int, pics ...*document.Picture) {
	f := document.Frame{At: at}
	for i, p := range pics {
		q := r.films[i].Add(p.W, p.H, p.Pix())
		if q.Space == nil {
			q.Space, q.Profile = p.Space, p.Profile
		}
		f.Pics = append(f.Pics, q)
	}
	r.frames = append(r.frames, f)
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
func (s *studio) film() {
	select {
	case <-s.recorder.stop: // which was meant for the one before
	default:
	}
	r, err := s.filmed()
	s.recorder.doing.Store(0)
	s.post(func() {
		defer s.quitAfter()
		if err != nil {
			s.missed(err)
			return
		}
		s.wrap(r)
	})
}

// quitAfter goes on with quitting, if that waited for the end of a recording.
func (s *studio) quitAfter() {
	if s.recorder.quit.Swap(false) && s.app != nil {
		go s.app.Quit()
	}
}

func (s *studio) filmed() (*reel, error) {
	if !s.camera.allowed() {
		return nil, errNotAllowed
	}
	w, err := s.camera.front()
	if err != nil {
		return nil, err
	}
	r, start := &reel{of: w, dark: s.camera.dark()}, time.Now()
	last, err := s.camera.take(w)
	if err != nil {
		return nil, err
	}
	r.add(0, last)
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
		at := time.Since(start)
		r.long = int(at.Milliseconds())
		p, err := s.camera.take(w)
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
		r.add(r.long, p)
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
	if !s.recorder.mu.TryLock() {
		return // the one before is still being taken
	}
	defer s.recorder.mu.Unlock()
	r := s.recorder.steps
	if r == nil { // it was the last
		return
	}
	first, err := s.snap()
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
	r.add(r.long, pics...)
	r.long += stepLasts
	n := len(r.frames)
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
	s.recorder.mu.Lock()
	r := s.recorder.steps
	s.recorder.steps = nil
	s.recorder.mu.Unlock()
	if r == nil { // it was ended already
		return
	}
	s.recorder.doing.Store(0)
	s.post(func() {
		defer s.quitAfter()
		if len(r.frames) == 0 {
			s.toast.show("No steps were taken", "So there is no clip.", "footprints", "", nil)
			return
		}
		s.wrap(r)
	})
}

// wrap puts a recording in the file that is open, or in a new one. If it is of one theme,
// that has no place for the other.
func (s *studio) wrap(r *reel) {
	night := r.dark
	if b := r.frames[0].Pics[0].Brightness(); !r.both && math.Abs(b-.5) > .1 { // an app can have a theme of its own
		night = b < .5
	}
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
	switch {
	case im.Clip == nil:
		s.toast.show("Nothing moved", "So "+document.Quoted(im.Name)+" is one picture.", "circle-check", "Show", look)
	case r.why != "":
		s.toast.show("The recording ended after "+brief(im.Clip.End), r.why+" "+where, "triangle-alert", "Show", look)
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
