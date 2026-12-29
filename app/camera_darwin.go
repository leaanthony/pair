package main

import (
	"errors"
	"image"
	"math"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/leaanthony/pair/app/internal/document"
)

type (
	cgPoint struct{ X, Y float64 }
	cgSize  struct{ W, H float64 }
	cgRect  struct {
		Origin cgPoint
		Size   cgSize
	}
)

// quartz is what the camera needs of the system. What a version of macOS doesn't have is nil.
var quartz struct {
	once             sync.Once
	allowed, request func() bool
	windows          func(options, id uint32) objc.ID // an array of dictionaries, front to back
	image            func(cgRect, uint32, uint32, uint32) objc.ID
	width, height    func(objc.ID) uint
	contextSpace     func(name objc.ID) objc.ID
	context          func(data unsafe.Pointer, w, h, bits, row uint, space objc.ID, info uint32) objc.ID
	drawImage        func(ctx objc.ID, r cgRect, image objc.ID)
	blend            func(ctx objc.ID, mode int32)
	release          func(objc.ID)
	displays         func(cgRect, uint32, *uint32, *uint32) int32 // those that something is on
	mode             func(display uint32) objc.ID
	wide, pixels     func(mode objc.ID) uint // in points, and in pixels
	event            func(source objc.ID) objc.ID
	location         func(event objc.ID) cgPoint
	srgb             objc.ID // the space
	srgbName         objc.ID
	isDark           func() bool
	setDark          func(bool)
	connection       func() int32
	query            func(connection int32, windows objc.ID, options int32) objc.ID
	results          func(query objc.ID) objc.ID
	advance          func(iterator objc.ID) bool
	parent           func(iterator objc.ID) uint32
}

func openQuartz() {
	q := &quartz
	load := func(path string, fns map[string]any) uintptr {
		lib, err := purego.Dlopen(path, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return 0
		}
		for name, fn := range fns {
			if at, err := purego.Dlsym(lib, name); err == nil && at != 0 {
				purego.RegisterFunc(fn, at)
			}
		}
		return lib
	}
	cg := load("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", map[string]any{
		"CGPreflightScreenCaptureAccess": &q.allowed, "CGRequestScreenCaptureAccess": &q.request,
		"CGWindowListCopyWindowInfo": &q.windows, "CGWindowListCreateImage": &q.image,
		"CGImageGetWidth": &q.width, "CGImageGetHeight": &q.height,
		"CGColorSpaceCreateWithName": &q.contextSpace, "CGBitmapContextCreate": &q.context, "CGContextDrawImage": &q.drawImage, "CGContextSetBlendMode": &q.blend,
		"CGGetDisplaysWithRect": &q.displays, "CGDisplayCopyDisplayMode": &q.mode, "CGDisplayModeGetWidth": &q.wide, "CGDisplayModeGetPixelWidth": &q.pixels,
		"CGEventCreate": &q.event, "CGEventGetLocation": &q.location,
	})
	load("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", map[string]any{"CFRelease": &q.release})
	load("/System/Library/Frameworks/ScreenCaptureKit.framework/ScreenCaptureKit", nil)
	load("/System/Library/PrivateFrameworks/SkyLight.framework/SkyLight", map[string]any{
		"SLSGetAppearanceThemeLegacy": &q.isDark, "SLSSetAppearanceThemeLegacy": &q.setDark,
		"SLSMainConnectionID": &q.connection, "SLSWindowQueryWindows": &q.query, "SLSWindowQueryResultCopyWindows": &q.results,
		"SLSWindowIteratorAdvance": &q.advance, "SLSWindowIteratorGetParentID": &q.parent,
	})
	if at, err := purego.Dlsym(cg, "kCGColorSpaceSRGB"); err == nil && at != 0 {
		q.srgbName = **(**objc.ID)(unsafe.Pointer(&at))
		q.srgb = q.contextSpace(q.srgbName)
	}
}

