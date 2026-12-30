package main

import (
	"image"
	"image/color"
	"image/draw"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/leaanthony/pair/app/internal/document"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// message is a page that has a message on it for a while, in colours that are nowhere else.
type message struct{ up atomic.Bool }

var messageIs = [2][2]color.NRGBA{ // what it is on, and its text, in light and in dark
	{{230, 244, 234, 255}, {19, 115, 51, 255}},
	{{15, 46, 26, 255}, {129, 201, 149, 255}},
}

func (g *message) look(dark bool, _ int) *image.NRGBA {
	return messageOn(card(640, 400, 3, dark), dark, g.up.Load())
}

func messageOn(m *image.NRGBA, dark, up bool) *image.NRGBA {
	if !up {
		return m
	}
	is := messageIs[0]
	if dark {
		is = messageIs[1]
	}
	draw.Draw(m, image.Rect(200, 120, 520, 260), image.NewUniform(is[0]), image.Point{}, draw.Src)
	for x := 220; x < 500; x += 12 {
		draw.Draw(m, image.Rect(x, 180, x+7, 196), image.NewUniform(is[1]), image.Point{}, draw.Src)
	}
	return m
}

// recorded makes a clip in both themes, in which the message comes and goes.
func (g *message) recorded(b *bench) {
	b.t.Helper()
	s, w := b.screen(g.look), b.capturer()
	w.chooses("clip", "")
	w.click("bar-take")
	b.until("it records", b.films)
	for _, up := range []bool{false, true, false} {
		g.up.Store(up)
		s.taken(4)
	}
	w.click("bar-end")
	b.told()
	b.want("the pictures", len(b.lines.clip.Frames), 3)
}

// The panel has the colours that were guessed in the frame shown. One that is wrong is changed there,
// for all of the clip.
func TestGuessedColours(t *testing.T) {
	b, up := newBench(t), message{}
	up.recorded(b)
	g := b.inspect.tints
	b.run(.5)
	b.want("the mode shown", b.modeName(b.mode), "light")
	b.want("the part is there", b.u.Visible("tints"), true)
	b.want("nothing is guessed in the first frame", len(g.all), 0)
	b.want("the hint", g.hint.Get(), "The dark theme was worked out from the recording, so its colours can be a guess. None of those in this frame is.")
	dark := b.inspect.slots[1]
	says, _ := dark.under(dark.picture())
	b.want("what is under the dark picture", says, "Worked out")

	b.lines.goBy(1)
	b.run(.5)
	b.want("the hint", g.hint.Get(), "The dark theme was worked out from the recording, so its colours can be a guess. Press one that is wrong, and change it.")
	find := func(part document.Part, was color.NRGBA) string {
		t.Helper()
		i := slices.IndexFunc(g.all, func(u document.Tint) bool { return u.Part == part && u.Shade.Was == [3]uint8{was.R, was.G, was.B} })
		if i < 0 {
			t.Fatalf("%v is not among %+v", was, g.all)
		}
		return "tint-" + string(rune('0'+i))
	}
	b.want("none is chosen", b.u.Visible("tint-row"), false)
	change := func(part document.Part, k int, meanwhile func()) {
		t.Helper()
		b.click(find(part, messageIs[0][k]))
		b.want("the mode shown", b.modeName(b.mode), "dark")
		b.want("what it was", g.was.Get(), "Was "+hex([3]uint8{messageIs[0][k].R, messageIs[0][k].G, messageIs[0][k].B}))
		was := b.lines.clip
		is := messageIs[1][k]
		b.click("tint:hex")
		b.typesIn("tint:hex", hex([3]uint8{is.R, is.G, is.B}))
		b.tap(ui.KeyEnter)
		if meanwhile != nil {
			meanwhile()
		}
		b.until("it is changed", func() bool { return b.lines.clip != was && !b.working && len(b.todo) == 0 })
		b.run(.3)
	}
	right := func(frame int) {
		t.Helper()
		if p := b.lines.clip.Frames[frame].Pics[1]; !p.Equal(pictureOf(messageOn(card(640, 400, 3, true), true, true))) {
			t.Error("the message is not right in dark")
		}
	}
	change(document.Area, 0, nil)
	b.want("it is still chosen", b.u.Visible("tint-row"), true)
	b.click("tint:swatch")
	b.run(.5)
	b.shoot("tints")
	if at := b.bounds("tint:popover"); at.X < 0 || at.X+at.W > b.area.W || at.Y+at.H > b.area.H {
		t.Errorf("the colours to pick are at %v", at)
	}
	// To drag in them is one change, however long that takes, and they stay open for the next.
	for _, id := range []string{"tint:sv", "tint:hue"} {
		at, was, shade := b.bounds(id), b.lines.clip, g.all[g.at].Shade.Is
		b.u.PointerMove(at.X+at.W*.3, at.Y+at.H*.3)
		b.u.PointerDown(at.X+at.W*.3, at.Y+at.H*.3)
		for i := range 20 {
			b.u.PointerMove(at.X+at.W*(.3+.02*float64(i)), at.Y+at.H*.4)
			b.run(.05)
		}
		b.want("the clip while "+id+" is dragged", b.lines.clip == was, true)
		b.u.PointerUp(at.X+at.W*.7, at.Y+at.H*.4)
		b.until("it is changed", func() bool { return b.lines.clip != was && !b.working && len(b.todo) == 0 })
		b.run(.5)
		b.want("the colours to pick are there after "+id, b.u.Visible("tint:popover"), true)
		b.want("the colour is another one", g.all[g.at].Shade.Is != shade, true)
		b.want("the colour in the picker", hex(g.all[g.at].Shade.Is), ui.FormatHexColor(g.picker.Color(), false))
		b.undo()
		b.run(.1)
		b.want("one step back is as it was before "+id, b.lines.clip == was && g.all[g.at].Shade.Is == shade, true)
		b.want("the colour in the picker", ui.FormatHexColor(g.picker.Color(), false), hex(shade))
	}
	b.click("facts")
	b.want("the colours to pick are away", b.u.Visible("tint:popover"), false)
	change(document.Stroke, 1, nil)
	right(1)
	b.want("the light one", b.lines.clip.Frames[1].Pics[0].Equal(pictureOf(messageOn(card(640, 400, 3, false), false, true))), true)
	b.packed()
	b.undo()
	b.undo()
	b.run(.1)
	b.want("the colour after undo", hex(g.all[0].Shade.Is) != hex([3]uint8{15, 46, 26}), true)

	// The clip can be cut while a colour is worked out in it.
	change(document.Stroke, 1, nil)
	change(document.Area, 0, func() {
		from := b.lines.clip.Frames[1].At
		b.want("it is cut", b.lines.film("Trim Clip", func(c *document.Clip) (*document.Clip, error) { return c.Keep(from, c.End) }), true)
		b.lines.seek(0)
	})
	b.want("the frames", len(b.lines.clip.Frames), 2)
	right(0)

	// A file has the colours, but not what they were.
	path := filepath.Join(t.TempDir(), "changed.pair")
	b.asks(asker{save: func(string, string, string, string) (string, error) { return path, nil }})
	b.save(nil)
	b.until("it is saved", func() bool { return !b.doc.Dirty() })
	b.openPath(path)
	b.want("the part is there", b.u.Visible("tints"), false)
	right(0)
}
