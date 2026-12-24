package main

import (
	"bytes"
	"errors"
	"image/png"
	"os/exec"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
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
// yet, and keys let go while Command is held. There must be a window already.
func listen(over func(bool)) {
	listening.Do(func() {
		view := objc.GetClass("FluidUIWailsContentView")
		if view == 0 { // a later FluidUI may have another
			return
		}
		watchDrags(view, over)
		objc.ID(objc.GetClass("NSEvent")).Send(objc.RegisterName("addLocalMonitorForEventsMatchingMask:handler:"), 1<<11, // releases of keys
			objc.NewBlock(func(_ objc.Block, e objc.ID) objc.ID {
				letGo(e, e.Send(objc.RegisterName("window")).Send(objc.RegisterName("firstResponder")), view)
				return e
			}))
	})
}

// letGo tells the view of a key that was let go. With Command held, macOS tells no view,
// and FluidUI repeats a key until it hears: one Command+Backspace removed every image.
func letGo(e, to objc.ID, view objc.Class) {
	const command = 1 << 20
	if objc.Send[uint64](e, objc.RegisterName("modifierFlags"))&command != 0 && objc.Send[bool](to, objc.RegisterName("isKindOfClass:"), view) {
		to.Send(objc.RegisterName("keyUp:"), e)
	}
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
