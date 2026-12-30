package main

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
	"github.com/wailsapp/wails/v3/pkg/application"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/skins"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"
)

// studio is the window and what it shows. Its fields belong to the UI thread: what
// takes time is done away from it, by work, and comes back with post.
type studio struct {
	app    *application.App
	window *application.WebviewWindow
	view   *window.View
	family skins.Family
	post   func(func())
	aside  func(func()) // runs something on the UI thread, with a frame or without. Tests have none
	front  func()       // brings the window back, for something to be seen
	quit   func()       // ends the app, unless something would be lost by it
	copied struct {     // what is on the clipboard
		files func() []string
		png   func() ([]byte, error)
	}
	queue struct { // what was posted and is still to be done
		sync.Mutex
		work   []func()
		since  time.Time // when it stopped being empty
		posted bool      // the next frame will do it
		later  bool      // it is to be looked at again
		alone  bool      // it goes on without a view
		asked  bool      // the window is to be seen, once it can be
	}
	ask  asker
	kept settings

	doc          *document.Document // nil on the welcome screen
	now          *document.State    // the document as it is shown
	image        int                // the ID of the image shown, or 0
	mode, mirror int                // the mode shown, and the one that it turns over to
	problems     []document.Problem
	trouble      map[int]string // what is wrong with each image, in a few words

	sky      *sky
	strip    *strip
	stage    *stage
	lines    *timeline
	modes    *segments
	views    *segments
	zoom     *segments
	inspect  *inspector
	packer   *packer
	pictures *bitmaps // as they are
	thumbs   *bitmaps // and small ones
	counts   map[changeKey]int
	scale    float64 // the screen's pixels to a point
	unseen   bool    // the window is away
	systemIs bool    // the system is in its dark appearance
	dark     bool    // and so is the window, while no picture decides, until someone turns it

	todo    []job
	working bool
	busy    *ui.Property[bool]
	busyOn  *ui.Property[string]

	opened, bare, missing *ui.Property[bool] // a document is open, with no images; the picture shown is not there yet
	title, subtitle       *ui.Property[string]
	missingText, getIt    *ui.Property[string] // and what to do about that
	missingFilm           *ui.Property[bool]   // it is one of a clip
	dragging              bool                 // files are over the window
	away                  bool                 // a dialog of the system's is open
	alone                 bool                 // the picture alone, with the panels put away
	panels                *ui.Property[bool]

	noted   notice
	prompt  prompt
	unsaved unsaved
	updates *updates

	camera   camera
	glimpse  camera // for the glass of the capture bar, which looks while the other one takes something
	toast    toast
	picker   *picker
	keys     hotkeys
	agents   agents
	tray     tray
	login    login
	recorder recorder
	eye      sync.Mutex                 // held while pictures are taken, as the theme may be swapped for them
	ownTheme atomic.Pointer[bool]       // of the system, whether it is dark, while it has the other one for a picture
	swaps    sync.Mutex                 // held while it gets one or the other
	coming   coming                     // what was taken and is not in the file yet
	taken    map[*document.Picture]bool // the pictures that were taken here, and whether the system was dark
	last     shot
	differ   differing              // the last two that belong together. It goes with eye
	next     atomic.Pointer[func()] // what was asked for while a picture is being taken

	commands    map[string]command
	bar         *macBar           // nil but on a Mac
	frame       func(does string) // what the window's own buttons do
	large, full bool              // the window is maximised, or has the whole screen
	measuring   atomic.Bool

	recentShown [welcomeRecent]*ui.Property[bool]
	current     atomic.Pointer[document.Document] // doc, for the thread that quits
	keeping     chan func()                       // writes the settings, one after another
}

type job struct {
	label string
	do    func() func()
}

