package main

import (
	"bytes"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/ebitengine/purego/objc"
	"golang.org/x/image/tiff"
)

// TestWatchDrags listens in on a view of its own, which takes drags as FluidUI's does.
func TestWatchDrags(t *testing.T) {
	entered := objc.RegisterName("draggingEntered:")
	view, err := objc.RegisterClass("PAIRStudioTestView", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: entered, Fn: func(objc.ID, objc.SEL, objc.ID) uintptr { return 1 }},
	})
	if err != nil {
		t.Fatal(err)
	}
	var said []bool
	watchDrags(view, func(over bool) { said = append(said, over) })
	v := objc.ID(view).Send(objc.RegisterName("new"))
	defer v.Send(objc.RegisterName("release"))
	if got := objc.Send[uintptr](v, entered, objc.ID(0)); got != 1 {
		t.Errorf("files are taken as %d, want a copy, 1", got)
	}
	v.Send(objc.RegisterName("draggingExited:"), objc.ID(0))
	objc.Send[uintptr](v, entered, objc.ID(0))
	v.Send(objc.RegisterName("draggingEnded:"), objc.ID(0))
	if want := []bool{true, false, true, false}; !slices.Equal(said, want) {
		t.Errorf("it said %v, want %v", said, want)
	}
}

// TestLetGo has the view hear of keys let go while Command is held, but not twice of others,
// which macOS tells it of itself.
func TestLetGo(t *testing.T) {
	flags, heard := uint64(0), 0
	class := func(name string, method string, fn any) objc.Class {
		c, err := objc.RegisterClass(name, objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{{Cmd: objc.RegisterName(method), Fn: fn}})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	view := class("PAIRStudioTestKeys", "keyUp:", func(objc.ID, objc.SEL, objc.ID) { heard++ })
	event := class("PAIRStudioTestEvent", "modifierFlags", func(objc.ID, objc.SEL) uint64 { return flags })
	v, e := objc.ID(view).Send(objc.RegisterName("new")), objc.ID(event).Send(objc.RegisterName("new"))
	letGo(e, v, view)
	if heard != 0 {
		t.Error("the view heard twice of a key without Command")
	}
	flags = 1<<20 | 1<<8
	letGo(e, v, view)
	if heard != 1 {
		t.Errorf("the view heard %d times of a key with Command, want once", heard)
	}
	letGo(e, e, view) // another view, such as a dialog's
	letGo(e, 0, view)
	if heard != 1 {
		t.Error("the view heard of a key that was for another")
	}
}

// TestPasteboard reads pictures as other apps leave them. It has a pasteboard of its own:
// the clipboard belongs to whoever is at the computer.
func TestPasteboard(t *testing.T) {
	const name = "pair-studio-test"
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("release"))
	board := pasteboard(name)
	defer board.Send(objc.RegisterName("releaseGlobally"))
	put := func(kind string, raw []byte) {
		board.Send(objc.RegisterName("clearContents"))
		if raw == nil {
			return
		}
		data := objc.ID(objc.GetClass("NSData")).Send(objc.RegisterName("dataWithBytes:length:"), &raw[0], uint(len(raw)))
		if !objc.Send[bool](board, objc.RegisterName("setData:forType:"), data, text(kind)) {
			t.Fatalf("no %s on the pasteboard", kind)
		}
	}

	put("", nil)
	if _, err := boardPNG(name); err == nil {
		t.Error("a picture from an empty pasteboard")
	}
	want := card(90, 60, 1, false)
	var asPNG, asTIFF bytes.Buffer
	if err := png.Encode(&asPNG, want); err != nil {
		t.Fatal(err)
	}
	if err := tiff.Encode(&asTIFF, want, nil); err != nil {
		t.Fatal(err)
	}
	put("public.png", asPNG.Bytes())
	if got, err := boardPNG(name); err != nil || !bytes.Equal(got, asPNG.Bytes()) {
		t.Errorf("a PNG comes back changed: %v", err)
	}
	put("public.tiff", asTIFF.Bytes())
	got, err := boardPNG(name)
	if err != nil {
		t.Fatal(err)
	}
	m, err := png.Decode(bytes.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	for y := range 60 {
		for x := range 90 {
			if color.NRGBAModel.Convert(m.At(x, y)) != want.At(x, y) {
				t.Fatalf("a TIFF comes back changed, at %d, %d", x, y)
			}
		}
	}
	put("public.tiff", []byte("not a picture"))
	if _, err := boardPNG(name); err == nil {
		t.Error("a picture from a damaged TIFF")
	}
	if files := boardFiles(name); len(files) > 0 {
		t.Errorf("files where there are none: %q", files)
	}

	// Files, by their paths and as the Finder names them.
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "login.light.png"), filepath.Join(dir, "a “name” with ünusual % things.png")}
	urls := objc.ID(objc.GetClass("NSMutableArray")).Send(objc.RegisterName("array"))
	for i, f := range files {
		if err := os.WriteFile(f, asPNG.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		url := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("fileURLWithPath:"), text(f))
		if i == 1 {
			url = url.Send(objc.RegisterName("fileReferenceURL"))
		}
		urls.Send(objc.RegisterName("addObject:"), url)
	}
	board.Send(objc.RegisterName("clearContents"))
	if !objc.Send[bool](board, objc.RegisterName("writeObjects:"), urls) {
		t.Fatal("no files on the pasteboard")
	}
	found := boardFiles(name)
	if len(found) != len(files) {
		t.Fatalf("%q, want %q", found, files)
	}
	for i := range files {
		a, errA := os.Stat(files[i])
		b, errB := os.Stat(found[i])
		if errA != nil || errB != nil || !os.SameFile(a, b) || filepath.Base(found[i]) != filepath.Base(files[i]) {
			t.Errorf("%q, want %q", found[i], files[i])
		}
	}
}
