package main

import (
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"

	"github.com/leaanthony/pair"
	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// walking is a card with a square that has gone to the right by n steps.
func walking(w, h, n int, dark bool) *image.NRGBA {
	m := card(w, h, 3, dark)
	c := color.NRGBA{200, 60, 20, 255}
	if dark {
		c = color.NRGBA{255, 170, 60, 255}
	}
	draw.Draw(m, image.Rect(10+n*9, h-40, 34+n*9, h-16), image.NewUniform(c), image.Point{}, draw.Src)
	return m
}

// clipOf is a clip in some modes, with a frame each 100 ms, and the last lasting for 300.
func clipOf(t *testing.T, w, h, frames int, dark ...bool) *document.Clip {
	t.Helper()
	films := make([]document.Film, len(dark))
	var all []document.Frame
	for i := range frames {
		f := document.Frame{At: i * 100}
		for m, d := range dark {
			f.Pics = append(f.Pics, films[m].Add(w, h, walking(w, h, i, d).Pix))
		}
		all = append(all, f)
	}
	c, err := document.NewClip(all, frames*100+200, 0)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// madeClip writes a file with a still, a clip and another still.
func madeClip(t *testing.T, frames int) string {
	t.Helper()
	d := document.New("light", "dark")
	c := clipOf(t, 480, 300, frames, false, true)
	still := func(n int) []*document.Picture {
		a, b := card(480, 300, n, false), card(480, 300, n, true)
		return []*document.Picture{document.NewPicture(480, 300, a.Pix), document.NewPicture(480, 300, b.Pix)}
	}
	if err := d.Edit("", func(st *document.State) error {
		st.Images = []document.Image{{Name: "before", Pics: still(5)}, {Name: "demo", Pics: c.Frames[0].Pics, Clip: c}, {Name: "after", Pics: still(6)}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	p, err := document.Pack(d.State(), nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "clip.pair")
	if err := document.Write(path, p.Bytes); err != nil {
		t.Fatal(err)
	}
	return path
}

// A clip plays in the window, stops where it is told to, and shows any frame.
func TestPlayAClip(t *testing.T) {
	b := newBench(t)
	b.openPath(madeClip(t, 12))
	b.want("the images", b.names(), "before demo after ")
	b.want("there is a timeline for a still", b.u.Visible(linesID), false)
	b.tap(ui.KeyDown)
	b.run(1)
	b.want("there is one for a clip", b.u.Visible(linesID), true)
	b.want("the frame shown", b.lines.frame, 0)
	b.want("its length", b.inspect.length.Get(), "0:01.40, 12 frames")
	b.shoot("clip")

	seen := map[*document.Picture]bool{}
	frames := b.lines.clip.Frames
	b.tap(ui.KeySpace)
	b.want("it plays", b.lines.playing, true)
	b.until("it has come to the end", func() bool { seen[b.stage.main.pic] = true; return b.lines.rounds > 0 })
	for i, f := range frames {
		b.want("a frame has been on the stage: "+string(rune('a'+i)), seen[f.Pics[b.mode]], true)
	}
	b.want("it goes on, as it plays for ever", b.lines.playing, true)
	b.tap(ui.KeySpace)
	b.want("it rests", b.lines.playing, false)
	b.tap(ui.KeyLeft, ui.Modifiers{Shift: true})
	b.tap(ui.KeyLeft, ui.Modifiers{Shift: true})
	b.want("the first frame", b.lines.frame, 0)
	b.tap(ui.KeyRight)
	b.tap(ui.KeyRight)
	b.want("two further on", b.lines.frame, 2)
	b.until("that is on the stage", func() bool { return b.stage.main.pic == frames[2].Pics[b.mode] })
	b.want("the reflection goes along", b.stage.other.pic == frames[2].Pics[b.mirror], true)
	b.want("what is said of it", b.inspect.which.Get()+" "+b.inspect.lasts.Get(), "Frame 3 lasts 0.1 s")

	at := b.bounds(linesID)
	x := at.X + gripWide + (at.W-2*gripWide)*.5
	b.press(x, at.Y+at.H/2)
	b.want("a press goes to the middle", b.lines.frame, 7)
	b.click("clip-play")
	b.want("the button plays", b.lines.playing, true)
	b.tap(ui.KeyDown)
	b.want("another image", b.now.Images[b.now.Index(b.image)].Name, "after")
	b.want("it plays no more", b.lines.playing, false)
	b.run(1)
	b.want("the timeline has gone", b.u.Visible(linesID), false)
	b.want("the picture of the still shows", b.stage.main.pic == b.now.Images[2].Pics[b.mode], true)
}

// A part of a clip is kept, or taken out, and what is saved is what was seen.
func TestTrimAClip(t *testing.T) {
	path := madeClip(t, 12)
	b := newBench(t)
	b.openPath(path)
	b.tap(ui.KeyDown)
	b.run(1)
	was := b.lines.clip
	at := b.bounds(linesID)
	x := func(ms float64) float64 { return at.X + gripWide + (at.W-2*gripWide)*ms/1400 }
	drag := func(from, to float64) {
		t.Helper()
		b.u.PointerMove(from, at.Y+at.H/2)
		b.frame()
		b.u.PointerDown(from, at.Y+at.H/2)
		for i := range 10 {
			b.u.PointerMove(from+(to-from)*float64(i+1)/10, at.Y+at.H/2)
			b.frame()
		}
		b.u.PointerUp(to, at.Y+at.H/2)
		b.frame()
	}
	b.want("there is nothing to trim", b.u.Visible("part-trim"), false)
	drag(x(0)-gripWide/2, x(301)-gripWide/2)
	b.want("the part starts with the fourth frame", b.lines.from, 300)
	b.want("which is shown", b.lines.frame, 3)
	drag(x(1400)+gripWide/2, x(899)+gripWide/2)
	b.want("the part ends with the ninth", b.lines.to, 900)
	b.want("which is shown", b.lines.frame, 8)
	b.run(.5)
	b.shoot("clip-part")
	b.want("what is chosen", b.lines.partText.Get(), "0:00.60 chosen")
	b.tap(ui.KeySpace)
	b.until("the part has played through", func() bool {
		if b.lines.frame < 3 || b.lines.frame > 8 {
			t.Fatalf("it shows frame %d", b.lines.frame)
		}
		return b.lines.rounds > 0
	})
	b.tap(ui.KeySpace)
	b.click("part-trim")
	b.run(.5)
	b.want("the length", b.lines.length(), 600)
	b.want("the frames", len(b.lines.clip.Frames), 6)
	b.want("the first of them", b.lines.clip.Frames[0].Pics[0] == was.Frames[3].Pics[0], true)
	b.want("the part is all of it", b.lines.picked.Get(), false)
	b.want("what is said", b.noted.text.Get(), "0:00.80 trimmed off")
	b.shoot("clip-trimmed")
	b.click("notice-do")
	b.want("it is back", b.lines.clip == was, true)

	b.lines.choose(200, 1200)
	b.run(.5)
	b.click("part-cut")
	b.want("the frames without a part", len(b.lines.clip.Frames), 3)
	b.want("the length without it", b.lines.length(), 400)

	b.packed()
	b.save(nil)
	b.until("it is saved", func() bool { return !b.doc.Dirty() })
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := pair.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	b.want("the names in the file", f.Images, "[before demo demo@100 demo@200-400 after]")
	clips := f.Clips()
	b.want("the clips in it", len(clips), 1)
	b.want("how long it is", clips[0].End, 400)
}

// How long a frame lasts and how often a clip plays are changed in the panel.
func TestTimeOfAClip(t *testing.T) {
	b := newBench(t)
	b.openPath(madeClip(t, 5))
	b.tap(ui.KeyDown)
	b.run(1)
	b.tap(ui.KeyRight)
	b.click("clip-frame")
	b.typesIn("clip-frame", "2.5")
	b.tap(ui.KeyEnter)
	b.run(.2)
	b.want("the length", b.inspect.length.Get(), "0:03.10, 5 frames")
	b.want("the frame shown", b.lines.frame, 1)
	b.want("what it says", b.inspect.lasts.Get(), "2.5 s")
	b.typesIn("clip-frame", "soon")
	b.tap(ui.KeyEnter)
	b.want("what is wrong", b.inspect.lastsWrong.Get(), "A time is like 1.5 s, or 400 ms.")
	b.want("the length still", b.lines.length(), 3100)
	b.want("a pause can go", b.lines.pauses(), true)
	b.picked("pauses")
	b.want("the length without it", b.lines.length(), 1600)
	b.want("another can't", b.lines.pauses(), false)
	b.inspect.plays.Set("1")
	for text, want := range map[string]int{"1.5": 1500, "0,2 s": 200, "40ms": 40, " 3 S ": 3000, "": 0, "-1": 0, "nan": 0, "1e9": 0} {
		if got, _ := duration(text); got != want {
			t.Errorf("%q is %d ms, not %d", text, got, want)
		}
	}
}

// A file with a clip makes way for another one, or for none, while its figures fade away.
func TestAfterAClip(t *testing.T) {
	b := newBench(t)
	other := madeFile(t, []string{"light", "dark"}, "one")
	for _, next := range []func(){b.newDocument, func() { b.open(other) }} {
		b.openPath(madeClip(t, 4))
		b.packed()
		b.run(1)
		next()
		for range 90 {
			b.frame()
			b.draw()
		}
	}
	b.want("the images", b.names(), "one ")
}
