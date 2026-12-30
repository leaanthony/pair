package main

import (
	"bytes"
	"errors"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/leaanthony/pair"
	"github.com/leaanthony/pair/app/internal/document"
	"github.com/wailsapp/wails/v3/pkg/application"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// From nothing to a file: screenshots go in by their names, one that is missing stops
// the save and is asked for, and what is written has every pixel.
func TestMakeAFile(t *testing.T) {
	b := newBench(t)
	b.want("the welcome screen shows", b.u.Visible("welcome"), true)
	b.click("welcome-new")
	b.run(1)
	b.want("a new file is open with nothing in it", b.opened.Get() && b.bare.Get(), true)
	b.want("the welcome screen is gone", b.u.Visible("welcome"), false)

	dir := t.TempDir()
	homeLight, homeDark, loginLight, loginDark := card(120, 80, 1, false), card(120, 80, 1, true), card(90, 60, 2, false), card(90, 60, 2, true)
	writePNG(t, filepath.Join(dir, "home.light.png"), homeLight)
	writePNG(t, filepath.Join(dir, "home.dark.png"), homeDark)
	writePNG(t, filepath.Join(dir, "login.light.png"), loginLight)
	b.asks(asker{pngs: func(_ string, many bool) ([]string, error) { return []string{dir}, nil }})
	b.click("bare-choose")
	b.until("the pictures are in", func() bool { return len(b.now.Images) == 2 && !b.working })
	b.want("the images", b.names(), "home login ")
	b.want("what is missing", len(b.problems), 1)
	b.want("the button to save", b.saveFace().text, "1 to fix")

	b.click("save") // it goes to what is missing
	b.run(1)
	b.want("the image shown", b.now.Images[b.now.Index(b.image)].Name, "login")
	b.want("the mode shown", b.modeName(b.mode), "dark")
	b.want("the place of the picture asks for it", b.u.Visible("missing"), true)
	other := t.TempDir()
	b.asks(asker{pngs: func(_ string, many bool) ([]string, error) {
		b.want("one picture is asked for", many, false)
		return []string{writePNG(t, filepath.Join(other, "anything.png"), loginDark)}, nil
	}})
	b.click("missing-choose")
	b.until("the picture is in", func() bool { return len(b.problems) == 0 })
	b.packed()
	b.run(.6)
	b.want("the place is taken", b.u.Visible("missing"), false)

	path := filepath.Join(t.TempDir(), "mine")
	b.asks(asker{save: func(_, name, _, _ string) (string, error) {
		b.want("the name offered", name, "Untitled.pair")
		return path, nil
	}})
	b.click("save")
	b.until("it is saved", func() bool { return !b.doc.Dirty() })
	b.want("the title", b.title.Get(), "mine")
	b.want("the button to save", b.saveFace().text, "Saved")

	f, err := os.ReadFile(path + ".pair")
	if err != nil {
		t.Fatal(err)
	}
	b.want("the size on show", int64(b.packer.done.Bytes[0]) == int64(f[0]) && len(b.packer.done.Bytes) == len(f), true)
	got, err := pair.Open(bytes.NewReader(f))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range [][][]byte{{homeLight.Pix, homeDark.Pix}, {loginLight.Pix, loginDark.Pix}} {
		for m := range want {
			if raw, err := got.RGBA(i, m); err != nil || !bytes.Equal(raw, want[m]) {
				t.Errorf("image %d in mode %d is not as it was: %v", i, m, err)
			}
		}
	}
}

// Every edit that the window offers, with the pointer and the keys, and back again.
func TestEditAFile(t *testing.T) {
	path := madeFile(t, []string{"light", "dark"}, "one", "two", "three", "four")
	b := newBench(t)
	b.openPath(path)
	b.want("the images", b.names(), "one two three four ")
	b.want("nothing to save", b.doc.Dirty(), false)

	row := func(i int) (x, y float64) {
		at := b.bounds("images")
		return at.X + at.W/2, at.Y + (float64(i)+.5)*rowHeight
	}
	// The keys go through the images, once the list has them.
	b.press(row(1))
	b.want("the image pressed", b.now.Index(b.image), 1)
	b.tap(ui.KeyDown)
	b.tap(ui.KeyDown)
	b.tap(ui.KeyDown)
	b.want("the last is as far as it goes", b.now.Index(b.image), 3)
	b.tap(ui.KeyHome)
	b.want("the first", b.now.Index(b.image), 0)

	// Dragging the first below the third.
	x, y := row(0)
	b.u.PointerMove(x, y)
	b.frame()
	b.u.PointerDown(x, y)
	for i := range 12 {
		b.u.PointerMove(x, y+float64(i+1)*2*rowHeight/12)
		b.frame()
	}
	b.run(.3)
	b.want("one is in the hand", b.strip.drag.on, true)
	b.shoot("dragging")
	b.want("nothing has moved yet", b.names(), "one two three four ")
	b.u.PointerUp(x, y+2*rowHeight)
	b.run(.6)
	b.want("the order", b.names(), "two three one four ")
	b.undo()
	b.want("the order again", b.names(), "one two three four ")

	// A new name. One that is taken is refused, and says so.
	b.press(row(0))
	b.tap(ui.KeyEnter)
	b.run(.4)
	b.types("two")
	b.click("prompt-ok")
	b.want("the prompt stays", b.prompt.open.Get(), true)
	b.want("what is wrong", b.prompt.wrong.Get(), "There is already an image called “two”.")
	b.want("the keys are back in the text", b.u.Focused(), "prompt-value")
	b.shoot("prompt")
	b.types("first")
	b.tap(ui.KeyEnter)
	b.run(.4)
	b.want("the prompt is gone", b.prompt.open.Get(), false)
	b.want("the names", b.names(), "first two three four ")

	// The key that removes an image deletes a word while its name is being typed.
	b.click("name")
	b.tap(ui.KeyEnd)
	b.tap(ui.KeyBackspace, ui.Modifiers{Control: true})
	b.want("the name being typed", b.inspect.name.Get(), "")
	b.want("the names", b.names(), "first two three four ")
	b.press(row(2))
	b.tap(ui.KeyBackspace, ui.Modifiers{Meta: true})
	b.want("the names", b.names(), "first two four ")
	b.undo()
	b.run(.6)

	// Taking one out offers to have it back, until something else is done.
	b.press(row(2))
	b.tap(ui.KeyDelete)
	b.run(.5)
	b.want("the names", b.names(), "first two four ")
	b.want("the one in its place is shown", b.now.Index(b.image), 2)
	b.click("notice-do")
	b.want("it is back", b.names(), "first two three four ")
	b.want("and shown", b.now.Index(b.image), 2)
	b.tap(ui.KeyDelete)
	b.run(.5)
	b.want("the offer is there", b.u.Visible("notice-do"), true)
	b.studio.move(b.image, 0)
	b.run(.5)
	b.want("the offer is gone", b.u.Visible("notice-do"), false)
	b.want("the names", b.names(), "four first two ")

	// A mode that no image has a picture for yet.
	b.segment(b.modes, 2)
	b.run(.4)
	b.types("sepia")
	b.tap(ui.KeyEnter)
	b.run(.6)
	b.want("the modes", b.now.Modes, "[light dark sepia]")
	b.want("the new one is shown", b.mode, 2)
	b.want("three pictures are missing", len(b.problems), 3)
	b.click("missing-same")
	b.want("two are, once the light one does for it", len(b.problems), 2)
	b.undo()
	b.undo()
	b.run(.3)
	b.want("the modes", b.now.Modes, "[light dark]")
	b.redo()
	b.want("the modes", b.now.Modes, "[light dark sepia]")
	b.undo()

	// The keys are a picture's own while its place in the panel has them.
	b.click("slot-1")
	b.tap(ui.KeyDelete)
	b.want("only the dark picture has gone", fmt.Sprint(b.names(), len(b.problems), b.problems[0].Mode), "four first two 1 1")
	b.run(.5)
	b.click("notice-do")
	b.want("nothing is missing", len(b.problems), 0)

	// How it is packed.
	b.setDepth(0)
	b.packed()
	for i, f := range b.packer.done.Info.Frames {
		b.want(fmt.Sprintf("frame %d is on its own: made from", i), f.Parent, -1)
	}
	b.setDepth(4)
	b.setColour(pair.ForceSRGB)
	b.packed()

	b.save(nil)
	b.until("it is saved", func() bool { return !b.doc.Dirty() })
	again, err := document.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, im := range again.State().Images {
		names = append(names, im.Name)
	}
	b.want("the names in the file", names, "[four first two]")
}

// With no file open, the window is like the system until someone turns it. A file opens
// in the mode that is like the window.
func TestDayAndNight(t *testing.T) {
	b := newBench(t)
	is := func(when, what string) {
		t.Helper()
		b.run(1.2)
		at := slices.Index([]string{"day", "night"}, what)
		b.want(when+", the window's look", b.sky.night.to, at)
		b.want(when+", its text is for the dark", b.view.Theme.Dark, at == 1)
		if b.isOpen() {
			b.want(when+", the mode", b.modeName(b.mode), []string{"light", "dark"}[at])
		}
		b.want(when+", the one chosen", b.modes.shown[b.modes.chosen()].text, []string{"light", "dark"}[at])
	}
	is("with a light system", "day")
	b.heed(true)
	is("with a dark system", "night")
	ways := [][]string{{"light", "dark"}, {"dark", "light"}}
	for _, modes := range ways {
		b.openPath(madeFile(t, modes, "one"))
		is("a file at night", "night")
	}
	b.show(nil)
	b.segment(b.modes, 0)
	is("turned by hand", "day")
	b.heed(true)
	is("with nothing new from the system", "day")
	for _, modes := range ways {
		b.openPath(madeFile(t, modes, "one"))
		is("a file by day", "day")
	}
	b.tap(ui.KeySpace)
	is("the picture turned over", "night")
	b.openPath(madeFile(t, ways[0], "two"))
	is("another file after that", "night")
	b.show(nil)
	is("back on the welcome screen", "day")
	b.segment(b.modes, 1)
	is("turned again", "night")
	b.heed(false)
	is("once the system is light", "day")

	// The menu of the switch has what decides it.
	at := b.bounds("modes")
	if err := b.u.OpenContextMenu("modes-menu", at.X+20, at.Y+10); err != nil {
		t.Fatal(err)
	}
	menu, _ := b.u.Lookup("modes-menu")
	b.want("how many ways there are", len(menu.Options), 4)
	b.tap(ui.KeyEscape)
	b.picked("look night")
	is("always night", "night")
	b.segment(b.modes, 0)
	is("turned from always night", "day")
	b.want("what is always", b.kept.Appearance, "day")
	b.openPath(madeFile(t, ways[1], "one"))
	is("a file with always day", "day")
	b.show(nil)
	b.picked("look system")
	b.heed(true)
	is("following the system", "night")
	b.openPath(madeFile(t, ways[0], "one"))
	b.tap(ui.KeySpace)
	b.want("the picture is light", b.modeName(b.mode), "light")
	b.want("and the window is not", b.sky.night.to, 1)
}

// The picture turns over, splits and shows what changed.
func TestLookAtAPicture(t *testing.T) {
	b := newBench(t)
	b.openPath(madeFile(t, []string{"light", "dark"}, "one", "two"))
	b.packed()
	b.want("it is day", b.sky.night.to, 0)
	b.tap(ui.KeySpace)
	b.want("it is night", b.sky.night.to, 1)
	b.want("the light picture is the reflection", b.mirror, 0)
	b.run(2.5)
	b.want("the window is dark", b.view.Theme.Dark, true)

	q := b.stage.mirrored()
	b.move(q.X+q.W/2, q.Y+q.H/2)
	b.run(.6)
	b.want("the reflection lights up under the pointer", b.stage.glow.at > .9, true)
	b.shoot("reflection")
	b.press(q.X+q.W/2, q.Y+q.H/2)
	b.want("a press turns it over", b.modeName(b.mode), "light")

	b.segment(b.views, 1)
	b.run(1.2)
	at := b.stage.rect()
	b.u.PointerMove(at.X+at.W/2, at.Y+at.H/2)
	b.u.PointerDown(at.X+at.W/2, at.Y+at.H/2)
	b.u.PointerMove(at.X+at.W/4, at.Y+at.H/2)
	b.frame()
	b.want("the divider keeps up with the pointer", math.Abs(b.stage.divide.at-.25) < .01, true)
	b.u.PointerUp(at.X+at.W/4, at.Y+at.H/2)
	b.run(.6)
	b.want("the divider went along", math.Abs(b.stage.divide.at-.25) < .01, true)
	b.shoot("split")

	b.chooseBy(1)
	b.segment(b.views, 2)
	b.until("the changes are counted", func() bool { return len(b.counts) > 0 })
	b.run(.8)
	b.shoot("changes")
	for key, n := range b.counts {
		if key.pic == nil || key.base == nil || n <= 0 || n >= 120*80 {
			t.Errorf("%d pixels changed", n)
		}
	}
}

func TestZoom(t *testing.T) {
	b := newBench(t)
	b.openPath(madeFile(t, []string{"light", "dark"}, "one"))
	g := b.stage
	fit, _, _ := g.fitted()
	b.want("all of it shows", g.fit && math.Abs(g.zoom.at-fit) < 1e-3, true)
	b.segment(b.zoom, 2)
	b.run(1)
	b.want("larger", math.Abs(g.zoom.at/fit-1.5) < 1e-3, true)
	b.want("the middle stays", math.Abs(g.x.at+g.w*g.zoom.at/2-(g.hand.X+g.hand.W/2)) < 1, true)

	// Dragging moves it, but never out of sight.
	x, y := g.hand.X+g.hand.W/2, g.hand.H/2
	was := g.x.at
	b.u.PointerMove(x, y)
	b.u.PointerDown(x, y)
	b.u.PointerMove(x+40, y+10)
	b.frame()
	b.u.PointerMove(x+80, y+20)
	b.frame()
	b.want("it follows the hand", math.Abs(g.x.at-was) > 30, true)
	b.u.PointerMove(x+5000, y)
	b.frame()
	b.u.PointerUp(x+5000, y)
	b.run(.5)
	b.want("some of it is still there", g.x.at <= g.hand.X+g.hand.W-80, true)

	b.segment(b.zoom, 1)
	b.run(1)
	b.want("one to one", b.zoomText(), "100%")
	b.want("a small picture stands on the horizon still", math.Abs(g.rect().Y+g.rect().H+gap/2-b.sky.horizon.at*b.area.H) < 1, true)
	b.shoot("actual")
	b.segment(b.zoom, 2)
	b.run(1)
	b.want("the next size up is all of the window", g.fit && math.Abs(g.zoom.at-fit) < 1e-3, true)
	for range 5 {
		b.u.Wheel(x, y, 0, -30)
		b.frame()
	}
	b.run(.5)
	b.want("the wheel goes in", g.zoom.at > fit*1.05, true)
	for range 20 {
		b.segment(b.zoom, 0)
	}
	b.run(1)
	b.want("no smaller than it is", b.zoomText(), "100%")
	b.segment(b.zoom, 3)
	b.run(1)
	b.want("back to all of the window", g.fit && math.Abs(g.zoom.at-fit) < 1e-3, true)

	at := b.bounds("zoom")
	b.move(at.X+20, at.Y+20)
	b.run(1)
	b.want("an icon says what it is", b.zoom.hintText+fmt.Sprint(b.zoom.hint.at), "Zoom out1")
	b.want("where it can be seen", color.NRGBAModel.Convert(b.draw().At(int(at.X)+22, int(at.Y)-36)), b.view.Theme.Popover)
	b.shoot("hint")
	b.move(at.X+20, at.Y-200)
	b.run(1)
	b.want("and no longer", b.zoom.hint.at, 0)

	b.tap(ui.KeyF)
	b.run(1.5)
	b.want("the panels are away", b.u.Visible("list") || b.u.Visible("inspector"), false)
	b.want("the stage is all the window", math.Abs(g.hand.W-b.area.W) < 1, true)
	b.tap(ui.KeyEscape)
	b.run(1.5)
	b.want("the panels are back", b.u.Visible("list") && b.u.Visible("inspector"), true)

	fit, _, _ = g.fitted()
	b.tap(ui.KeyEqual)
	b.want("a key goes in", math.Abs(g.zoom.to/fit-1.5) < .01, true)
	b.tap(ui.KeyMinus)
	b.want("and out", math.Abs(g.zoom.to/fit-1) < .01, true)
}

// What is not saved is never lost without a question, and no stray key answers it.
// Whenever the question comes, a stray Enter must not lose anything.
func TestUnsavedIsSafe(t *testing.T) {
	file := madeFile(t, []string{"light", "dark"}, "one", "two")
	for _, away := range []bool{false, true} {
		b := newBench(t)
		b.openPath(file)
		b.studio.move(b.image, 1)
		left := false
		ask := func() { b.guard(func() { left = true }) } // as quitting does
		if away {                                         // so there are no frames, and what is posted is done without them
			aside := make(chan func(), 9)
			b.aside = func(fn func()) { aside <- fn }
			b.post(ask)
			for start := time.Now(); time.Since(start) < 4*patience; {
				select {
				case fn := <-aside:
					fn()
				case <-time.After(patience / 4):
				}
			}
		} else { // something else was posted just before
			b.post(func() {})
			b.post(ask)
		}
		b.run(.5)
		b.want("the question is there", b.unsaved.open.Get(), true)
		b.want("the safe answer has the focus", b.u.Focused(), "unsaved-save")
		b.tap(ui.KeyEnter)
		b.until("it goes on", func() bool { return left })
		b.want("something was lost", b.doc.Dirty(), false)
	}
}

func TestUnsaved(t *testing.T) {
	draws(t, true)
	one, two := madeFile(t, []string{"light", "dark"}, "one", "two"), madeFile(t, []string{"light", "dark"}, "other")
	b := newBench(t)
	b.openPath(one)
	back := 0
	b.front = func() { back++ }
	b.want("there is nothing to lose", b.askToQuit(), true)
	b.studio.move(b.image, 1)
	b.want("quitting asks", b.askToQuit(), false)
	b.want("in a window that can be seen", back, 1)
	b.run(.5)
	b.want("the question is there", b.unsaved.open.Get(), true)
	b.want("the safe answer has the focus", b.u.Focused(), "unsaved-save")
	b.shoot("unsaved")
	was := b.image
	for _, k := range []ui.Key{ui.KeyDown, ui.KeyUp, ui.KeyF, ui.KeyRight} {
		b.tap(k)
	}
	b.want("the keys do nothing behind the question", b.image == was && !b.alone && b.mode == 0, true)
	b.fromSystem("remove")(nil)
	b.fromSystem("recent 0")(nil)
	b.picked("remove")
	b.want("and no shortcut does", b.shortcut(ui.KeyT, ui.Modifiers{Control: !mac, Meta: mac}), false)
	b.drop("root", writePNG(t, filepath.Join(t.TempDir(), "three.light.png"), card(120, 80, 0, false)))
	b.want("nor does the menu, nor do dropped files", b.names(), "two one ")
	did := ""
	b.studio.frame = func(what string) { did += what + " " }
	b.click("window-minimise")
	b.click("window-close")
	b.want("the window can still be put away", did, "minimise close ")
	b.want("and that answers nothing", b.unsaved.open.Get(), true)
	b.tap(ui.KeyEscape)
	b.run(.4)
	b.want("escape is no", b.unsaved.open.Get(), false)

	b.open(two)
	b.run(.5)
	b.want("the first is still open", b.names(), "two one ")
	b.click("unsaved-cancel")
	b.run(.4)
	b.want("and stays", b.names(), "two one ")
	b.want("with its changes", b.doc.Dirty(), true)

	b.open(two)
	b.run(.5)
	b.tap(ui.KeyEnter) // on Save
	b.until("the other is open", func() bool { return b.names() == "other " && !b.working })
	kept, err := document.Open(one)
	if err != nil {
		t.Fatal(err)
	}
	b.want("the first was saved", kept.State().Images[0].Name, "two")

	// With something missing there is nothing to save, and the way out is not the default.
	b.run(1)
	b.removePicture(b.image, 1)
	b.closeDocument()
	b.run(.5)
	b.want("save is not offered", b.u.Visible("unsaved-save"), false)
	b.want("the safe answer has the focus", b.u.Focused(), "unsaved-cancel")
	b.tap(ui.KeyEnter)
	b.run(.4)
	b.want("the file is still open", b.opened.Get() && !b.unsaved.open.Get(), true)
	b.closeDocument()
	b.run(.5)
	b.click("unsaved-leave")
	b.run(.6)
	b.want("the welcome screen", b.u.Visible("welcome"), true)
}

// inMenu is an item of the menu, wherever it is.
func inMenu(items []ui.SelectOption, value string) (ui.SelectOption, bool) {
	for _, it := range items {
		if it.Value == value {
			return it, true
		}
		if in, ok := inMenu(it.Children, value); ok {
			return in, true
		}
	}
	return ui.SelectOption{}, false
}

// The menu shows things as they are when it opens, and does what it says.
func TestMenu(t *testing.T) {
	draws(t, true)
	b := newBench(t)
	b.updates.from = fake{} // a copy from a release
	at := func(value string) ui.SelectOption {
		t.Helper()
		it, ok := inMenu(b.studio.menu(), value)
		if !ok {
			t.Errorf("%q is not in the menu", value)
		}
		return it
	}
	b.want("there is nothing to save", at("save").Disabled, true)
	b.want("nor a file from before", at("none").Label, "None Yet")

	path := madeFile(t, []string{"light", "dark"}, "one", "two", "three")
	b.openPath(path)
	for _, is := range []struct {
		by             int
		previous, next bool
	}{{0, false, true}, {1, true, true}, {99, true, false}, {-99, false, true}} {
		b.chooseBy(is.by)
		b.want("there is one before it", !at("previous").Disabled, is.previous)
		b.want("it can move up", !at("up").Disabled, is.previous)
		b.want("there is one after it", !at("next").Disabled, is.next)
		b.want("it can move down", !at("down").Disabled, is.next)
	}
	b.want("the mode shown has a mark", at("mode1").Checked && !at("mode2").Checked, true)
	b.want("and its name", at("mode2").Label, "dark")
	b.want("the file can be opened again", at("recent 0").Label, filepath.Base(path))

	// By hand: open it, and press an item.
	b.click("menu")
	b.want("the menu is open", b.u.SelectOpen("menu"), true)
	b.shoot("menu")
	b.tap(ui.KeyEscape)
	b.want("escape closes it", b.u.SelectOpen("menu"), false)
	b.want("the keys are with the images again", b.u.Focused(), "")
	b.tap(ui.KeyDown)
	b.want("the next image", b.now.Index(b.image), 1)
	b.click("menu")
	for range 3 { // New File, Open…, Open Recent
		b.tap(ui.KeyDown)
	}
	b.tap(ui.KeyRight)
	b.shoot("menu-recent")
	b.tap(ui.KeyEnter)
	b.until("the file is open again", func() bool { return b.now.Index(b.image) == 0 && !b.working })

	// By the keys alone, it opens at its first item.
	if err := b.u.Focus("menu"); err != nil {
		t.Fatal(err)
	}
	b.move(400, 300)
	b.run(.05)
	b.tap(ui.KeyEnter)
	b.want("the menu is open again", b.u.SelectOpen("menu"), true)
	b.tap(ui.KeyDown)
	asked := false
	b.asks(asker{pair: func() (string, error) { asked = true; return "", nil }})
	b.tap(ui.KeyEnter)
	b.until("the second item did its work", func() bool { return asked && !b.away })
	b.want("the button keeps the focus", b.u.Focused(), "menu")

	// Each does something, and is there once.
	seen := map[string]bool{}
	var look func([]ui.SelectOption)
	look = func(items []ui.SelectOption) {
		for _, it := range items {
			if it.Kind == ui.MenuSeparator {
				continue
			}
			if seen[it.Value] || it.Value == "" || it.Label == "" {
				t.Errorf("%q, %q is there twice, or has no name", it.Value, it.Label)
			}
			seen[it.Value] = true
			look(it.Children)
		}
	}
	look(b.studio.menu())
	for name := range b.commands {
		n, _ := strconv.Atoi(strings.TrimPrefix(name, "mode"))
		if name == "home" || mac && name == "quit" {
			continue // of the tray, and the system's own
		}
		if !seen[name] && n <= len(b.now.Modes) && (name != "paste" || canPaste) {
			t.Errorf("%s is in no menu", name)
		}
	}
	b.picked("mode2")
	b.want("the other mode", b.mode, 1)
	b.picked("look day")
	b.want("the appearance", b.kept.Appearance, "day")
	b.picked("forget")
	b.want("no recent files", len(b.kept.Recent), 0)
}

// Each shortcut is for one thing, and none is for a key that edits text.
func TestShortcuts(t *testing.T) {
	b := newBench(t)
	taken := map[string]string{}
	for name, c := range b.commands {
		if c.keys == "" {
			continue
		}
		k, m := pressed(c.keys)
		at := fmt.Sprint(k, m)
		if taken[at] != "" {
			t.Errorf("%s is for both %s and %s", c.keys, taken[at], name)
		}
		taken[at] = name
		edits := []ui.Key{ui.KeyBackspace, ui.KeyDelete, ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown, ui.KeyHome, ui.KeyEnd}
		if slices.Contains(edits, k) && !(m.Alt && (m.Meta || m.Control)) || !m.Control && !m.Meta && !m.Alt {
			t.Errorf("%s is for %s, and edits text too", c.keys, name)
		}
	}
	if len(taken) < 20 {
		t.Errorf("only %d commands have shortcuts: %v", len(taken), taken)
	}

	press := func(name string) bool { return b.shortcut(pressed(b.commands[name].keys)) }
	b.openPath(madeFile(t, []string{"light", "dark"}, "one", "two"))
	b.want("the other mode", press("turn") && b.mode == 1, true)
	b.want("the next image", press("next") && b.now.Index(b.image) == 1, true)
	b.want("one that can't be done now is still taken", press("next") && b.now.Index(b.image) == 1, true)
	b.want("a key for nothing is not", b.shortcut(ui.KeyJ, ui.Modifiers{Control: true}), false)
	b.studio.move(b.image, 0)
	b.want("undo", press("undo") && b.names() == "one two ", true)
	b.want("redo", press("redo") && b.names() == "two one ", true)

	// A text field keeps what edits text. It hears the rest of the shortcuts all the same.
	b.u.Clipboard = new(memo)
	if err := b.u.Focus("name"); err != nil {
		t.Fatal(err)
	}
	b.u.TextInput("x")
	b.run(.05)
	b.want("undo is for the text", press("undo"), false)
	b.want("so is paste", press("paste"), false)
	b.want("the images stay", b.names(), "two one ")
	b.want("the other mode again", press("turn") && b.mode == 0, true)
}

// memo is a clipboard of a test's own.
type memo string

func (m *memo) ReadText() (string, error) { return string(*m), nil }
func (m *memo) WriteText(s string) error  { *m = memo(s); return nil }

// Files land where they are dropped.
func TestDrop(t *testing.T) {
	dir := t.TempDir()
	png := func(name string, n int) string {
		return writePNG(t, filepath.Join(dir, name+".png"), card(120, 80, n, n%2 == 1))
	}
	b := newBench(t)
	b.drop("root", png("home.light", 0))
	b.until("a new file", func() bool { return b.opened.Get() && !b.working })
	b.want("with the picture", b.names(), "home ")
	b.run(.6)

	b.chooseMode(1)
	b.run(.8)
	b.want("the other is missing", b.missing.Get(), true)
	b.drop("missing", png("whatever", 1))
	b.until("it is there", func() bool { return len(b.problems) == 0 })
	b.want("as the same image", b.names(), "home ")

	was := b.now.Images[0].Pics
	b.drop("slot-0", png("another", 2))
	b.until("it is replaced", func() bool { return b.now.Images[0].Pics[0] != was[0] })
	b.want("the other is as it was", b.now.Images[0].Pics[1] == was[1], true)

	b.drop("slot-1", png("login.light", 3), png("login.dark", 4)) // too many for one place
	b.until("they go by their names", func() bool { return b.names() == "home login " })

	notes := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(notes, []byte("not a picture"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.drop("root", notes, png("about.light", 5))
	b.until("what is not a PNG is left out", func() bool { return b.names() == "home login about " })

	b.newDocument()
	b.run(.6)
	b.click("unsaved-leave")
	b.run(.8)
	b.want("an empty file", b.bare.Get(), true)
	b.dragging = true
	b.run(.5)
	b.shoot("drop-bare")
	b.drop("bare", dir)
	b.until("all of the folder", func() bool { return len(b.now.Images) == 5 })
	b.want("nothing is over the window now", b.dragging, false)
}

// The system's save dialog gives back a name just as it was typed.
func TestSaveAs(t *testing.T) {
	dir := t.TempDir()
	b := newBench(t)
	b.openPath(madeFile(t, []string{"light", "dark"}, "one", "two"))
	at := func(name string) string { return filepath.Join(dir, name) }
	save := func(name string) {
		b.asks(asker{save: func(_, was, _, _ string) (string, error) {
			b.want("it starts from where the file is", was, b.doc.Path())
			return at(name), nil
		}})
		b.saveAs(nil)
		b.run(.3)
		b.until("saved", func() bool { return !b.away && !b.working })
	}
	save("first")
	b.want("the extension is added", b.doc.Path(), at("first.pair"))
	save("version 1.2")
	b.want("after a point too", b.doc.Path(), at("version 1.2.pair"))
	save("capitals.PAIR")
	b.want("but only once", b.doc.Path(), at("capitals.PAIR"))

	kept, err := os.ReadFile(at("first.pair"))
	if err != nil {
		t.Fatal(err)
	}
	b.studio.move(b.image, 1)
	save("first")
	b.want("a file the system did not ask about is not replaced", b.doc.Path(), at("capitals.PAIR"))
	if now, _ := os.ReadFile(at("first.pair")); !bytes.Equal(now, kept) {
		t.Error("first.pair was replaced")
	}
	b.want("it says so", b.noted.text.Get(), "“first.pair” is already there, and was not replaced.")
	b.click("notice-do")
	b.until("it is once told to", func() bool { return b.doc.Path() == at("first.pair") })
	if now, _ := os.ReadFile(at("first.pair")); bytes.Equal(now, kept) {
		t.Error("first.pair was not replaced")
	}

	// What is changed while a file is being written is not lost with it.
	b.studio.move(b.image, 0)
	left := false
	b.save(func() { left = true })
	b.remove(b.image)
	b.until("saved", func() bool { return !b.working })
	b.run(.5)
	b.want("it asks again", !left && b.unsaved.open.Get(), true)
}

// A window larger than its screen would have its title bar out of reach.
func TestWindowFitsItsScreen(t *testing.T) {
	type rect = application.Rect
	for _, c := range []struct {
		what               string
		window, room, want rect
	}{
		{"with room to spare", rect{X: 300, Y: 90, Width: 1320, Height: 840}, rect{Width: 1920, Height: 1032}, rect{X: 300, Y: 90, Width: 1320, Height: 840}},
		{"too tall and too wide", rect{X: -8, Y: -32, Width: 1296, Height: 815}, rect{Width: 1280, Height: 752}, rect{Width: 1280, Height: 752}},
		{"too tall", rect{X: 60, Y: -20, Width: 1320, Height: 840}, rect{X: 40, Y: 30, Width: 1400, Height: 700}, rect{X: 60, Y: 30, Width: 1320, Height: 700}},
		{"as wide, but beside it", rect{X: 14, Y: 52, Width: 1280, Height: 700}, rect{Width: 1280, Height: 800}, rect{Y: 52, Width: 1280, Height: 700}},
		{"over the edge, with room to spare", rect{X: 900, Y: 90, Width: 1320, Height: 840}, rect{Width: 1920, Height: 1032}, rect{X: 900, Y: 90, Width: 1320, Height: 840}},
	} {
		if got := within(c.window, c.room); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.what, got, c.want)
		}
	}
}

// On Windows and Linux the system names the file to open before there is a window.
func TestFileBeforeTheWindow(t *testing.T) {
	s := newStudio(nil, settings{})
	s.post(func() { s.take([]string{"../web/dialogs.pair"}) })
	b := benchFor(t, s)
	b.until("the file opens", b.isOpen)
	b.want("its images", len(b.now.Images), 6)
}

// A picture that is pasted has no name, so it gets one.
func TestPasted(t *testing.T) {
	b := newBench(t)
	p := document.NewPicture(120, 80, card(120, 80, 0, false).Pix)
	b.addPasted(p)
	b.run(.5)
	b.want("a new file", b.names(), "pasted ")
	b.want("in the mode shown", b.now.Images[0].Pics[0] == p && b.now.Images[0].Pics[1] == nil, true)
	b.chooseMode(1)
	b.addPasted(p)
	b.run(.5)
	b.want("another image", b.names(), "pasted pasted-2 ")
	b.want("in the mode shown then", b.now.Picture(b.image, 1) == p && b.now.Index(b.image) == 1, true)
	b.undo()
	b.want("and back", b.names(), "pasted ")

	// Files are on the clipboard after a copy in the Finder.
	dir := t.TempDir()
	file := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := p.Export(path); err != nil {
			t.Fatal(err)
		}
		return path
	}
	paste := func(files ...string) {
		b.copied.files = func() []string { return files }
		b.paste()
		b.until("they are read", func() bool { return !b.working })
		b.run(.5)
	}
	b.copied.png = func() ([]byte, error) { return nil, errors.New("there is no picture on the clipboard") }
	b.want("a place is empty", b.now.Picture(b.image, 1) == nil, true)
	paste(file("Screenshot at 5.19.png"))
	b.want("a file whose name says nothing fills it", b.names(), "pasted ")
	b.want("in the mode shown", b.now.Picture(b.image, 1) != nil, true)
	paste(file("Screenshot at 5.20.png"))
	b.want("and is an image where nothing is empty", b.names(), "pasted Screenshot at 5.20 ")
	paste(file("login.light.png"))
	b.want("another goes by its name", b.names(), "pasted Screenshot at 5.20 login ")
	b.want("in its mode", b.now.Images[2].Pics[0] != nil && b.now.Images[2].Pics[1] == nil, true)
	file("more/menu.light.png")
	paste(file("login.dark.png"), filepath.Dir(file("more/menu.dark.png")))
	b.want("so do several, and folders", b.names(), "pasted Screenshot at 5.20 login menu ")
	b.want("none is missing", b.now.Images[2].Pics[1] != nil && b.now.Images[3].Pics[0] != nil && b.now.Images[3].Pics[1] != nil, true)
	paste(filepath.Join(dir, "letter.txt"))
	b.want("others are refused", b.noted.text.Get(), "There are no PNG images on the clipboard.")
	paste()
	b.want("and nothing is nothing", b.noted.text.Get(), "There is no picture on the clipboard.")

	var raw bytes.Buffer
	if err := p.WritePNG(&raw); err != nil {
		t.Fatal(err)
	}
	b.copied.png = func() ([]byte, error) { return raw.Bytes(), nil }
	paste()
	b.want("a picture alone", b.names(), "pasted Screenshot at 5.20 login menu pasted-2 ")
}