func newCamera(dark func() bool, room func(near image.Rectangle) image.Rectangle) camera {
	q := &quartz
	q.once.Do(openQuartz)
	x := &maccamera{}
	c := camera{front: x.front, take: x.take, pointer: x.pointer, dark: dark, setDark: scriptDark,
		allowed: func() bool { return q.allowed == nil || q.allowed() }, ask: x.ask}
	if objc.GetClass("SCScreenshotManager") != 0 { // or this app's own windows would be in the picture
		c.room = room
	}
	if q.isDark != nil { // it knows at once
		c.dark = q.isDark
	}
	if q.isDark != nil && q.setDark != nil {
		c.setDark = func(on bool) error { q.setDark(on); return nil }
	}
	return c
}

// maccamera keeps what it knows of the last window, as one is mostly taken several times.
type maccamera struct {
	mu     sync.Mutex
	asked  bool
	last   sight   // the one that was in front
	taken  sight   // what the filter is for
	filter objc.ID // what the system wants to know of it
	screen cgPoint // where the screen is that it is on
	bounds cgRect  // of what is in the last picture
	scale  float64 // and how many pixels that has for a point
}

// sight is what belongs in the picture of a window, or of a part of a screen.
type sight struct {
	seen
	part bool      // it is one of a screen
	bars []uint32  // windows that a window has its bars in, or those of this app that are in the picture of a screen
	room cgRect    // what all of them take
	on   []display // where that is
}

// display is one of the screens. It can have more pixels than points.
type display struct {
	id           uint32
	wide, pixels uint
}

// displaysOf are those that something is on.
func displaysOf(room cgRect) (on []display) {
	q := &quartz
	if q.displays == nil || q.mode == nil || q.wide == nil || q.pixels == nil {
		return nil
	}
	var ids [16]uint32
	var n uint32
	if q.displays(room, uint32(len(ids)), &ids[0], &n) != 0 {
		return nil
	}
	for _, id := range ids[:n] {
		if m := q.mode(id); m != 0 {
			on = append(on, display{id, q.wide(m), q.pixels(m)})
			q.release(m)
		}
	}
	return on
}

// same says whether the filter for one does for the other. A window alone may move, but not to
// another screen, as the filter has the scale of the first.
func (a sight) same(b sight) bool {
	return a.id == b.id && a.part == b.part && a.room.Size == b.room.Size && slices.Equal(a.bars, b.bars) && slices.Equal(a.on, b.on) && (a.alone() || a.room == b.room)
}

// alone says that it is one window, and nothing of a screen.
func (a sight) alone() bool { return !a.part && len(a.bars) == 0 }

func alone(w seen) sight { return sight{seen: w, room: cgRect{w.at, w.size}} }

// partOf is a part of a screen. The windows of this app that float over others are not in its
// picture, but its main one is.
func partOf(at image.Rectangle) sight {
	s := sight{part: true, room: cgRect{cgPoint{float64(at.Min.X), float64(at.Min.Y)}, cgSize{float64(at.Dx()), float64(at.Dy())}}}
	for _, w := range listed(onScreen|noDesktop, 0) {
		if w.layer == 0 && w.pid == uint32(os.Getpid()) {
			s.bars = append(s.bars, w.id)
		}
	}
	return s
}

// ask has the system ask, which it does once. After that there are only its settings.
func (x *maccamera) ask() {
	x.mu.Lock()
	again := x.asked
	x.asked = true
	x.mu.Unlock()
	if quartz.request != nil && !quartz.request() && again {
		_ = exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture").Start()
	}
}

// pooled runs fn with a pool for what the system makes on the way.
func pooled(fn func()) {
	runtime.LockOSThread() // a pool belongs to its thread
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("release"))
	fn()
}

// seen is a window as the system lists it.
type seen struct {
	id, pid, layer uint32
	shared         bool
	alpha          float64
	app, name      string
	at             cgPoint
	size           cgSize
}

