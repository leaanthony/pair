package main

import (
	"errors"
	"image"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
	"github.com/wailsapp/wails/v3/pkg/updater"
)

// moving is a window in which something moves.
func moving(dark bool, n int) *image.NRGBA { return walking(320, 240, n, dark) }

// quits has the app only count how often it was to end.
func (b *bench) quits() *int {
	n := new(int)
	b.quit = func() { *n++ }
	b.t.Cleanup(func() { mayQuit.Store(false) })
	return n
}

// The end of the app waits for what is being taken and recorded, and then asks whether that is
// to be saved.
func TestQuitWaits(t *testing.T) {
	asks := func(b *bench, quits *int) {
		t.Helper()
		b.want("that it may quit at once", b.askToQuit(), false)
		b.until("it is told to quit again", func() bool { return *quits == 1 })
		b.want("the images", b.names(), "text-edit ")
		b.want("that it may quit with those", b.askToQuit(), false)
		b.until("it asks about them", b.unsaved.open.Get)
	}
	t.Run("a recording", func(t *testing.T) {
		b := newBench(t)
		quits := b.quits()
		s := b.screen(moving)
		s.starts("record")
		s.taken(4)
		asks(b, quits)
	})
	t.Run("one that has just ended", func(t *testing.T) {
		b := newBench(t)
		quits := b.quits()
		s := b.screen(moving)
		s.starts("record")
		s.taken(4)
		b.everywhere("record")()
		for b.recording() {
			time.Sleep(time.Millisecond) // and nothing is done with it yet
		}
		b.want("that it is in the file", b.doc != nil, false)
		asks(b, quits)
	})
	t.Run("the steps of a clip", func(t *testing.T) {
		b := newBench(t)
		quits := b.quits()
		s := b.screen(plain)
		s.starts("steps")
		s.step("both")
		asks(b, quits)
	})
	t.Run("both themes", func(t *testing.T) {
		b := newBench(t)
		quits := b.quits()
		there, on := make(chan struct{}), make(chan struct{})
		s := b.screen(func(dark bool, n int) *image.NRGBA {
			if dark && n == 2 {
				close(there)
				<-on
			}
			return plain(dark, n)
		})
		go b.everywhere("both")()
		<-there
		b.want("that it may quit in the other theme", b.askToQuit(), false)
		close(on)
		b.until("it is told to quit again", func() bool { return *quits == 1 })
		b.want("both", b.modesOf("text-edit"), "light dark ")
		b.want("the theme went", s.swaps, []bool{true, false})
	})
	t.Run("no steps", func(t *testing.T) {
		b := newBench(t)
		b.quits()
		s := b.screen(plain)
		s.starts("steps")
		b.want("that it may quit at once", b.askToQuit(), true)
		b.want("that it records", b.recording(), false)
		b.run(.1)
		b.want("what is said if it stays after all", b.toast.title, "No steps were taken")
		s.starts("steps")
		s.step("both")
		b.want("that it goes on with other steps", b.picker.title.Get(), "Step 1")
	})
	t.Run("the first step", func(t *testing.T) {
		b := newBench(t)
		quits := b.quits()
		there, on := make(chan struct{}), make(chan struct{})
		s := b.screen(func(dark bool, n int) *image.NRGBA {
			if n == 0 {
				close(there)
				<-on
			}
			return plain(dark, n)
		})
		s.starts("steps")
		go b.everywhere("both")()
		<-there
		b.want("that it may quit while it is taken", b.askToQuit(), false)
		close(on)
		b.until("it is told to quit again", func() bool { return *quits == 1 })
		b.want("the images", b.names(), "text-edit ")
	})
	t.Run("something that never comes", func(t *testing.T) {
		b := newBench(t)
		quits := b.quits()
		hangs, there := make(chan struct{}), make(chan struct{})
		defer close(hangs)
		s := b.screen(plain)
		take := b.camera.take
		b.camera.take = func(w aim) (*document.Picture, error) {
			if b.camera.dark() {
				close(there)
				<-hangs
				return nil, errors.New("the window is gone")
			}
			return take(w)
		}
		go b.everywhere("both")()
		<-there
		b.want("that it may quit", b.askToQuit(), false)
		b.run(.2)
		b.want("that it says something at once", b.toast.title, "")
		b.want("that it may quit when asked again", b.askToQuit(), false)
		b.until("it says what it waits for", func() bool { return b.toast.title == "Not done yet" })
		b.toast.press()
		b.until("it is told to quit again", func() bool { return *quits == 1 })
		b.want("the theme went", s.swaps, []bool{true, false})
		b.want("that it may quit now", b.askToQuit(), true)
	})
	t.Run("something that comes after all", func(t *testing.T) {
		b := newBench(t)
		quits := b.quits()
		hangs, there := make(chan struct{}), make(chan struct{})
		s := b.screen(moving)
		s.shot("shoot")
		take := b.camera.take
		b.camera.take = func(w aim) (*document.Picture, error) {
			if b.camera.dark() {
				close(there)
				<-hangs // and then it is light again
			}
			return take(w)
		}
		go b.everywhere("both")()
		<-there
		for range 2 {
			b.want("that it may quit", b.askToQuit(), false)
		}
		b.until("it says what it waits for", func() bool { return b.toast.title == "Not done yet" })
		b.toast.press()
		b.until("it is told to quit again", func() bool { return *quits == 1 })
		b.want("that it may quit with a picture that is not saved", b.askToQuit(), false)
		b.until("it asks about that", b.unsaved.open.Get)
		b.run(.4)
		b.click("unsaved-cancel")
		b.everywhere("record")() // which waits for the picture
		close(hangs)
		b.until("it records", func() bool { return b.picker.is == pickFilm })
		b.want("the images", b.names(), "text-edit text-edit-2 ")
		b.want("the one that hung", b.modesOf("text-edit-2"), "light ")
		b.want("that quitting waits for the recording", b.waits(b.quit), true)
		b.until("it is told to quit again", func() bool { return *quits == 2 })
		b.want("the images", b.names(), "text-edit text-edit-2 text-edit-3 ")
	})
	t.Run("a new copy of the app", func(t *testing.T) {
		b := newBench(t)
		b.quits()
		came := 0
		b.front = func() { came++ }
		s := b.screen(moving)
		restarted := make(chan bool, 1)
		b.updates.at, b.updates.next, b.updates.from = ready, &updater.Release{Version: "1.4.0"}, fake{started: func() { restarted <- true }}
		s.shot("shoot")
		s.starts("record")
		s.taken(4)
		b.updates.restart()
		b.until("it asks about both", b.unsaved.open.Get)
		b.want("that the window came for it", came, 1)
		b.want("the images", b.names(), "text-edit text-edit-2 ")
		b.want("that it has started", len(restarted), 0)
		b.run(.4)
		b.click("unsaved-leave") // the one question about everything
		b.until("the new one starts", func() bool { return len(restarted) == 1 })
		n := s.n
		b.everywhere("shoot")()
		b.want("the pictures taken while it ends", s.n, n)
	})
}

