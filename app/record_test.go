package main

import (
	"image"
	"testing"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// taken waits until the window has been taken n more times.
func (s *screen) taken(n int) {
	s.b.t.Helper()
	count := func() int { s.Lock(); defer s.Unlock(); return s.n }
	was := count()
	s.b.until("it has been taken often enough", func() bool { return count() >= was+n })
}

// starts presses a hotkey that begins a recording, and waits until that is on.
func (s *screen) starts(name string) {
	s.b.t.Helper()
	go s.b.everywhere(name)()
	s.b.until("the bar is there for a recording", func() bool { return s.b.picker.is == pickFilm || s.b.picker.is == pickStep })
	s.b.run(.1)
}

// step presses a hotkey that takes the next step of a clip, and waits until it has it.
func (s *screen) step(name string) {
	s.b.t.Helper()
	was := s.b.picker.title.Get()
	go s.b.everywhere(name)()
	s.b.until("the step is taken", func() bool { return s.b.picker.title.Get() != was })
	s.b.run(.1)
}

// ended presses a hotkey that ends a recording, and waits for the clip.
func (s *screen) ended(name string) {
	s.b.t.Helper()
	s.shot(name)
	s.b.until("the recording is over", func() bool { return !s.b.recording() })
	s.b.run(.1)
}

// The hotkey films the window in front, and the same one ends that. With no file open, the
// new one has just the theme that it was in, so there is nothing to fix.
func TestRecordAClip(t *testing.T) {
	for _, dark := range []bool{false, true} {
		b := newBench(t)
		s := b.screen(func(dark bool, n int) *image.NRGBA { return walking(320, 240, n/3, dark) }) // it moves now and then
		s.dark = dark
		s.starts("record")
		b.want("what the bar says", b.picker.title.Get(), "Text Edit")
		b.want("it is on", b.recording(), true)
		b.want("the menu ends it", b.captureItem("capture").Label, "End the Recording")
		b.want("the menu does not start another", b.captureItem("steps").Disabled, true)
		b.want("nor takes a picture", b.captureItem("shoot").Disabled, true)
		b.everywhere("shoot")()
		b.run(.1)
		b.want("nor does the hotkey", b.picker.line.Get(), "No screenshots meanwhile")
		s.taken(14)
		s.ended("record")
		is := map[bool]string{false: "light", true: "dark"}[dark]
		b.want("the images", b.names(), "text-edit ")
		b.want("the modes", b.now.Modes, "["+is+"]")
		b.want("what is left to fix", len(b.problems), 0)
		c := b.lines.clip
		if c == nil || len(c.Frames) < 5 {
			t.Fatalf("the clip is %+v", c)
		}
		for i, f := range c.Frames {
			if want := walking(320, 240, i, dark).Pix; string(f.Pics[0].Pix()) != string(want) {
				t.Errorf("frame %d is not what was in the window", i)
			}
			if i > 0 && f.At-c.Frames[i-1].At < 60 {
				t.Errorf("frame %d comes %d ms after the one before", i, f.At-c.Frames[i-1].At)
			}
		}
		b.want("what is said", b.toast.title, "Recorded "+brief(c.End))
		b.want("the button brings it back", b.toast.button, "Show")
		b.packed()
		b.run(.5)
		b.shoot("recorded-" + is)
		b.undo()
		b.want("the images after undo", b.names(), "")
	}
}

// In a file with both themes, the clip waits for the other one like a screenshot does.
func TestRecordIntoAFile(t *testing.T) {
	b := newBench(t)
	s := b.screen(func(dark bool, n int) *image.NRGBA { return walking(480, 300, n, dark) })
	b.keyboard()
	b.openPath(madeFile(t, []string{"light", "dark"}, "one", "two"))
	s.dark = true
	s.starts("record")
	s.taken(5)
	s.ended("record")
	b.want("the images", b.names(), "one two text-edit ")
	b.want("the mode shown", b.modeName(b.mode), "dark")
	b.want("what is to fix", len(b.problems), 1)
	b.want("what that is", b.problems[0].Text, "“text-edit” has no light picture")
	b.tap(ui.KeyT, ui.Modifiers{Control: !mac, Meta: mac})
	b.chooseMode(0)
	b.run(1)
	b.shoot("record-one-theme")
	b.want("the place says", b.missingText.Get(), "No light pictures yet")
	b.want("and what to do", b.getIt.Get(), "Record the same again: "+human(b.keysFor("capture"))+", Clip, Light.")
	b.want("that a PNG would do", b.u.Visible("missing-choose"), false)
	b.click("missing-same")
	b.want("the dark one does for both", len(b.problems), 0)
	b.want("the frames in light", b.lines.clip.Frames[2].Pics[0] == b.lines.clip.Frames[2].Pics[1], true)

	// A window that rests is one picture.
	s.look = func(dark bool, _ int) *image.NRGBA { return card(480, 300, 9, dark) }
	s.starts("record")
	s.taken(4)
	s.ended("record")
	b.want("what is said", b.toast.title, "Nothing moved")
	b.want("the image", b.now.Images[b.now.Index(b.image)].Clip == nil, true)

	// One that gets another size ends the recording.
	n := 0
	s.look = func(dark bool, _ int) *image.NRGBA { n++; return walking(480+n/6, 300, n, dark) }
	go b.everywhere("record")()
	b.until("it records", b.recording)
	b.until("it ends by itself", func() bool { return !b.recording() })
	b.run(.2)
	b.want("why", b.toast.text, "The window has another size now.")
	b.want("what there is of it", len(b.lines.clip.Frames), 5)

	s.refuses = true
	s.shot("record")
	b.want("what is said", b.toast.title, "PAIR Studio can't see other windows yet")
	b.want("nothing is on", b.recording(), false)
}

// While an app hangs, its window stays as it is, and so does the recording.
func TestRecordAnAppThatHangs(t *testing.T) {
	b := newBench(t)
	s := b.screen(func(dark bool, n int) *image.NRGBA {
		if n > 5 && n < 15 {
			return nil
		}
		return walking(320, 240, n/5, dark)
	})
	s.starts("record")
	s.taken(22)
	b.want("it goes on", b.recording(), true)
	s.ended("record")
	c := b.lines.clip
	if c == nil || len(c.Frames) < 4 {
		t.Fatalf("the clip is %+v", c)
	}
	for i, n := range []int{0, 1, 3, 4} {
		if want := walking(320, 240, n, false).Pix; string(c.Frames[i].Pics[0].Pix()) != string(want) {
			t.Errorf("frame %d is not what was in the window", i)
		}
	}
	if long := c.Frames[2].At - c.Frames[1].At; long < 300 {
		t.Errorf("the one that it hung with is there for %d ms", long)
	}
}

// The pointer is not in the pictures of the window, but drawn into the clip.
func TestRecordThePointer(t *testing.T) {
	b := newBench(t)
	from := 0
	s := b.screen(func(dark bool, n int) *image.NRGBA { return walking(320, 240, min((n-from)/4, 3), dark) })
	away := false // it stays outside the window
	b.camera.pointer = func(aim) document.Pointer {
		s.Lock()
		defer s.Unlock()
		if away {
			return document.Pointer{X: -200 - s.n, Y: 20, Scale: 1}
		}
		return document.Pointer{X: 20 + (s.n-from)*5, Y: 30, Scale: 1}
	}
	record := func(dark, off bool) *document.Clip {
		t.Helper()
		s.Lock()
		s.dark, from, away = dark, s.n, off
		s.Unlock()
		s.starts("record")
		s.taken(16)
		s.ended("record")
		b.until("it is told what became of it", func() bool { return b.toast.passing })
		b.run(.1)
		return b.lines.clip
	}
	c := record(false, false)
	if len(c.Frames) < 14 || !c.HasPointer() {
		t.Fatalf("there are %d frames", len(c.Frames))
	}
	was := []document.Pointer{}
	for i, f := range c.Frames {
		p := f.Pics[0]
		if want := walking(320, 240, min(i/4, 3), false).Pix; string(p.Bare().Pix()) != string(want) && i%4 != 0 && i%4 != 3 {
			t.Errorf("frame %d is not what was in the window", i)
		}
		if i > 0 && p.Pointer().X <= was[i-1].X {
			t.Errorf("in frame %d the pointer is at %d", i, p.Pointer().X)
		}
		was = append(was, p.Pointer())
	}
	b.packed()
	b.run(.5)
	b.shoot("record-pointer")

	b.click("clip-pointer")
	b.want("the frames without it", len(b.lines.clip.Frames), 4)
	b.want("the button", !b.item("pointer").Disabled, false)
	b.undo()
	b.want("the frames after undo", len(b.lines.clip.Frames), len(c.Frames))

	// One that is not over the window is not in the clip.
	c = record(false, true)
	b.want("the frames", len(c.Frames), 4)
	b.want("a pointer", c.HasPointer(), false)
}

// Step by step, each press takes the window in light and in dark.
func TestRecordStepByStep(t *testing.T) {
	b := newBench(t)
	at := 0
	s := b.screen(func(dark bool, _ int) *image.NRGBA { return walking(320, 240, at, dark) })
	s.dark = true
	s.starts("steps")
	b.want("what is said", b.picker.title.Get(), "Step by step")
	b.want("the menu ends it", b.captureItem("steps").Label, "End the Recording")
	b.want("and goes on with it", b.captureItem("capture").Label, "Take the Next Step")
	for i := range 4 {
		s.Lock()
		at = i
		s.Unlock()
		s.step([]string{"capture", "both", "shoot"}[i%3]) // each of them will do
		b.want("what is said", b.picker.title.Get(), "Step "+string(rune('1'+i)))
		b.want("the theme is as it was", s.dark, true)
	}
	b.want("nothing is in a file yet", b.doc == nil, true)
	s.ended("record")
	b.want("the images", b.names(), "text-edit ")
	b.want("the modes", b.now.Modes, "[light dark]")
	b.want("the mode shown", b.modeName(b.mode), "dark")
	b.want("what is left to fix", len(b.problems), 0)
	c := b.lines.clip
	b.want("the steps", len(c.Frames), 4)
	b.want("the length", c.End, 4000)
	for i, f := range c.Frames {
		for m, dark := range []bool{false, true} {
			if string(f.Pics[m].Pix()) != string(walking(320, 240, i, dark).Pix) {
				t.Errorf("step %d is not right with dark %v", i+1, dark)
			}
		}
	}
	b.packed()
	b.run(.5)
	b.shoot("steps")

	s.refuses = true
	s.shot("steps")
	b.want("without the permission", b.toast.title, "PAIR Studio can't see other windows yet")
	b.want("that it records", b.recording(), false)
	s.refuses = false

	s.starts("steps")
	s.shot("steps")
	b.want("without a step", b.toast.title, "No steps were taken")
	b.want("the images", b.names(), "text-edit ")
}

// A recording by itself stays that, whatever there is already. Only one for both has a second one
// that goes with it: see TestBarClipInBoth.
func TestRecordOneByOne(t *testing.T) {
	b := newBench(t)
	from := 0
	s := b.screen(func(dark bool, n int) *image.NRGBA { return walking(320, 240, min((n-from)/2, 7), dark) })
	for i, dark := range []bool{false, true} {
		s.Lock()
		s.dark, from = dark, s.n
		s.Unlock()
		s.starts("record")
		s.taken(18)
		s.ended("record")
		b.until("it is told what became of it", func() bool { return b.toast.passing })
		b.run(.1)
		name := []string{"text-edit", "text-edit-2"}[i]
		b.want("what is said", b.toast.title+" "+b.toast.text, "Recorded "+brief(b.lines.clip.End)+" It is “"+name+"” in “"+b.title.Get()+"”.")
		b.want("its modes", b.modesOf(name), []string{"light ", "dark "}[i])
		b.want("its frames", len(b.lines.clip.Frames), 8)
	}
	b.want("the images", b.names(), "text-edit text-edit-2 ")
}