func readSeen(d objc.ID) (w seen) {
	get := func(of objc.ID, key string) objc.ID { return of.Send(objc.RegisterName("objectForKey:"), text(key)) }
	number := func(of objc.ID, key string) float64 {
		if n := get(of, key); n != 0 {
			return objc.Send[float64](n, objc.RegisterName("doubleValue"))
		}
		return 0
	}
	w = seen{id: uint32(number(d, "kCGWindowNumber")), pid: uint32(number(d, "kCGWindowOwnerPID")), layer: uint32(int32(number(d, "kCGWindowLayer"))),
		shared: number(d, "kCGWindowSharingState") != 0, alpha: number(d, "kCGWindowAlpha")}
	if name := get(d, "kCGWindowOwnerName"); name != 0 {
		w.app = objc.Send[string](name, objc.RegisterName("UTF8String"))
	}
	if title := get(d, "kCGWindowName"); title != 0 {
		w.name = objc.Send[string](title, objc.RegisterName("UTF8String"))
	}
	if b := get(d, "kCGWindowBounds"); b != 0 {
		w.at, w.size = cgPoint{number(b, "X"), number(b, "Y")}, cgSize{number(b, "Width"), number(b, "Height")}
	}
	return w
}

func listed(options, id uint32) (all []seen) {
	pooled(func() {
		list := quartz.windows(options, id)
		if list == 0 {
			return
		}
		defer quartz.release(list)
		for i := range objc.Send[uint](list, objc.RegisterName("count")) {
			all = append(all, readSeen(list.Send(objc.RegisterName("objectAtIndex:"), i)))
		}
	})
	return all
}

const (
	onScreen, oneWindow, noDesktop = 1, 8, 16 // CGWindowListOption
)

func (x *maccamera) front(app string) (aim, error) {
	all, keys := listed(onScreen|noDesktop, 0), keyApp()
	var others []string
	if app != "" {
		keys = 0
		all = slices.DeleteFunc(all, func(w seen) bool {
			other := !called(w.app, app)
			if other && w.works() {
				others = append(others, w.app)
			}
			return other
		})
	}
	w, err := inFront(all, keys, parentOf)
	if errors.Is(err, errNoWindow) {
		err = noWindow(app, others...)
	}
	if err != nil {
		return aim{}, err
	}
	x.mu.Lock()
	x.last = w
	x.mu.Unlock()
	at := func(p cgPoint) image.Point { return image.Pt(int(p.X), int(p.Y)) }
	return aim{id: uintptr(w.id), app: w.app, at: image.Rectangle{Min: at(w.room.Origin), Max: at(cgPoint{w.room.Origin.X + w.room.Size.W, w.room.Origin.Y + w.room.Size.H})}}, nil
}

// keyApp is the app that the keys go to.
func keyApp() (pid uint32) {
	pooled(func() {
		if app := objc.ID(objc.GetClass("NSWorkspace")).Send(objc.RegisterName("sharedWorkspace")).Send(objc.RegisterName("frontmostApplication")); app != 0 {
			pid = uint32(objc.Send[int32](app, objc.RegisterName("processIdentifier")))
		}
	})
	return pid
}

var errNoWindow = noWindow("")

// works says whether someone may work in a window. It is not a menu, the Dock, an app's helper, or
// one of this app.
func (w seen) works() bool {
	return w.layer == 0 && w.pid != uint32(os.Getpid()) && w.alpha != 0 && w.size.W >= 60 && w.size.H >= 40
}