func newStudio(app *application.App, kept settings) *studio {
	s := &studio{app: app, front: func() {}, quit: func() { go app.Quit() }, taken: map[*document.Picture]bool{}, family: themes(), kept: kept, now: &document.State{}, trouble: map[int]string{}, counts: map[changeKey]int{}, scale: 2,
		busy: ui.NewProperty(false), busyOn: ui.NewProperty(""), opened: ui.NewProperty(false), bare: ui.NewProperty(false), missing: ui.NewProperty(false),
		title: ui.NewProperty(""), subtitle: ui.NewProperty(""), missingText: ui.NewProperty(""), getIt: ui.NewProperty(""),
		missingFilm: ui.NewProperty(false), panels: ui.NewProperty(false)}
	s.copied.files, s.copied.png = clipboardFiles, clipboardPNG
	s.post = s.queued
	// 80 million pixels are 320 MB. The last few drawn stay whatever their size.
	s.pictures = newBitmaps(func(fn func()) { s.post(fn) }, 6, 80e6)
	s.thumbs = newBitmaps(func(fn func()) { s.post(fn) }, 64, 12e6)
	s.sky = newSky(false)
	s.strip = newStrip(s)
	s.stage = newStage(s)
	s.lines = newTimeline(s)
	s.packer = newPacker(s)
	s.modes, s.views, s.zoom = s.newModes(), s.newViews(), s.newZoom()
	s.inspect = newInspector(s)
	s.noted, s.prompt, s.unsaved = newNotice(s), newPrompt(s), newUnsaved(s)
	s.updates = newUpdates(s)
	s.toast, s.keys, s.agents, s.tray = toast{s: s}, newHotkeys(s), newAgents(s), tray{s: s}
	s.picker = newPicker(s)
	s.recorder.orders = make(chan order, 1)
	s.commands = s.allCommands()
	for i := range s.recentShown {
		s.recentShown[i] = ui.NewProperty(false)
	}
	s.showRecent()
	s.keeping = make(chan func(), 64)
	go func() {
		for write := range s.keeping {
			write()
		}
	}()
	return s
}

// queued has fn run on the UI thread, after what was posted before. Before there is a
// view it waits: on Windows and Linux the file to open is there before the window.
//
// A window that is minimised or put away draws no frames, and Wails 3.3 stops running what
// is posted to it after a while. Then it is done beside the frames.
func (s *studio) queued(fn func()) {
	s.queue.Lock()
	defer s.queue.Unlock()
	if len(s.queue.work) == 0 {
		s.queue.since = time.Now()
	}
	s.queue.work = append(s.queue.work, fn)
	s.wake()
}

// goOn has what is posted be done although there is no window yet. One that has never been
// shown has no view on Linux, and the app can be in the tray for days before it is. But if it
// was asked for meanwhile, for a file, it comes now.
func (s *studio) goOn() {
	s.queue.Lock()
	s.queue.alone = true
	if len(s.queue.work) > 0 {
		s.wake()
	}
	asked := s.queue.asked
	s.queue.asked = false
	s.queue.Unlock()
	if asked {
		s.front()
	}
}

// patience is how long what was posted waits for a frame.
const patience = 80 * time.Millisecond

// wake has what is in the queue be done. The queue is locked.
func (s *studio) wake() {
	if s.view != nil {
		if !s.queue.posted { // or what the work posts would be done in the same frame
			s.queue.posted = true
			s.view.UI.Post(s.inFrame)
		}
		s.view.Invalidate()
	} else if !s.queue.alone {
		return
	}
	if s.aside != nil && !s.queue.later {
		s.queue.later = true
		time.AfterFunc(patience, s.late)
	}
}

// late does what has waited too long for a frame.
func (s *studio) late() {
	s.queue.Lock()
	wait, waiting := patience-time.Since(s.queue.since), len(s.queue.work) > 0
	if s.queue.later = waiting && wait > 0; s.queue.later { // it is newer than that
		time.AfterFunc(wait, s.late)
		waiting = false
	}
	s.queue.Unlock()
	if waiting {
		s.aside(s.drain)
	}
}

// inFrame does what is in the queue, before a frame is drawn.
func (s *studio) inFrame() {
	s.queue.Lock()
	s.queue.posted = false
	s.queue.Unlock()
	s.drain()
}

// drain does what is in the queue, on the UI thread. What that posts comes later.
func (s *studio) drain() {
	s.queue.Lock()
	work := s.queue.work
	s.queue.work = nil
	s.queue.Unlock()
	for _, fn := range work {
		fn()
	}
	s.tray.follow() // there may be no frame to do it in
}