// What another program writes to the file that is open is not lost, and nor is what is
// changed while another file opens.
func TestOvertaken(t *testing.T) {
	one, two := madeFile(t, []string{"light", "dark"}, "one", "two"), madeFile(t, []string{"light", "dark"}, "other")
	theirs, err := os.ReadFile(two)
	if err != nil {
		t.Fatal(err)
	}
	b := newBench(t)
	b.openPath(one)
	if err := os.WriteFile(one, theirs, 0o644); err != nil {
		t.Fatal(err)
	}
	b.studio.move(b.image, 1)
	b.save(nil)
	b.until("it was looked at", func() bool { return !b.working })
	b.want("it says so", b.noted.text.Get(), "“made.pair” was changed by another program, and was not replaced.")
	if now, _ := os.ReadFile(one); !bytes.Equal(now, theirs) {
		t.Error("it was replaced")
	}
	b.run(.5)
	b.click("notice-do")
	b.until("it is once told to", func() bool { return !b.doc.Dirty() && !b.working })

	b.studio.move(b.image, 0)
	b.save(nil)
	b.save(nil) // before the first is done
	b.until("saved", func() bool { return !b.doc.Dirty() && !b.working })
	b.want("its own changes are not another's", strings.HasPrefix(b.noted.text.Get(), "Saved"), true)

	b.open(two)
	b.studio.move(b.image, 1)
	b.until("it was read", func() bool { return !b.working })
	b.run(.5)
	b.want("it asks before the change is lost", b.unsaved.open.Get(), true)
	b.want("the first is still open", b.names(), "two one ")
	b.click("unsaved-leave")
	b.run(.5)
	b.want("the other", b.names(), "other ")
}