// inFront is the window that someone works in, of those on the screen from front to back: the
// first one of the app with the keys. If that has none here, or is this app, it is the first
// one of all.
func inFront(all []seen, keys uint32, parent func(id uint32) uint32) (sight, error) {
	at := -1
	for i, w := range all {
		if !w.works() {
			continue
		}
		if at < 0 || w.pid == keys {
			at = i
		}
		if w.pid == keys {
			break
		}
	}
	if at < 0 {
		return sight{}, errNoWindow
	}
	for range all { // a sheet belongs to its window, and is in its picture
		up := parent(all[at].id)
		i := slices.IndexFunc(all, func(w seen) bool { return up != 0 && w.id == up && w.pid == all[at].pid })
		if i < 0 || i == at {
			break
		}
		at = i
	}
	for i, w := range all[at+1:] {
		if isBar(all[at], w) {
			at += i + 1
			break
		}
	}
	s := alone(all[at])
	if !s.shared {
		return sight{}, errors.New(s.app + " doesn't let others see that window")
	}
	for _, b := range all[:at] {
		if isBar(b, s.seen) && b.alpha > 0 {
			s.bars = append(s.bars, b.id)
			top := min(s.room.Origin.Y, b.at.Y)
			s.room.Size.H += s.room.Origin.Y - top
			s.room.Origin.Y = top
		}
	}
	return s, nil
}

// isBar says whether a window has the bars of another one. An app that fills the screen has
// them in windows of their own: as wide, on top of the other one and in front of it, and
// without a title.
func isBar(b, of seen) bool {
	return b.pid == of.pid && b.layer == 0 && of.layer == 0 && b.name == "" && of.name != "" && b.at.X == of.at.X && b.size.W == of.size.W &&
		b.size.H < of.size.H && b.at.Y <= of.at.Y && of.at.Y <= b.at.Y+b.size.H+1
}

// parentOf is the window that one is attached to, or 0 if it stands alone or the system
// does not say.
func parentOf(id uint32) (at uint32) {
	q := &quartz
	if q.connection == nil || q.query == nil || q.results == nil || q.advance == nil || q.parent == nil {
		return 0
	}
	pooled(func() {
		one := objc.ID(objc.GetClass("NSNumber")).Send(objc.RegisterName("numberWithUnsignedInt:"), id)
		query := q.query(q.connection(), objc.ID(objc.GetClass("NSArray")).Send(objc.RegisterName("arrayWithObject:"), one), 1)
		if query == 0 {
			return
		}
		defer q.release(query)
		if found := q.results(query); found != 0 {
			defer q.release(found)
			if q.advance(found) {
				at = q.parent(found)
			}
		}
	})
	return at
}

var errGone = errors.New("the window has gone")

func (x *maccamera) take(of aim) (p *document.Picture, err error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if of.part {
		w := partOf(of.at)
		pooled(func() { p, err = x.capture(w) })
		if err == nil {
			x.bounds, x.scale = w.room, float64(p.W)/w.room.Size.W
		}
		return p, err
	}
	at := listed(oneWindow, uint32(of.id))
	if len(at) == 0 {
		return nil, errGone
	}
	w := alone(at[0])
	if l := x.last; l.id == w.id && l.at == w.at && l.size == w.size {
		w = l
	}
	pooled(func() {
		if objc.GetClass("SCScreenshotManager") != 0 {
			if p, err = x.capture(w); err != nil && len(w.bars) > 0 { // rather without them than not at all
				w = alone(at[0])
				x.last = w
				p, err = x.capture(w)
			}
			return
		}
		w = alone(at[0])
		if quartz.image == nil {
			err = errors.New("this version of macOS takes no pictures of windows")
			return
		}
		null := cgRect{cgPoint{math.Inf(1), math.Inf(1)}, cgSize{}}
		im := quartz.image(null, oneWindow, w.id, 1|8) // without its shadow, at the best resolution
		if im == 0 {
			err = errGone
			return
		}
		defer quartz.release(im)
		p, err = drawnImage(im)
	})
	if err == nil && w.room.Size.W > 0 {
		x.bounds, x.scale = w.room, float64(p.W)/w.room.Size.W
	}
	return p, err
}