// A hotkey can put a picture in the file while the app waits for an answer. It is not lost by
// the answer to what was asked before.
func TestTakenMeanwhile(t *testing.T) {
	b := newBench(t)
	s := b.screen(plain)
	first, other := madeFile(t, []string{"light", "dark"}, "one"), madeFile(t, []string{"light", "dark"}, "two")
	for _, at := range []string{first, ""} { // a file that is saved, and none
		if b.show(nil); at != "" {
			b.openPath(at)
		}
		b.asks(asker{pair: func() (string, error) { // it is taken while the system's dialog is open
			b.everywhere("shoot")()
			return other, nil
		}})
		b.openAny()
		b.until("it asks about the picture", b.unsaved.open.Get)
		b.want("that it is there", b.now.Index(b.image) >= 0 && b.modesOf("text-edit") != "", true)
		b.run(.4)
		b.click("unsaved-leave")
		b.until("the other file is open", func() bool { return b.names() == "two " })
	}

	// And one while that question is open.
	b.remove(b.image)
	b.newDocument()
	b.until("it asks", b.unsaved.open.Get)
	b.run(.4)
	s.shot("shoot")
	b.click("unsaved-leave")
	b.run(.4)
	b.want("it asks again", b.unsaved.open.Get(), true)
	b.want("and says why", b.unsaved.text.Get()[:39], "There are more since you were asked. It")
	b.shoot("asked-again")
	b.click("unsaved-leave")
	b.run(.4)
	b.want("the images of the new one", b.names(), "")

	// Pictures that were chosen on the first page go into the file that a hotkey made meanwhile.
	b.show(nil)
	b.asks(asker{pngs: func(string, bool) ([]string, error) {
		b.everywhere("shoot")()
		return []string{writePNG(t, filepath.Join(t.TempDir(), "chosen.light.png"), card(320, 240, 9, false))}, nil
	}})
	b.addImages()
	b.until("both are there", func() bool { return b.names() == "text-edit chosen " })

	// But not into one that was opened meanwhile.
	b.remove(b.image)
	b.show(nil)
	b.asks(asker{pngs: func(string, bool) ([]string, error) {
		b.post(func() { b.open(first) })
		for b.current.Load() == nil {
			time.Sleep(time.Millisecond)
		}
		return []string{writePNG(t, filepath.Join(t.TempDir(), "chosen.light.png"), card(320, 240, 9, false))}, nil
	}})
	b.addImages()
	b.until("it was chosen", func() bool { return !b.away })
	b.run(.4)
	b.want("the images", b.names(), "one ")
}

