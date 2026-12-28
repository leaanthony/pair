package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// A toast is high enough for what it says, with a little room above and below.
func TestToastsFit(t *testing.T) {
	b := newBench(t)
	no := func() {}
	keys := human("CmdOrCtrl+Alt+Shift+9")
	name := "“" + strings.Repeat("window ", 6) + "abcde…”" // no name is longer in a sentence
	for i, c := range []struct {
		title, text, button string
		press               func()
	}{
		{"Not done yet", "PAIR Studio quits once what you took is in the file.", "Don't Wait", no},
		{"Step by step", "Press " + keys + " for each picture of the clip.", "End", no},
		{"Step 120", "Do the next one, and press " + keys + ".", "End", no},
		{"Recording Visual Studio Code", "There can be no screenshot meanwhile.", "Stop", no},
		{"Recording Text Edit", "10:00  ·  " + keys + " ends it.", "Stop", no},
		{"Recorded 4.5 s", "Is it the same as before, in the other theme?", "", nil},
		{"Recorded 4.5 s", "Swap the theme and record the same again, and it has both.", "Show", no},
		{"Recorded 4.5 s", "It is " + name + " in " + name + ".", "Show", no},
		{"It ended after 10 min 0 s", "The window has another size now.", "Show", no},
		{"Light and dark line up", name + " has both now, all the way.", "", nil},
		{"Not the same size", "The window was larger or smaller for " + name + ", so this is a new image.", "", nil},
		{"PAIR Studio can't see other windows yet", "The system lets it once you say so.", "Allow…", no},
		{"PAIR Studio is in the menu bar", keys + " takes a picture of the window in front.", "Quit", no},
		{"No picture was taken", "“" + strings.Repeat("a", 47) + "…” can't be read.", "", nil},
	} {
		c1 := &toast{s: b.studio}
		c1.open = func(content func() ui.Element, high int) func() {
			u := ui.NewUI()
			u.SetSkin(b.family.Skin)
			r, err := ui.NewRenderer(2*toastWide, 2*high, 2, b.family.Light)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			u.SetRendererMeasurer(r)
			if err := u.AddTree(content()); err != nil {
				t.Fatal(err)
			}
			area := ui.Rect{W: toastWide, H: float64(high)}
			for range 3 {
				u.Flush()
				if err := u.Layout(area); err != nil {
					t.Fatal(err)
				}
			}
			words, _ := u.Bounds("toast-words")
			if words.Y < 8 || words.Y+words.H > area.H-8 {
				t.Errorf("%s: the words go from %.0f to %.0f of %d", c.title, words.Y, words.Y+words.H, high)
			}
			if words.H < area.H/2-12 {
				t.Errorf("%s: %d is far too high for words of %.0f", c.title, high, words.H)
			}
			if dir := os.Getenv("PAIR_STUDIO_LOOK"); dir != "" {
				r.Clear()
				u.DrawViewport(r, area)
				writePNG(t, filepath.Join(dir, fmt.Sprintf("toast-%02d.png", i)), r.Image())
			}
			return func() {}
		}
		c1.stay(c.title, c.text, "camera", c.button, c.press)
	}
}