// attach takes the window's view, before its first frame.
func (s *studio) attach(v *window.View) {
	s.queue.Lock()
	s.view = v
	if len(s.queue.work) > 0 {
		s.wake()
	}
	s.queue.Unlock()
	// This has the theme be the app's own. But Wails 3.3 never calls it for a window with
	// Content, so the app asks for itself, and hears of changes in main.
	v.OnSystemPreferences = func(p ui.SystemPreferences) { s.heed(p.Dark) }
	s.askSystem()
	v.Update = func() bool { s.bar.follow(s); s.tray.follow(); s.keys.follow(); return false }
	v.UI.OnKey = s.key
	v.UI.OnActionError = func(e *ui.ActionError) bool { s.post(func() { s.tell(e.Err) }); return true }
	m := ui.DefaultMotion()
	m.Theme = ui.Transition{Duration: .34, Easing: ui.EaseInOut}
	v.UI.Motion = m
	v.UI.TooltipTiming = ui.TooltipTiming{OpenDelay: time.Duration(hintDelay * float64(time.Second)), SkipDelay: 300 * time.Millisecond}
	s.light()
	s.sky.night.set(s.sky.night.to)
	s.themed()
	v.ShowTheme(v.Theme) // or it would start with the system's, and turn
	if drawn {
		v.UI.Post(func() { s.tell(v.UI.AddTree(s.windowButtons())) }) // once the rest is there
	}
}

func (s *studio) redraw() {
	if s.view != nil {
		s.view.Invalidate()
	}
}

func (s *studio) isOpen() bool { return s.doc != nil }

// margins are what the panels take from each side of the window.
func (s *studio) margins() (left, right float64) {
	if s.doc == nil || s.alone {
		return 0, 0
	}
	return edge + leftWide + edge, edge + rightWide + edge
}

const (
	leftWide  = 238.0
	rightWide = 296.0
)

// work runs do away from the UI thread, in the order asked and one at a time, and then
// what it returns on the UI thread. The label shows if it takes a while.
func (s *studio) work(label string, do func() func()) {
	s.todo = append(s.todo, job{label, do})
	s.nextJob()
}

func (s *studio) nextJob() {
	if s.working || len(s.todo) == 0 {
		return
	}
	j := s.todo[0]
	s.todo = s.todo[1:]
	s.working = true
	done := false
	time.AfterFunc(280*time.Millisecond, func() {
		s.post(func() {
			if !done {
				s.busyOn.Set(j.label)
				s.busy.Set(true)
			}
		})
	})
	go func() {
		after := j.do()
		s.post(func() {
			done, s.working = true, false
			s.busy.Set(false)
			if after != nil {
				after()
			}
			s.nextJob()
			s.redraw()
		})
	}()
}

// progress changes the label of the work going on, from any goroutine.
func (s *studio) progress(label string) { s.busyOn.Set(label) }

// show opens a document, or goes back to the welcome screen for nil.
func (s *studio) show(d *document.Document) {
	s.prompt.open.Set(false) // these were about the one before
	s.noted.on.Set(false)
	s.doc = d
	s.current.Store(d)
	s.packer.reset()
	clear(s.counts)
	clear(s.taken)
	s.last = shot{}
	s.stage.fit, s.stage.actual = true, false
	s.alone = false
	s.follow(true)
	s.redraw()
}