// pointer is where the pointer is in the last picture.
func (x *maccamera) pointer(aim) (p document.Pointer) {
	x.mu.Lock()
	defer x.mu.Unlock()
	q := &quartz
	if q.event == nil || q.location == nil {
		return p
	}
	if e := q.event(0); e != 0 {
		defer q.release(e)
		at := q.location(e)
		p = document.Pointer{X: int(math.Floor((at.X - x.bounds.Origin.X) * x.scale)), Y: int(math.Floor((at.Y - x.bounds.Origin.Y) * x.scale)), Scale: x.scale}
	}
	return p
}

// answer waits for what the system hands over on a thread of its own.
func answer(what string, ask func(done objc.Block)) (objc.ID, error) {
	type said struct {
		got objc.ID
		err string
	}
	ch := make(chan said, 1)
	var over atomic.Bool
	block := objc.NewBlock(func(_ objc.Block, got, wrong objc.ID) {
		if over.Swap(true) { // nobody waits for it any more
			return
		}
		if wrong != 0 {
			ch <- said{err: objc.Send[string](wrong.Send(objc.RegisterName("localizedDescription")), objc.RegisterName("UTF8String"))}
			return
		}
		ch <- said{got: got.Send(objc.RegisterName("retain"))}
	})
	ask(block)
	var s said
	select {
	case s = <-ch:
	case <-time.After(5 * time.Second):
		if !over.Swap(true) { // the block stays, for an answer that comes later
			return 0, errors.New("macOS did not " + what)
		}
		s = <-ch
	}
	block.Release()
	if s.err != "" {
		return 0, errors.New(s.err)
	}
	return s.got, nil
}

// capture is for macOS 14 and later.
func (x *maccamera) capture(w sight) (*document.Picture, error) {
	w.on = displaysOf(w.room)
	if x.filter == 0 || !x.taken.same(w) {
		if x.filter != 0 {
			x.filter.Send(objc.RegisterName("release"))
			x.filter = 0
		}
		content, err := answer("say which windows there are", func(done objc.Block) {
			objc.ID(objc.GetClass("SCShareableContent")).Send(objc.RegisterName("getShareableContentExcludingDesktopWindows:onScreenWindowsOnly:completionHandler:"), true, false, done)
		})
		if err != nil {
			return nil, err
		}
		defer content.Send(objc.RegisterName("release"))
		if x.filter, x.screen = filterFor(w, content); x.filter == 0 {
			return nil, errGone
		}
		x.taken = w
	}
	room := objc.Send[cgRect](x.filter, objc.RegisterName("contentRect"))
	if !w.alone() { // or that is the whole screen
		room = cgRect{cgPoint{w.room.Origin.X - x.screen.X, w.room.Origin.Y - x.screen.Y}, w.room.Size}
	}
	scale := float64(objc.Send[float32](x.filter, objc.RegisterName("pointPixelScale")))
	how := objc.ID(objc.GetClass("SCStreamConfiguration")).Send(objc.RegisterName("alloc")).Send(objc.RegisterName("init"))
	defer how.Send(objc.RegisterName("release"))
	how.Send(objc.RegisterName("setWidth:"), uint(math.Round(room.Size.W*scale)))
	how.Send(objc.RegisterName("setHeight:"), uint(math.Round(room.Size.H*scale)))
	how.Send(objc.RegisterName("setShowsCursor:"), false)
	how.Send(objc.RegisterName("setIgnoreShadowsSingleWindow:"), true)
	how.Send(objc.RegisterName("setIgnoreGlobalClipSingleWindow:"), true) // or what is over the screen's edge is cut off
	if !w.alone() {
		how.Send(objc.RegisterName("setSourceRect:"), room)
		how.Send(objc.RegisterName("setIgnoreShadowsDisplay:"), !w.part)
	}
	how.Send(objc.RegisterName("setShouldBeOpaque:"), w.part)
	how.Send(objc.RegisterName("setCaptureResolution:"), 1) // SCCaptureResolutionBest
	how.Send(objc.RegisterName("setColorSpaceName:"), quartz.srgbName)
	im, err := answer("hand over the picture", func(done objc.Block) {
		objc.ID(objc.GetClass("SCScreenshotManager")).Send(objc.RegisterName("captureImageWithFilter:configuration:completionHandler:"), x.filter, how, done)
	})
	if err != nil {
		return nil, err
	}
	defer im.Send(objc.RegisterName("release"))
	return drawnImage(im)
}

