package main

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os/exec"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/image/tiff"
)

// canPaste is whether a picture can come from the clipboard.
const canPaste = true

// clipboardPNG is the picture on the clipboard, as a PNG. A screenshot is there as one.
// Some apps leave only a TIFF.
func clipboardPNG() ([]byte, error) { return boardPNG("") }

// boardPNG is the picture on a pasteboard with a name, or on the clipboard without one.
func boardPNG(board string) ([]byte, error) {
	if raw := boardData(board, "public.png"); len(raw) > 0 {
		return raw, nil
	}
	if raw := boardData(board, "public.tiff"); len(raw) > 0 {
		im, err := tiff.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, errors.New("the picture on the clipboard can't be read")
		}
		var b bytes.Buffer
		if err := png.Encode(&b, im); err != nil {
			return nil, err
		}
		return b.Bytes(), nil
	}
	return nil, errors.New("there is no picture on the clipboard")
}

// clipboardFiles are the files on the clipboard, as the Finder copies them.
func clipboardFiles() []string { return boardFiles("") }

func boardFiles(board string) (paths []string) {
	runtime.LockOSThread() // a pool belongs to its thread
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("release"))
	items := pasteboard(board).Send(objc.RegisterName("pasteboardItems"))
	for i := range objc.Send[uint](items, objc.RegisterName("count")) {
		at := items.Send(objc.RegisterName("objectAtIndex:"), i).Send(objc.RegisterName("stringForType:"), text("public.file-url"))
		if at == 0 {
			continue
		}
		// The Finder names a file by its number on the disk, and this finds its path.
		file := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("URLWithString:"), at).Send(objc.RegisterName("filePathURL"))
		if path := file.Send(objc.RegisterName("path")); path != 0 {
			paths = append(paths, objc.Send[string](path, objc.RegisterName("UTF8String")))
		}
	}
	return paths
}

func boardData(board, kind string) []byte {
	runtime.LockOSThread() // a pool belongs to its thread
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("release"))
	data := pasteboard(board).Send(objc.RegisterName("dataForType:"), text(kind))
	if data == 0 {
		return nil
	}
	n := objc.Send[uint](data, objc.RegisterName("length"))
	p := objc.Send[unsafe.Pointer](data, objc.RegisterName("bytes"))
	if n == 0 || p == nil {
		return nil
	}
	return bytes.Clone(unsafe.Slice((*byte)(p), n))
}

func pasteboard(name string) objc.ID {
	boards := objc.ID(objc.GetClass("NSPasteboard"))
	if name == "" {
		return boards.Send(objc.RegisterName("generalPasteboard"))
	}
	return boards.Send(objc.RegisterName("pasteboardWithName:"), text(name))
}

func text(s string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), s)
}

var listening sync.Once

// listen hears what FluidUI's view doesn't: files that are over the window but not dropped
// yet. There must be a window already.
func listen(over func(bool)) {
	listening.Do(func() {
		if view := objc.GetClass("FluidUIWailsContentView"); view != 0 { // a later FluidUI may have another
			watchDrags(view, over)
		}
	})
}

// watchDrags says when files come over the view, and when they no longer are.
func watchDrags(view objc.Class, over func(bool)) {
	lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	var answer func(class objc.Class, name objc.SEL, with objc.IMP, types string) objc.IMP
	purego.RegisterLibFunc(&answer, lib, "class_replaceMethod")
	answer(view, objc.RegisterName("draggingEntered:"), objc.NewIMP(func(objc.ID, objc.SEL, objc.ID) uintptr {
		over(true)
		return 1 // NSDragOperationCopy, as FluidUI answers
	}), "Q@:@")
	for _, name := range []string{"draggingExited:", "draggingEnded:"} {
		answer(view, objc.RegisterName(name), objc.NewIMP(func(objc.ID, objc.SEL, objc.ID) { over(false) }), "v@:@")
	}
}

// reveal shows a file in the Finder.
func reveal(path string) { _ = exec.Command("open", "-R", path).Start() }

// The app is in the Dock while its window is there.

func hasTray(time.Duration) bool { return true }

func hasHotkeys() (can, change bool) { return true, true }

func untilUp() func(keys string) { return nil } // one that is held down counts once

func handBack() {} // the menu bar leaves the keys where they are

const canLogin = true

// dock is for the main thread.
var dock struct {
	left bool
	once sync.Once
}

