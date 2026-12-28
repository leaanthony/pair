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
	"github.com/wailsapp/wails/v3/pkg/application"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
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

// The bar of a Mac has what the menu has elsewhere, as things are now.
func TestMacBar(t *testing.T) {
	draws(t, false)
	b := newBench(t)
	b.bar = newMacBar(application.New(application.Options{Name: "PAIR Studio"}), b.studio)
	is := func(value string) string {
		t.Helper()
		b.frame()
		b.bar.show(b.bar.shown) // which waits for the app to run
		it := b.bar.items[value]
		if it == nil {
			t.Fatalf("%q is not in the bar", value)
		}
		says := it.Label()
		if it.Hidden() {
			return "hidden"
		}
		if !it.Enabled() {
			says += ", off"
		}
		if it.Checked() {
			says += ", marked"
		}
		return says
	}
	b.want("nothing to save", is("save"), "Save, off")
	b.want("no file from before", is("recent 0"), "None Yet, off")
	b.want("nor any to forget", is("forget"), "Clear, off")
	b.want("no mode", is("mode1"), "Mode 1, off")
	b.want("nor another", is("mode2"), "hidden")
	b.want("updates can be asked for", is("update"), "Check for Updates…")
	b.want("a copy from the source has none each day", is("daily"), "Check Every Day, off")
	b.updates.from = fake{}
	b.want("one from a release does", is("daily"), "Check Every Day, marked")

	path := madeFile(t, []string{"light", "dark"}, "one", "two", "three")
	b.openPath(path)
	b.want("it can be saved", is("save"), "Save")
	b.want("and opened again", is("recent 0"), filepath.Base(path))
	b.want("there is no other", is("recent 1"), "hidden")
	b.want("there is none before the first", is("previous"), "Previous Image, off")
	b.want("the mode shown", is("mode1"), "light, marked")
	b.want("there is no third", is("mode3"), "hidden")
	b.want("nothing to undo", is("undo"), "Undo, off")

	pick := func(value string) {
		b.fromSystem(value)(nil)
		b.run(.05)
	}
	pick("next")
	b.want("now there is one before", is("previous"), "Previous Image")
	pick("mode2")
	b.want("the other mode", is("mode2"), "dark, marked")
	b.want("and not the first", is("mode1"), "light")
	pick("kind2")
	b.want("side by side", is("kind2"), "Split, marked")
	pick("look night")
	b.want("always night", is("look night"), "Always Night, marked")
	b.want("whatever the picture", is("look "), "Follow the Picture")
	pick("remove")
	b.want("the step back", is("undo"), "Undo Remove Image")

	// Everything in the menu shows in the bar too, and nothing else does.
	bar, there := b.bar, map[string]bool{}
	var look func([]ui.SelectOption)
	look = func(items []ui.SelectOption) {
		for _, it := range items {
			there[it.Value] = true
			if look(it.Children); it.Kind != ui.MenuSeparator && len(it.Children) == 0 && is(it.Value) == "hidden" {
				t.Errorf("%s does not show", it.Label)
			}
		}
	}
	look(b.studio.menu())
	for value := range bar.items {
		if !there[value] && is(value) != "hidden" {
			t.Errorf("%s shows, and is not in the menu", value)
		}
	}
	// It hears each shortcut, and none is for two things.
	taken := map[string]string{}
	var hears func(*application.Menu)
	hears = func(menu *application.Menu) {
		for i := 0; menu.ItemAt(i) != nil; i++ {
			it := menu.ItemAt(i)
			if it.IsSubmenu() {
				hears(it.GetSubmenu())
			} else if key := it.GetAccelerator(); key != "" {
				if taken[key] != "" {
					t.Errorf("%s is for both %q and %q", key, taken[key], it.Label())
				}
				taken[key] = it.Label()
			}
		}
	}
	hears(bar.menu)
	for name, c := range b.commands {
		if name == "home" || name == "quit" {
			continue // of the tray, and the system's own
		}
		if it := bar.items[name]; it == nil || (it.GetAccelerator() != "") != (c.keys != "") {
			t.Errorf("%s does not hear %q", name, c.keys)
		}
	}

	// A text field has its own steps back. Behind a question, all is off but those.
	if err := b.u.Focus("name"); err != nil {
		t.Fatal(err)
	}
	b.want("nothing is typed yet", is("undo"), "Undo Remove Image")
	b.u.TextInput("x")
	b.run(.05)
	b.want("undo is for the text", is("undo"), "Undo")
	b.u.Blur()
	b.want("quitting asks", b.askToQuit(), false)
	b.run(.5)
	b.want("the question comes first", is("open")+" "+is("recent 0")+" "+is("undo"), "Open…, off "+filepath.Base(path)+", off Undo Remove Image, off")
	b.click("unsaved-cancel")
	b.run(.4)
	b.want("and then the rest", is("open"), "Open…")
	b.show(nil)
	b.run(.1)
	b.want("no mode is left", is("mode1")+" "+is("mode2"), "Mode 1, off hidden")
}
