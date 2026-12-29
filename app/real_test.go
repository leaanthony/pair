package main

import (
	"bufio"
	"bytes"
	"fmt"
	"image"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// itself is set in the process of a test that is the whole app.
const itself = "PAIR_STUDIO_ITSELF"

// TestReal uses the whole app as people do, with the mouse and the keys of the computer. The app in
// front has to keep the keys all the time, or its picture shows it as one that nobody uses.
func TestReal(t *testing.T) {
	if os.Getenv("PAIR_STUDIO_CAMERA") != "1" {
		t.Skip("PAIR_STUDIO_CAMERA is not 1")
	}
	getReady()
	if why := cannotPress(); why != "" {
		t.Skip(why)
	}
	front, says := starts(t, "keys")
	heard := make(chan string, 1000)
	go func() {
		defer close(heard)
		for lines := bufio.NewScanner(says); lines.Scan(); {
			heard <- lines.Text()
		}
	}()
	at := placeOf(front)
	for range 5 {
		click(at.Min.Add(image.Pt(square/2, square*3)))
		if time.Sleep(300 * time.Millisecond); len(heard) > 0 {
			break
		}
	}
	last := "nothing"
	for len(heard) > 0 {
		last = <-heard
	}
	if last != "keys" {
		t.Fatalf("the window in front says %q", last)
	}
	keeps := func(when string) {
		t.Helper()
		for len(heard) > 0 {
			t.Errorf("the window in front says %q %s", <-heard, when)
		}
	}

	r := &real{t: t, kept: filepath.Join(t.TempDir(), "settings.json"), start: time.Now()}
	t.Cleanup(follow(r.log))
	app := exec.Command(os.Args[0], inTray)
	app.Env, app.Stderr = append(os.Environ(), itself+"=1", "PAIR_STUDIO_SETTINGS="+r.kept), os.Stderr
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Process.Kill(); _ = app.Wait() })
	r.pid = uint32(app.Process.Pid)
	r.log(fmt.Sprintf("the app is %d", r.pid))

	// Where things are in the bar is as in a test without a window.
	b := newBench(t)
	b.keyboard()
	b.screen(plain).app = "Pattern"
	bar := b.capturer()
	bar.opens()
	middle := func(id string) (x, y float64) { m := bar.at(id); return m.X + m.W/2, m.Y + m.H/2 }
	part := func(g *segments, i int) (x, y float64) {
		m := bar.at(g.id)
		return m.X + g.spans[i].X + g.spans[i].W/2, m.Y + m.H/2
	}
	light, clip, steps := realAt(part(b.picker.in, 0)), realAt(part(b.picker.how, 1)), realAt(part(b.picker.how, 2))
	take := realAt(middle("bar-take"))
	b.picker.films(aim{app: "Pattern"}, plan{}, false)
	bar.run(.3)
	end := realAt(middle("bar-end"))
	b.picker.close()
	cross := realPlace{toastWide - 23, toastHigh / 2}

	for i := range 8 { // it may take a while to start
		r.log("the hotkey")
		press(theHotkey)
		if r.shows(3*time.Second, pickWide, pickHigh) {
			break
		}
		if i == 7 {
			r.picture("failed")
			troubles(r.pid, os.Getenv("PAIR_STUDIO_APPS"))()
			t.Fatalf("the hotkey does not open the bar, but %v", windowsOf(r.pid))
		}
	}
	keeps("once the bar is there")
	r.picture("1-bar")
	was := r.picture("")
	hover(r.where(steps))
	time.Sleep(700 * time.Millisecond)
	if now := r.picture("2-pointed-at"); was != nil && bytes.Equal(was.Pix, now.Pix) {
		t.Error("the bar does not show where the pointer is")
	}
	r.click(light)
	r.until("light is chosen", func() bool { return loadSettings(r.kept).Capture == choice{Theme: "light"} })
	r.click(take)
	r.says("Taken in light")
	keeps("after a screenshot")
	r.picture("3-taken")
	r.click(cross)
	r.until("the message is away", func() bool { return !r.there(toastWide, 0) })
	keeps("after a click on the message")

	press(theHotkey)
	r.until("the bar is there again", func() bool { return r.there(pickWide, pickHigh) })
	press(theEscape)
	r.until("Escape closes the bar", func() bool { return !r.there(pickWide, pickHigh) })
	keeps("after Escape")

	press(theHotkey)
	r.until("the bar is there once more", func() bool { return r.there(pickWide, pickHigh) })
	r.click(clip)
	r.until("a clip is chosen", func() bool { return loadSettings(r.kept).Capture == choice{How: "clip", Theme: "light"} })
	r.click(take)
	r.until("it records", func() bool { return r.there(pickClip, pickSmall) })
	keeps("as a recording begins")
	for i := range 10 { // so that something moves
		hover(at.Min.Add(image.Pt(square*(i%5+1), square*3)))
		time.Sleep(150 * time.Millisecond)
	}
	r.picture("4-recording")
	r.click(end)
	r.says("Recorded ")
	r.picture("5-recorded")
	keeps("after a recording")
	r.click(realPlace{312, toastHigh / 2}) // Show
	r.until("the clip is shown", func() bool {
		return slices.ContainsFunc(windowsOf(r.pid), func(w realWindow) bool { return w.at.Dx() > 900 })
	})
	r.picture("6-shown")
}

