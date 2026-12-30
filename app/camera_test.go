package main

import (
	"bufio"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
)

// The camera is tried on the window of another process, with colours that are known. That
// opens a window and swaps the system's theme for a moment, so it takes PAIR_STUDIO_CAMERA=1,
// which GitHub's computers get. With PAIR_STUDIO_CAMERA=away, a Mac has the window beyond the
// edge of the screen, but for one point, and the theme stays.

const (
	pattern      = "PAIR_STUDIO_PATTERN" // set in the process that shows the window
	square       = 40
	across, down = 8, 5
)

// squareColour is the colour of a square, by its number: the first ones are the rows' ends.
func squareColour(i int) [3]byte { return [3]byte{byte(i * 37), byte(20 + i*91), byte(130 + i*53)} }

func init() {
	if os.Getenv(pattern) != "" || os.Getenv(itself) != "" {
		runtime.LockOSThread() // a Mac has its windows on the first thread
	}
}

// beside runs the tests, on a Mac beside what the system has to go on with for some of them.
var beside = func(tests func()) { tests() }

func TestMain(m *testing.M) {
	if how, settings, ok := strings.Cut(os.Getenv(crash), ": "); ok {
		crashes(how, settings)
	}
	if os.Getenv(itself) != "" {
		main()
		return
	}
	if os.Getenv(pattern) == "" {
		beside(func() { os.Exit(m.Run()) })
	}
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin) // until the test is over
		os.Exit(0)
	}()
	fmt.Fprintln(os.Stderr, showPattern(os.Getenv(pattern), func(window uintptr) { fmt.Println("window", window) }))
	os.Exit(1)
}

// itsOwn says what is wrong with a picture of the screen that is taken by the app which has the
// pattern there, and a small window over its middle. Where that can't be left out, away puts it away.
func itsOwn(w uintptr, away func()) string {
	time.Sleep(700 * time.Millisecond) // both may be faded in
	c := newCamera(systemIsDark, func(near image.Rectangle) image.Rectangle { return near })
	if c.room == nil {
		return "no part of a screen can be taken here"
	}
	at := placeOf(aim{id: w})
	m := screenAt(at)
	if m == nil || check(pictureOf(m), 0) == nil {
		return "the small window is not on the screen"
	}
	away()
	p, err := c.take(aim{part: true, mixed: true, at: at})
	if err == nil {
		err = check(p, 0)
	}
	if err != nil {
		return err.Error()
	}
	return "right"
}

// check compares a picture with the pattern, which starts at so many points beside its corner.
func check(p *document.Picture, beside int) error {
	k := p.W / (square*across + 2*beside) // pixels for a point
	if k < 1 || p.W != (square*across+2*beside)*k || p.H != (square*down+2*beside)*k {
		return fmt.Errorf("%d × %d pixels for %d × %d points", p.W, p.H, square*across+2*beside, square*down+2*beside)
	}
	wrong, first, pix := 0, "", p.Pix()
	for y := range square * down * k {
		for x := range square * across * k {
			got, want := pix[((y+beside*k)*p.W+x+beside*k)*4:][:4], squareColour(y/(square*k)*across+x/(square*k))
			off := 255 - int(got[3])
			for i, v := range want {
				off = max(off, int(got[i])-int(v), int(v)-int(got[i]))
			}
			if off > colourTolerance {
				if wrong++; wrong == 1 {
					first = fmt.Sprintf("at %d, %d: %v, want %v", x, y, got, want)
				}
			}
		}
	}
	if wrong > 0 {
		return fmt.Errorf("%d of %d pixels are wrong, the first %s", wrong, p.W*p.H, first)
	}
	return nil
}