// leaveDock takes the app out of the Dock and gives the focus back to the app before it.
// Its small windows can still show. Call it on the main thread, with the window put away.
func leaveDock() {
	app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
	giveBack := func(leave func()) {
		if objc.Send[bool](app, objc.RegisterName("isActive")) {
			app.Send(objc.RegisterName("hide:"), objc.ID(0))
		}
		leave()
		app.Send(objc.RegisterName("unhideWithoutActivation"))
	}
	giveBack(func() {
		objc.Send[bool](app, objc.RegisterName("setActivationPolicy:"), 1) // NSApplicationActivationPolicyAccessory
	})
	dock.left = true
	dock.once.Do(func() { // Wails asks for the focus when the app starts, also without a window, and can get it later
		center := objc.ID(objc.GetClass("NSNotificationCenter")).Send(objc.RegisterName("defaultCenter"))
		center.Send(objc.RegisterName("addObserverForName:object:queue:usingBlock:"), text("NSApplicationDidBecomeActiveNotification"), objc.ID(0), objc.ID(0),
			objc.NewBlock(func(objc.Block, objc.ID) {
				application.InvokeAsync(func() {
					if dock.left {
						giveBack(func() {})
					}
				})
			}))
	})
}

// enterDock is the way back.
func enterDock() {
	dock.left = false
	app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
	objc.Send[bool](app, objc.RegisterName("setActivationPolicy:"), 0) // NSApplicationActivationPolicyRegular
	app.Send(objc.RegisterName("activateIgnoringOtherApps:"), true)
}

// atLogin calls quiet if the system starts the app because someone has logged in: on the
// main thread, before there is a window. The system says so only in the event that it
// starts the app with.
func atLogin(quiet func()) {
	center := objc.ID(objc.GetClass("NSNotificationCenter")).Send(objc.RegisterName("defaultCenter"))
	center.Send(objc.RegisterName("addObserverForName:object:queue:usingBlock:"), text("NSApplicationDidFinishLaunchingNotification"), objc.ID(0), objc.ID(0),
		objc.NewBlock(func(objc.Block, objc.ID) {
			code := func(s string) uint32 { return uint32(s[0])<<24 | uint32(s[1])<<16 | uint32(s[2])<<8 | uint32(s[3]) }
			event := objc.ID(objc.GetClass("NSAppleEventManager")).Send(objc.RegisterName("sharedAppleEventManager")).Send(objc.RegisterName("currentAppleEvent"))
			if event == 0 || objc.Send[uint32](event, objc.RegisterName("eventID")) != code("oapp") {
				return
			}
			why := event.Send(objc.RegisterName("paramDescriptorForKeyword:"), code("prdt"))
			if why != 0 && objc.Send[uint32](why, objc.RegisterName("enumCodeValue")) == code("lgit") {
				quiet()
			}
		}))
}

// keepKeys and smallStyle are for Windows, and shadeOf is for Linux.
func keepKeys(bool) {}

const smallStyle = 0

func shadeOf(*application.WebviewWindow) image.Point { return image.Point{} }

// spread has a window cover a screen, with the menu bar and the Dock. Wails makes none larger than
// what these leave. It comes before the first picture is drawn in it.
func spread(w *application.WebviewWindow, over *application.Screen) {
	at := image.Rect(0, 0, over.Bounds.Width, over.Bounds.Height).Add(image.Pt(over.Bounds.X, over.Bounds.Y))
	objc.ID(uintptr(w.NativeWindow())).Send(objc.RegisterName("setFrame:display:"), fromBelow(at), true)
}

// fromBelow is a place on the screens as AppKit counts, with heights that go up from the lower edge
// of the first screen.
func fromBelow(at image.Rectangle) cgRect {
	first := objc.ID(objc.GetClass("NSScreen")).Send(objc.RegisterName("screens")).Send(objc.RegisterName("firstObject"))
	if first == 0 {
		return cgRect{}
	}
	high := objc.Send[cgRect](first, objc.RegisterName("frame")).Size.H
	return cgRect{cgPoint{float64(at.Min.X), high - float64(at.Max.Y)}, cgSize{float64(at.Dx()), float64(at.Dy())}}
}

// lift gives a small window its title, which Wails leaves out if there is no frame. It is in
// front already.
func lift(w *application.WebviewWindow, p floating) {
	application.InvokeAsync(func() {
		window := objc.ID(uintptr(w.NativeWindow()))
		window.Send(objc.RegisterName("setTitle:"), text(p.title))
		if p.covers != nil { // but what it covers goes on as if it was seen. A web page would stop otherwise
			window.Send(objc.RegisterName("setOpaque:"), false)
		}
	})
}

// noGlass says whether someone asked for windows that nothing shines through.
func noGlass() bool {
	return objc.Send[bool](objc.ID(objc.GetClass("NSWorkspace")).Send(objc.RegisterName("sharedWorkspace")), objc.RegisterName("accessibilityDisplayShouldReduceTransparency"))
}