func TestExport(t *testing.T) {
	b := newBench(t)
	b.openPath(madeFile(t, []string{"light", "dark"}, "one", "two"))
	dir := t.TempDir()
	b.asks(asker{folder: func(string) (string, error) { return dir, nil },
		save: func(_, name, _, _ string) (string, error) { return filepath.Join(dir, "single-"+name), nil }})
	b.click("export")
	b.until("the PNGs are there", func() bool { return b.noted.on.Get() })
	b.exportPicture(b.image, 1)
	b.until("the picture is there", func() bool { return strings.Contains(b.noted.text.Get(), "single") })
	files, _ := os.ReadDir(dir)
	var names []string
	for _, f := range files {
		names = append(names, f.Name())
	}
	b.want("the files", names, "[one.dark.png one.light.png single-one.dark.png two.dark.png two.light.png]")
}

// What can't be read says so, and leaves things as they were.
func TestBadFiles(t *testing.T) {
	b := newBench(t)
	dir := t.TempDir()
	for name, text := range map[string]string{"broken.pair": "PAIR, but not really", "broken.png": "not a PNG", "notes.txt": "nothing"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, paths := range [][]string{{"broken.pair"}, {"missing.pair"}, {"broken.png"}, {"notes.txt"}, {"broken.pair", "broken.png"}} {
		full := make([]string, len(paths))
		for i, p := range paths {
			full[i] = filepath.Join(dir, p)
		}
		b.noted.text.Set("")
		b.take(full)
		b.until(strings.Join(paths, " and ")+" was refused", func() bool { return b.noted.text.Get() != "" })
		b.want("nothing is open", b.opened.Get(), false)
		if text := b.noted.text.Get(); !strings.HasSuffix(text, ".") || strings.Contains(text, "pair: ") || strings.Contains(text, dir) || b.noted.icon != "circle-alert" {
			t.Errorf("%v: %q", paths, text)
		}
	}
	b.want("no file that failed is offered again", len(b.kept.Recent), 0)
}

// Left alone, the window comes to rest: one that does not keeps the computer awake.
func TestRest(t *testing.T) {
	b := newBench(t)
	rests := func(when string) {
		t.Helper()
		b.until("what was said has gone", func() bool { return !b.noted.on.Get() }) // by the real clock
		b.run(restAfter + 8)
		for range 30 {
			if b.frame() {
				t.Errorf("%s, something still moves", when)
				return
			}
		}
	}
	rests("on the welcome screen")
	b.openPath(madeFile(t, []string{"light", "dark"}, "one", "two"))
	b.packed()
	rests("with a file open")
	b.tap(ui.KeySpace)
	rests("by night")
	b.removePicture(b.image, 1)
	rests("with a picture missing")
	b.setKind(kindChanges)
	rests("looking at the changes")
}

func TestReducedMotion(t *testing.T) {
	b := newBench(t)
	b.u.ReducedMotion = true
	b.openPath(madeFile(t, []string{"light", "dark"}, "one", "two"))
	b.packed()
	b.run(.5)
	b.tap(ui.KeySpace)
	b.want("it is night at once", b.sky.night.at, 1)
	for range 30 {
		b.frame()
	}
	b.want("nothing moves", b.frame(), false)
}

// The islands keep out of the panels' way, and of each other's, in the smallest window.
func TestNarrow(t *testing.T) {
	t.Run("as on a Mac", func(t *testing.T) { narrow(t, false) })
	t.Run("as elsewhere", func(t *testing.T) { narrow(t, true) })
}

func narrow(t *testing.T, all bool) {
	draws(t, all)
	name := "narrow"
	if !all {
		name = "narrow-mac"
	}
	b := newBench(t)
	b.area = ui.Rect{W: 980, H: 640}
	b.openPath(madeFile(t, []string{"light", "dark", "high-contrast-light", "high-contrast-dark"}, "one", "two"))
	b.packed()
	b.run(1)
	b.shoot(name)
	list, right := b.bounds("list"), b.bounds("inspector")
	views, zoom := b.bounds("views"), b.bounds("zoom")
	for _, id := range []string{"modes", "views", "zoom"} {
		if at := b.bounds(id); at.X < list.X+list.W || at.X+at.W > right.X {
			t.Errorf("%s is from %.0f to %.0f, and there is room from %.0f to %.0f", id, at.X, at.X+at.W, list.X+list.W, right.X)
		}
	}
	if views.X+views.W > zoom.X {
		t.Errorf("the views end at %.0f, and the zoom starts at %.0f", views.X+views.W, zoom.X)
	}
	modes := b.bounds("modes")
	b.want("the panels start level", list.Y, right.Y)
	from, to := lightsEnd, b.area.W-edge
	if all {
		bar, menu, first, last := b.bounds("bar"), b.bounds("menu"), b.bounds("window-minimise"), b.bounds("window-close")
		b.want("as far below the bar as that is from the top", list.Y-bar.Y-bar.H, bar.Y)
		b.want("the modes are in its middle", modes.Y+modes.H/2, bar.Y+bar.H/2)
		b.want("with room around them", modes.H < bar.H-4, true)
		b.want("the window's buttons are at its end", last.X+last.W, bar.X+bar.W-barEdge)
		b.want("level with the menu", last.Y, menu.Y)
		from, to = menu.X+menu.W, first.X
	} else {
		b.want("the modes are level with a Mac's buttons", modes.Y+modes.H/2, lights)
		b.want("with room above them", modes.Y >= 8, true)
		b.want("and below them", list.Y-modes.Y-modes.H >= edge, true)
		b.want("no bar is there, and nothing that would be in it", b.u.Visible("bar") || b.u.Visible("menu") || b.u.Visible("window-close"), false)
	}
	b.onlyPicture()
	b.run(1)
	b.shoot(name + "-alone")
	most := []string{"light", "dark"}
	for i := range 6 {
		most = append(most, "a mode with a long name "+strconv.Itoa(i+1))
	}
	for range 2 {
		if at := b.bounds("modes"); at.X <= from || at.X+at.W >= to {
			t.Errorf("the modes are from %.0f to %.0f, and there is room from %.0f to %.0f", at.X, at.X+at.W, from, to)
		}
		b.openPath(madeFile(t, most, "one"))
		b.onlyPicture()
		b.run(1)
	}
	b.show(nil)
	b.run(1)
	b.shoot(name + "-welcome")
	if at := b.bounds("welcome"); at.Y+at.H > b.area.H {
		t.Errorf("the welcome screen ends at %.0f of %.0f", at.Y+at.H, b.area.H)
	}
	was := modes
	modes = b.bounds("modes")
	b.want("light and dark are in the middle there", modes.X+modes.W/2, b.area.W/2)
	b.want("at the same height", modes.Y, was.Y)
	b.newDocument()
	b.run(1)
	b.shoot(name + "-new")
	if at := b.bounds("bare"); at.Y+at.H > b.area.H || at.X < list.X+list.W || at.X+at.W > right.X {
		t.Errorf("the card of a new file is at %.0f, with %.0f of %.0f between the panels", at, right.X-list.X-list.W, b.area.W)
	}
}

func TestSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deep", "settings.json")
	b := newBenchOf(t, loadSettings(path))
	var files []string
	for range mostRecent + 2 {
		files = append(files, madeFile(t, []string{"light"}, "one"))
		b.openPath(files[len(files)-1])
	}
	b.openPath(files[5])
	b.setAppearance("night")
	b.want("always night", b.sky.night.to, 1)
	b.finish()
	k := loadSettings(path)
	b.want("the appearance", k.Appearance, "night")
	b.want("how many are kept", len(k.Recent), mostRecent)
	b.want("the newest first", k.Recent[0], files[5])
	b.want("each once", len(slices.Compact(slices.Sorted(slices.Values(k.Recent)))), mostRecent)

	if err := os.WriteFile(path, []byte(`{"appearance": 7`), 0o644); err != nil {
		t.Fatal(err)
	}
	b.want("a damaged file starts afresh", loadSettings(path).Recent == nil && loadSettings(path).Appearance == "", true)
}
