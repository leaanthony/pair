package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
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

func TestMain(m *testing.M) {
	if how, settings, ok := strings.Cut(os.Getenv(crash), ": "); ok {
		crashes(how, settings)
	}
	if os.Getenv(itself) != "" {
		main()
		return
	}
	if os.Getenv(pattern) == "" {
		os.Exit(m.Run())
	}
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin) // until the test is over
		os.Exit(0)
	}()
	fmt.Fprintln(os.Stderr, showPattern(os.Getenv(pattern), func(window uintptr) { fmt.Println("window", window) }))
	os.Exit(1)
}

func TestCamera(t *testing.T) {
	where := os.Getenv("PAIR_STUDIO_CAMERA")
	if where == "" {
		t.Skip("PAIR_STUDIO_CAMERA is not set")
	}
	getReady()
	c := newCamera(systemIsDark)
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
		found, err := c.front()
		if err != nil || found.id != w.id || found.app == "" {
			t.Fatalf("the window in front is %+v (%v), want %d", found, err, w.id)
		}
		w = found
	}
	p, err := c.take(w)
	if err != nil {
		t.Fatal(err)
	}
	k := p.W / (square * across) // pixels for a point
	if k < 1 || p.W != square*across*k || p.H != square*down*k {
		t.Fatalf("%d × %d pixels for a window of %d × %d points", p.W, p.H, square*across, square*down)
	}
	wrong, furthest := 0, 0
	pix := p.Pix()
	for y := range p.H {
		for x := range p.W {
			got, want := pix[(y*p.W+x)*4:][:4], squareColour(y/(square*k)*across+x/(square*k))
			off := 255 - int(got[3])
			for i, v := range want {
				off = max(off, int(got[i])-int(v), int(v)-int(got[i]))
			}
			if furthest = max(furthest, off); off > colourTolerance {
				if wrong++; wrong == 1 {
					t.Errorf("at %d, %d: %v, want %v", x, y, got, want)
				}
			}
		}
	}
	if wrong > 0 {
		t.Errorf("%d of %d pixels are wrong", wrong, p.W*p.H)
	}
	start := time.Now()
	const times = 25
	for range times {
		q, err := c.take(w)
		if err != nil {
			t.Fatal(err)
		}
		if !p.Equal(q) {
			t.Fatal("a second picture is not the same")
		}
	}
	t.Logf("%s: %d × %d pixels, each in %v, no colour more than %d off, the pointer at %+v", w.app, p.W, p.H, time.Since(start)/times, furthest, c.pointer(w))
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