func TestCamera(t *testing.T) {
	where := os.Getenv("PAIR_STUDIO_CAMERA")
	if where == "" {
		t.Skip("PAIR_STUDIO_CAMERA is not set")
	}
	getReady()
	c := newCamera(systemIsDark, func(near image.Rectangle) image.Rectangle { return near })
	if !c.allowed() {
		t.Skip("this program may not see the windows of others here")
	}
	if where == "away" {
		t.Run(where, func(t *testing.T) { tryCamera(t, c, where) })
		return
	}
	for _, how := range patterns {
		t.Run(how, func(t *testing.T) { tryCamera(t, c, how) })
	}
	t.Run("theme", func(t *testing.T) { tryTheme(t, c) })
}

// TestCameraLeavesOut is for the small windows of an app that takes pictures of the screen itself. On
// GitHub's Macs it gets none if another process that started it has taken some. So run it alone.
func TestCameraLeavesOut(t *testing.T) {
	if os.Getenv("PAIR_STUDIO_CAMERA") != "1" {
		t.Skip("PAIR_STUDIO_CAMERA is not 1")
	}
	getReady()
	_, says := starts(t, "own")
	if line, _ := says.ReadString('\n'); line != "right\n" {
		t.Error(line)
	}
}

// shown opens the window of another process for as long as a test takes.
func shown(t *testing.T, how string) aim {
	t.Helper()
	w, _ := starts(t, how)
	return w
}

// starts is shown for one that says more.
func starts(t *testing.T, how string) (w aim, says *bufio.Reader) {
	t.Helper()
	shows := exec.Command(os.Args[0])
	shows.Env, shows.Stderr = append(os.Environ(), pattern+"="+how), os.Stderr
	in, err := shows.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := shows.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := shows.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = shows.Wait() })
	says = bufio.NewReader(out)
	line, _ := says.ReadString('\n')
	if _, err := fmt.Sscanf(line, "window %d", &w.id); err != nil {
		t.Fatalf("the window says %q", line)
	}
	time.Sleep(time.Second) // it may be faded in
	return w, says
}

func tryCamera(t *testing.T, c camera, how string) {
	w := shown(t, how)
	if how != "away" {
		found, err := c.front("")
		if err != nil || found.id != w.id || found.app == "" {
			t.Fatalf("the window in front is %+v (%v), want %d", found, err, w.id)
		}
		w = found
	}
	p, err := c.take(w)
	if err != nil {
		t.Fatal(err)
	}
	if err := check(p, 0); err != nil {
		t.Fatal(err)
	}
	if at := w.at; how != "away" && max(p.W*at.Dy()-p.H*at.Dx(), p.H*at.Dx()-p.W*at.Dy()) > max(p.W, p.H) { // it may have more pixels
		t.Errorf("the window is at %v, and its picture has %d × %d pixels", at, p.W, p.H)
	}
	again := func(of aim, p *document.Picture) {
		t.Helper()
		start := time.Now()
		const times = 25
		for range times {
			q, err := c.take(of)
			if err != nil {
				t.Fatal(err)
			}
			if !p.Equal(q) {
				t.Fatal("a second picture is not the same")
			}
		}
		t.Logf("%s: %d × %d pixels, each in %v, the pointer at %+v", of.app, p.W, p.H, time.Since(start)/times, c.pointer(of))
	}
	again(w, p)
	if how != "window" || c.room == nil {
		return
	}
	const beside = 24
	around := aim{part: true, mixed: true, app: "Screen", at: placeOf(w).Inset(-beside)}
	if p, err = c.take(around); err == nil {
		err = check(p, beside)
	}
	if err != nil {
		t.Fatal(err)
	}
	again(around, p)
}

func tryTheme(t *testing.T, c camera) {
	if c.setDark == nil {
		t.Skip("only the person can swap the theme here")
	}
	was := c.dark()
	defer func() {
		if c.dark() != was {
			_ = c.setDark(was)
		}
	}()
	for _, on := range []bool{!was, was} {
		if err := c.setDark(on); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		for c.dark() != on && time.Since(start) < 5*time.Second {
			time.Sleep(20 * time.Millisecond)
		}
		if c.dark() != on {
			t.Fatalf("the theme did not swap: dark is %v", c.dark())
		}
		t.Logf("dark is %v after %v", on, time.Since(start).Round(time.Millisecond))
	}
}
