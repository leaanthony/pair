package main

import (
	"fmt"
	"image"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"testing"

	"github.com/leaanthony/pair"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// Somebody does this and that, quickly and without any plan, and every frame is drawn. Nothing
// they do may break the app, and what it packs is what it shows. PAIR_STUDIO_RANDOM is how many
// stories there are, and the first of them, as in 200+1000.
func TestAtRandom(t *testing.T) {
	stories, first := 6, 0
	if s := os.Getenv("PAIR_STUDIO_RANDOM"); s != "" {
		if _, err := fmt.Sscanf(s, "%d+%d", &stories, &first); err != nil {
			t.Fatal(err)
		}
	}
	for seed := first; seed < first+stories; seed++ {
		t.Run(strconv.Itoa(seed), func(t *testing.T) { atRandom(t, uint64(seed)) })
	}
}

func atRandom(t *testing.T, seed uint64) {
	r, b, dir := rand.New(rand.NewPCG(seed, 2)), newBench(t), t.TempDir()
	story := ""
	defer func() {
		if why := recover(); why != nil {
			t.Errorf("%v\n%s", why, debug.Stack())
		}
		if t.Failed() {
			t.Fatalf("after%s", story)
		}
	}()
	pick := func(of ...string) string { return of[r.IntN(len(of))] }
	files := []string{madeClip(t, 2+r.IntN(9)), madeClip(t, 2), madeFile(t, []string{"light", "dark"}, "one", "two", "three"), madeFile(t, []string{"day"}, "only"),
		filepath.Join(dir, "none.pair"), writePNG(t, filepath.Join(dir, "a.light.png"), card(480, 300, 1, false))}
	pngs := []string{files[5], writePNG(t, filepath.Join(dir, "a.dark.png"), card(480, 300, 1, true)), writePNG(t, filepath.Join(dir, "b.png"), card(120, 80, 2, false))}
	b.asks(asker{
		pair:   func() (string, error) { return pick(append(files, "")...), nil },
		pngs:   func(string, bool) ([]string, error) { return pngs[:r.IntN(len(pngs)+1)], nil },
		folder: func(string) (string, error) { return pick("", dir), nil },
		save: func(string, string, string, string) (string, error) {
			return pick("", filepath.Join(dir, "saved"), filepath.Join(dir, "saved.pair")), nil
		},
	})
	b.screen(func(dark bool, n int) *image.NRGBA { return walking(480, 300, n/4%30, dark) })
	b.keyboard()
	defer b.agents.stop()
	w := b.capturer()
	var commands []string
	for name := range b.commands {
		if !slices.Contains([]string{"quit", "format", "update", "daily", "login", "home", "hotkeys"}, name) {
			commands = append(commands, name)
		}
	}
	slices.Sort(commands)
	draw := func(frames int) {
		for range frames {
			b.frame()
			b.draw()
		}
	}
	at := func() (x, y float64) { return r.Float64() * b.area.W, r.Float64() * b.area.H }
	drag := func(x, y, u, v float64) {
		b.u.PointerMove(x, y)
		b.frame()
		b.u.PointerDown(x, y)
		for i := range 5 {
			b.u.PointerMove(x+(u-x)*float64(i+1)/5, y+(v-y)*float64(i+1)/5)
			draw(1)
		}
		b.u.PointerUp(u, v)
	}
	for range 60 {
		if w.u != nil && r.IntN(3) == 0 {
			x, y := r.Float64()*w.area.W, r.Float64()*w.area.H
			story += fmt.Sprintf(" bar@%.0f,%.0f", x, y)
			w.press(x, y)
			continue
		}
		switch n := r.IntN(100); {
		case n < 40:
			name := commands[r.IntN(len(commands))]
			story += " " + name
			b.studio.run(name)
		case n < 58:
			x, y := at()
			story += fmt.Sprintf(" click@%.0f,%.0f", x, y)
			b.press(x, y)
		case n < 64:
			x, y := at()
			u, v := at()
			story += fmt.Sprintf(" drag@%.0f,%.0f-%.0f,%.0f", x, y, u, v)
			drag(x, y, u, v)
		case n < 72 && b.u.Visible(linesID):
			line := b.bounds(linesID)
			x, u, y := line.X+r.Float64()*line.W, line.X+r.Float64()*line.W, line.Y+line.H/2
			if r.IntN(2) == 0 {
				x = line.X + gripWide/2
			}
			story += fmt.Sprintf(" along@%.0f-%.0f", x, u)
			drag(x, y, u, y)
		case n < 84:
			k := []ui.Key{ui.KeySpace, ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown, ui.KeyEnter, ui.KeyEscape, ui.KeyDelete, ui.KeyTab, ui.KeyHome, ui.KeyEnd}[r.IntN(11)]
			m := ui.Modifiers{Shift: r.IntN(4) == 0}
			story += fmt.Sprintf(" key-%v-%v", k, m.Shift)
			b.tap(k, m)
		case n < 88:
			text := pick("x", "demo", "a@2x", "ä b", "")
			story += " type-" + text
			b.u.TextInput(text)
		case n < 92:
			path := pick(files...)
			story += " open-" + filepath.Base(path)
			b.open(path)
		case n < 95:
			b.area.W, b.area.H = 760+r.Float64()*560, 520+r.Float64()*320
			story += fmt.Sprintf(" size-%.0f×%.0f", b.area.W, b.area.H)
		case n < 97:
			b.setAppearance(pick("", "day", "night", "system"))
			story += " look"
		default:
			story += " packed"
			if len(b.now.Images) > 0 && len(b.problems) == 0 && !b.asking() && !b.recording() && !b.working && !b.away {
				b.packed()
				f, err := pair.Decode(b.packer.done.Bytes)
				if err != nil {
					t.Fatal(err)
				}
				if len(f.Images) < len(b.now.Images) {
					t.Errorf("%d images in the file, of %d", len(f.Images), len(b.now.Images))
				}
			}
		}
		draw(r.IntN(12))
	}
	b.until("nothing goes on any more", func() bool {
		if b.recording() { // which has a second part, if it is for both themes
			b.endRecording()
			return false
		}
		return !b.working && !b.away && b.coming.n == 0 && b.eye.TryLock()
	})
	b.eye.Unlock()
	if b.camera.dark() || b.ownTheme.Load() != nil {
		t.Error("the desktop has the other theme")
	}
	if b.run(.05); b.picker.is > pickWhat {
		t.Errorf("the bar is still there for %d", b.picker.is)
	}
	if !w.marked.Empty() {
		t.Errorf("there is still a line around %v", w.marked)
	}
}