// filterFor tells the system what to have in a picture. If that is not one window alone, it is
// a part of a screen, and screen is where that one starts.
func filterFor(w sight, content objc.ID) (filter objc.ID, screen cgPoint) {
	each := func(list string, do func(objc.ID)) {
		all := content.Send(objc.RegisterName(list))
		for i := range objc.Send[uint](all, objc.RegisterName("count")) {
			do(all.Send(objc.RegisterName("objectAtIndex:"), i))
		}
	}
	made := objc.ID(objc.GetClass("SCContentFilter"))
	var itself, on objc.ID
	parts := objc.ID(objc.GetClass("NSMutableArray")).Send(objc.RegisterName("array"))
	each("windows", func(one objc.ID) {
		id := objc.Send[uint32](one, objc.RegisterName("windowID"))
		if id == w.id {
			itself = one
		}
		if id == w.id || slices.Contains(w.bars, id) {
			parts.Send(objc.RegisterName("addObject:"), one)
		}
	})
	if itself == 0 && !w.part {
		return 0, screen
	}
	if w.alone() {
		return made.Send(objc.RegisterName("alloc")).Send(objc.RegisterName("initWithDesktopIndependentWindow:"), itself), screen
	}
	each("displays", func(one objc.ID) {
		f := objc.Send[cgRect](one, objc.RegisterName("frame"))
		if x, y := w.room.Origin.X+w.room.Size.W/2-f.Origin.X, w.room.Origin.Y+w.room.Size.H/2-f.Origin.Y; x >= 0 && y >= 0 && x < f.Size.W && y < f.Size.H {
			on, screen = one, f.Origin
		}
	})
	if on == 0 {
		return 0, screen
	}
	if w.part {
		mine := objc.ID(objc.GetClass("NSMutableArray")).Send(objc.RegisterName("array"))
		each("applications", func(one objc.ID) {
			if objc.Send[int32](one, objc.RegisterName("processID")) == int32(os.Getpid()) {
				mine.Send(objc.RegisterName("addObject:"), one)
			}
		})
		return made.Send(objc.RegisterName("alloc")).Send(objc.RegisterName("initWithDisplay:excludingApplications:exceptingWindows:"), on, mine, parts), screen
	}
	return made.Send(objc.RegisterName("alloc")).Send(objc.RegisterName("initWithDisplay:includingWindows:"), on, parts), screen
}

// drawnImage is an image of the system's as a picture, in sRGB.
func drawnImage(im objc.ID) (*document.Picture, error) {
	q := &quartz
	w, h := q.width(im), q.height(im)
	if w == 0 || h == 0 || w > 1<<16 || h > 1<<16 {
		return nil, errors.New("the picture is empty")
	}
	pix := make([]byte, w*h*4)
	ctx := q.context(unsafe.Pointer(&pix[0]), w, h, 8, w*4, q.srgb, 2|2<<12) // alpha first and multiplied in, little end first
	if ctx == 0 {
		return nil, errors.New("the picture can't be read")
	}
	q.blend(ctx, 17) // kCGBlendModeCopy
	q.drawImage(ctx, cgRect{Size: cgSize{float64(w), float64(h)}}, im)
	q.release(ctx)
	straight(pix, true)
	return document.NewPicture(int(w), int(h), pix), nil
}

// scriptDark asks an app of the system's to swap the theme, which asks the person first.
func scriptDark(on bool) error {
	to := "false"
	if on {
		to = "true"
	}
	if out, err := exec.Command("osascript", "-e", `tell application "System Events" to tell appearance preferences to set dark mode to `+to).CombinedOutput(); err != nil {
		return errors.New("the system did not swap the theme: " + string(out))
	}
	return nil
}