// follow has the window show the document as it is now. opened says that it is another
// document than before.
func (s *studio) follow(opened bool) {
	was, wasImage, at := s.now, s.image, s.now.Index(s.image)
	s.now = &document.State{}
	if s.doc != nil {
		s.now = s.doc.State()
	}
	if opened {
		s.image, s.mode, s.mirror, at = 0, 0, 1, 0
		like := daily // a mode that is like the window, if there is one
		if s.sky.night.to > .5 {
			like = nightly
		}
		s.mode = max(0, slices.IndexFunc(s.now.Modes, func(name string) bool { return byName(name) == like }))
	} else {
		s.mode, s.mirror = s.sameMode(was, s.mode), s.sameMode(was, s.mirror)
	}
	s.settleModes()
	if s.now.Index(s.image) < 0 { // it has gone, or there was none: what is in its place
		s.image = 0
		if n := len(s.now.Images); n > 0 {
			s.image = s.now.Images[max(0, min(at, n-1))].ID
		}
	}
	s.problems = s.now.Problems()
	if s.doc == nil {
		s.problems = nil
	}
	s.findTrouble()
	way := 0.0
	if s.image != wasImage || opened {
		if way = 1; !opened && s.now.Index(s.image) < at {
			way = -1
		}
	}
	s.strip.changed(was, opened)
	s.shown(way)
	if s.packer.changed(); s.unseen { // the pictures were taken whole, and are not needed like that any more
		go debug.FreeOSMemory()
	}
	s.opened.Set(s.doc != nil)
	s.bare.Set(s.doc != nil && len(s.now.Images) == 0)
	s.panels.Set(s.doc != nil && !s.alone)
	s.titles()
	s.noted.follow()
}

// sameMode is where a mode of an earlier state is now, by its name.
func (s *studio) sameMode(was *document.State, m int) int {
	if m >= 0 && m < len(was.Modes) {
		if at := slices.Index(s.now.Modes, was.Modes[m]); at >= 0 {
			return at
		}
	}
	return m
}

func (s *studio) settleModes() {
	n := len(s.now.Modes)
	s.mode = max(0, min(s.mode, n-1))
	if s.mirror = max(0, min(s.mirror, n-1)); s.mirror == s.mode && n > 1 {
		s.mirror = (s.mode + 1) % n
	}
}

// shown has everything follow what is chosen. way is as in layer.
func (s *studio) shown(way float64) {
	s.lines.changed(way != 0)
	s.stage.changed(way)
	s.inspect.changed()
	s.light()
	i := s.now.Index(s.image)
	gone := i >= 0 && s.now.Images[i].Pics[s.mode] == nil
	if gone {
		what, film := "picture", s.now.Images[i].Clip != nil
		if film {
			what = "pictures"
		}
		s.missingText.Set(fmt.Sprintf("No %s %s yet", s.modeName(s.mode), what))
		s.getIt.Set(s.howToFill(film))
		s.missingFilm.Set(film)
	}
	s.missing.Set(gone)
	if !s.unseen { // those beside it are likely to be next
		for _, by := range []int{1, -1} {
			if j := i + by; i >= 0 && j >= 0 && j < len(s.now.Images) {
				s.pictures.full(s.now.Images[j].Pics[s.mode])
			}
		}
	}
	s.redraw()
}

func (s *studio) titles() {
	name := "Untitled"
	if s.doc != nil && s.doc.Path() != "" {
		name = strings.TrimSuffix(filepath.Base(s.doc.Path()), filepath.Ext(s.doc.Path()))
	}
	s.title.Set(name)
	images := "No images yet"
	if n := len(s.now.Images); n > 0 {
		images = count(n, "image")
	}
	s.subtitle.Set(images + ", " + count(len(s.now.Modes), "mode"))
	if s.window != nil && s.app != nil {
		if s.doc == nil {
			name = "PAIR Studio"
		} else if !mac {
			name += " - PAIR Studio"
		}
		go s.window.SetTitle(name)
	}
}

// findTrouble sums up in a few words what is wrong with each image.
func (s *studio) findTrouble() {
	clear(s.trouble)
	many := map[int]int{}
	for _, p := range s.problems {
		if p.Image == 0 {
			continue
		}
		if many[p.Image]++; many[p.Image] > 1 {
			s.trouble[p.Image] = fmt.Sprintf("%d things to fix", many[p.Image])
			continue
		}
		im := s.now.Images[s.now.Index(p.Image)]
		text := p.Text
		if p.Mode >= 0 {
			if q := im.Pics[p.Mode]; q == nil {
				text = "No " + s.modeName(p.Mode) + " picture"
			} else {
				text = fmt.Sprintf("%s is %d × %d", s.modeName(p.Mode), q.W, q.H)
			}
		}
		s.trouble[p.Image] = text
	}
}