// While the theme is swapped for a picture, no recording starts, and no step is taken.
func TestNothingWithinASwap(t *testing.T) {
	b := newBench(t)
	var once sync.Once
	there, on := make(chan struct{}), make(chan struct{})
	s := b.screen(func(dark bool, n int) *image.NRGBA {
		if dark {
			once.Do(func() { close(there); <-on })
		}
		return moving(dark, n/9)
	})
	go b.everywhere("both")()
	<-there
	b.everywhere("record")()
	time.Sleep(50 * time.Millisecond)
	b.want("it is on", b.recording(), true)
	close(on)
	b.until("it records", func() bool { return b.picker.is == pickFilm })
	s.taken(20)
	s.ended("record")
	b.want("the images", b.names(), "text-edit text-edit-2 ")
	b.want("what was recorded", b.modesOf("text-edit-2"), "light ")
	b.want("the theme went", s.swaps, []bool{true, false})
}

func TestStepsWaitForTheTheme(t *testing.T) {
	b := newBench(t)
	var once sync.Once
	there, on := make(chan struct{}), make(chan struct{})
	s := b.screen(func(dark bool, n int) *image.NRGBA {
		if dark {
			once.Do(func() { close(there); <-on })
		}
		return plain(dark, n)
	})
	go b.everywhere("both")()
	<-there
	b.everywhere("steps")()
	b.everywhere("both")() // which would take the other theme for the system's own
	close(on)
	b.until("both are there", func() bool { return b.modesOf("text-edit") == "light dark " })
	b.want("the theme went", s.swaps, []bool{true, false})
	s.step("both")
	b.want("what is said", b.picker.title.Get(), "Step 1")
	s.ended("steps")
	b.want("the images", b.names(), "text-edit text-edit-2 ")
	b.want("the theme went", s.swaps, []bool{true, false, true, false})
}

// No other dialog is in the way when it asks about changes: quitting, and files that come from
// outside, do not wait for the end of one.
func TestAsksOverAnotherDialog(t *testing.T) {
	other := madeFile(t, []string{"light", "dark"}, "two")
	draws(t, true) // the menu
	for _, dialog := range []string{"rename", "hotkeys", "keys that it waits for", "menu"} {
		t.Run(dialog, func(t *testing.T) {
			b := newBenchOf(t, more())
			k, quits, s := b.keyboard(), b.quits(), b.screen(plain)
			b.keys.start()
			s.shot("shoot")
			b.until("there is something to lose", func() bool { return b.names() == "text-edit " })
			b.run(.4)
			opens := func() {
				t.Helper()
				switch dialog {
				case "rename":
					b.studio.run("rename")
				case "menu":
					b.click("menu")
				default:
					b.studio.run("hotkeys")
				}
				if b.run(.4); dialog == "keys that it waits for" {
					b.click("keys-both")
					b.want("the keys that are taken", len(k.bound), 0)
				}
			}
			asked := func(answer string) {
				t.Helper()
				b.until("it asks", b.unsaved.open.Get)
				b.run(.4)
				if w, ok := b.u.Lookup("unsaved"); !ok || !w.Open {
					t.Fatalf("the question is not there, but %q", b.noted.text.Get())
				}
				b.want("the keys that are taken", len(k.bound), 3)
				b.click(answer)
				b.run(.4)
				b.want("that it still asks", b.asking(), false)
			}
			opens()
			b.want("that it may quit", b.askToQuit(), false)
			asked("unsaved-cancel")
			opens()
			b.open(other)
			asked("unsaved-cancel")
			b.want("the images", b.names(), "text-edit ")
			opens()
			b.want("that it may quit", b.askToQuit(), false)
			asked("unsaved-leave")
			b.want("how often it quits", *quits, 1)
		})
	}
}