type realPlace struct{ x, y float64 } // in a small window

func realAt(x, y float64) realPlace { return realPlace{x, y} }

type realWindow struct {
	at    image.Rectangle
	title string
}

// real is the app in a process of its own.
type real struct {
	t     *testing.T
	pid   uint32
	kept  string
	start time.Time
	at    image.Rectangle // the small window that was seen last
	wide  int             // how wide that is for the app
	said  string          // and its title
}

// log says something and when it was.
func (r *real) log(what string) { r.t.Logf("%.2f s: %s", time.Since(r.start).Seconds(), what) }

// there is whether a small window of that form is on the screen. A toast can be of any height.
func (r *real) there(wide, high int) bool {
	for _, w := range windowsOf(r.pid) {
		like := math.Abs(float64(w.at.Dx())/float64(w.at.Dy())*float64(high)-float64(wide)) < 4
		if high == 0 {
			like = float64(w.at.Dx()) == math.Round(float64(wide)*scale())
		}
		if like {
			r.at, r.wide, r.said = w.at, wide, w.title
			return true
		}
	}
	return false
}

// says waits for a message, which has to begin with something.
func (r *real) says(what string) {
	r.t.Helper()
	if !r.shows(3*time.Second, toastWide, 0) {
		defer troubles(r.pid, os.Getenv("PAIR_STUDIO_APPS"))() // while it still tries
	}
	r.until("it says "+what, func() bool { return r.there(toastWide, 0) })
	if !strings.HasPrefix(r.said, what) {
		r.picture("failed")
		r.t.Fatalf("it says %q, want %q", r.said, what)
	}
}

func (r *real) shows(within time.Duration, wide, high int) bool {
	for start := time.Now(); time.Since(start) < within; time.Sleep(20 * time.Millisecond) {
		if r.there(wide, high) {
			time.Sleep(400 * time.Millisecond) // for the first pictures of it
			return true
		}
	}
	return false
}

func (r *real) until(what string, ok func() bool) {
	r.t.Helper()
	for start := time.Now(); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Since(start) > 15*time.Second {
			r.picture("failed")
			r.t.Fatalf("not in time: %s", what)
		}
	}
	r.log(what)
	time.Sleep(400 * time.Millisecond)
}

// where a place is on the screen.
func (r *real) where(p realPlace) image.Point {
	k := float64(r.at.Dx()) / float64(r.wide)
	return r.at.Min.Add(image.Pt(int(p.x*k), int(p.y*k)))
}

func (r *real) click(p realPlace) { click(r.where(p)) }

func click(at image.Point) {
	hover(at)
	time.Sleep(100 * time.Millisecond)
	button(at, true)
	time.Sleep(50 * time.Millisecond)
	button(at, false)
}

// picture is what the screen shows of the small window. With a name, one of the whole screen is kept.
func (r *real) picture(name string) *image.NRGBA {
	r.t.Helper()
	if dir := os.Getenv("PAIR_STUDIO_APPS"); dir != "" && name != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			r.t.Error(err)
		} else if m := screenAt(image.Rectangle{}); m != nil {
			keepPicture(r.t, filepath.Join(dir, "real-"+name+".png"), m)
		}
	}
	if r.at.Empty() {
		return nil
	}
	return screenAt(r.at)
}