// choose shows an image.
func (s *studio) choose(id int) {
	from, to := s.now.Index(s.image), s.now.Index(id)
	if to < 0 || id == s.image {
		return
	}
	s.image = id
	way := 1.0
	if to < from {
		way = -1
	}
	s.strip.arrange()
	s.strip.reveal(id)
	s.shown(way)
}

// chooseBy shows the image that is by places further on.
func (s *studio) chooseBy(by int) {
	if n := len(s.now.Images); n > 0 {
		s.choose(s.now.Images[max(0, min(s.now.Index(s.image)+by, n-1))].ID)
	}
}

// chooseMode turns the window to a mode. The one it was in becomes the reflection.
func (s *studio) chooseMode(m int) {
	if m < 0 || m >= len(s.now.Modes) || m == s.mode {
		return
	}
	if m == s.mirror {
		s.mirror = s.mode
	}
	s.mode = m
	s.settleModes()
	s.shown(0)
}

func (s *studio) turnOver() { s.chooseMode(s.mirror) }

func (s *studio) modeName(m int) string {
	if m < 0 || m >= len(s.now.Modes) {
		return ""
	}
	return s.now.Modes[m]
}

type tone int

const (
	unsaid tone = iota
	daily
	nightly
)

// byName is what a mode's name says of it.
func byName(name string) tone {
	name = strings.ToLower(name)
	for _, w := range []string{"dark", "night", "dim", "black", "midnight"} {
		if strings.Contains(name, w) {
			return nightly
		}
	}
	for _, w := range []string{"light", "day", "bright", "white"} {
		if strings.Contains(name, w) {
			return daily
		}
	}
	return unsaid
}

func (s *studio) modeIcon(m int) string {
	switch byName(s.modeName(m)) {
	case nightly:
		return "moon"
	case daily:
		return "sun"
	}
	return "contrast"
}

// isNight says whether a mode is a dark one: by its name, or else by how the image
// looks in it.
func (s *studio) isNight(m int) bool {
	switch byName(s.modeName(m)) {
	case nightly:
		return true
	case daily:
		return false
	}
	p := s.now.Picture(s.image, m)
	if p == nil {
		return s.sky.night.to > .5
	}
	sum, n, pix := 0.0, 0.0, p.Pix()
	for i := 0; i+3 < len(pix); i += max(4, len(pix)/4/2000*4) {
		sum += .2126*float64(pix[i]) + .7152*float64(pix[i+1]) + .0722*float64(pix[i+2])
		n++
	}
	return sum/max(1, n) < 110
}

// askSystem finds out whether the system is dark, for the first frame. One that takes
// its time to answer is heard later.
func (s *studio) askSystem() {
	if s.app == nil { // a test
		return
	}
	said := make(chan bool, 1)
	go func() { said <- s.app.Env.IsDarkMode() }()
	select {
	case dark := <-said:
		s.heed(dark)
	case <-time.After(300 * time.Millisecond):
		go func() {
			dark := <-said
			s.post(func() { s.heed(dark) })
		}()
	}
}

// heed has the window follow the system as that turns dark or light.
func (s *studio) heed(dark bool) {
	if dark != s.systemIs {
		s.systemIs, s.dark = dark, dark
		s.light()
	}
}

// resting is whether it is night in the window while no picture decides that.
func (s *studio) resting() bool {
	switch s.kept.Appearance {
	case "day":
		return false
	case "night":
		return true
	}
	return s.dark
}

// turn is the switch on the welcome screen. For someone who has it always be day, it
// always is night from then on, and the other way round.
func (s *studio) turn(night bool) {
	if night == s.resting() {
		return
	}
	switch s.kept.Appearance {
	case "day":
		s.setAppearance("night")
	case "night":
		s.setAppearance("day")
	default:
		s.dark = night
		s.light()
	}
}

// light makes it day or night in the window.
func (s *studio) light() {
	night := s.resting()
	if s.kept.Appearance == "" && s.doc != nil && len(s.now.Modes) > 0 {
		night = s.isNight(s.mode)
	}
	s.sky.setNight(night)
	s.redraw()
}

// themed turns the panels and the text as the sun sets, and as it comes up. That is
// quick, while the sky takes its time: half-way, the text is as dark as the glass.
func (s *studio) themed() {
	if at := s.sky.night.at; s.sky.night.to > .5 && at > .4 {
		s.view.Theme = s.family.Dark
	} else if s.sky.night.to < .5 && at < .6 {
		s.view.Theme = s.family.Light
	}
}

// share is how many bytes of the file are an image's own, once that is known.
func (s *studio) share(id int) (int, bool) {
	p := s.packer.done
	if p == nil {
		return 0, false
	}
	i := p.State.Index(id)
	if i < 0 {
		return 0, false
	}
	return p.Share(i), true
}

// picture is what the image shown looks like in a mode, in the frame shown.
func (s *studio) picture(mode int) *document.Picture {
	if i := s.now.Index(s.image); i >= 0 && mode >= 0 && mode < len(s.now.Modes) {
		return s.now.Images[i].At(s.lines.frame)[mode]
	}
	return nil
}

// clip is how the image shown moves, or nil.
func (s *studio) clip() *document.Clip {
	if i := s.now.Index(s.image); i >= 0 {
		return s.now.Images[i].Clip
	}
	return nil
}

// edit changes the document in one step, and says what went wrong if it can't.
func (s *studio) edit(label string, change func(*document.State) error) error {
	if s.doc == nil {
		return errors.New("nothing is open")
	}
	if err := s.doc.Edit(label, change); err != nil {
		s.tell(err)
		return err
	}
	if s.doc.State() != s.now {
		s.follow(false)
	}
	return nil
}

func (s *studio) undo() { s.travel(true) }
func (s *studio) redo() { s.travel(false) }

func (s *studio) travel(back bool) {
	if s.doc == nil {
		return
	}
	step := s.doc.Redo
	if back {
		step = s.doc.Undo
	}
	was := s.now
	label, ok := step()
	if !ok {
		return
	}
	s.follow(false)
	if id := touched(was, s.now); id != 0 { // go where it happened
		s.choose(id)
	}
	if s.view != nil {
		word := "Did again: "
		if back {
			word = "Undid: "
		}
		s.view.UI.Announce(word + label)
	}
}

// touched is the first image that is not as it was, or 0.
func touched(was, now *document.State) int {
	old := make(map[int]document.Image, len(was.Images))
	for _, im := range was.Images {
		old[im.ID] = im
	}
	for _, im := range now.Images {
		if o, ok := old[im.ID]; !ok || o.Name != im.Name || len(o.Pics) == len(im.Pics) && (o.Clip != im.Clip || !slices.Equal(o.Pics, im.Pics)) {
			return im.ID
		}
	}
	return 0
}

// Words.

func count(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return thousands(n) + " " + thing + "s"
}

func thousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// sizeText is a size as the Finder has it, in thousands.
func sizeText(n int64) string {
	switch f := float64(n); {
	case n < 1000:
		return fmt.Sprint(n, " B")
	case f < 999.5e3:
		return short(f/1e3) + " KB"
	case f < 999.5e6:
		return short(f/1e6) + " MB"
	default:
		return short(f/1e9) + " GB"
	}
}

// short has three figures at most.
func short(f float64) string {
	switch {
	case f < 9.995:
		return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.2f", f), "0"), ".0")
	case f < 99.95:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", f), ".0")
	}
	return fmt.Sprint(int(math.Round(f)))
}

func percent(part, whole int) string {
	if whole == 0 || part == 0 {
		return "none"
	}
	p := 100 * float64(part) / float64(whole)
	switch {
	case p < .1:
		return "under 0.1%"
	case p < 10:
		return fmt.Sprintf("%.1f%%", p)
	}
	return fmt.Sprintf("%.0f%%", p)
}

// sentence is an error as something to read.
func sentence(err error) string {
	s := strings.TrimSpace(err.Error())
	if s == "" {
		return "Something went wrong."
	}
	r := []rune(s)
	s = strings.ToUpper(string(r[:1])) + string(r[1:])
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}
