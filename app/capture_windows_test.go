package main

import (
	"image"
	"os"
	"testing"
	"time"
	"unsafe"
)

// Browsers paint their own title bar over the one that Windows begins with, and a picture can
// be from before that, or from the middle of it.
func TestHalfDrawn(t *testing.T) {
	const wide, high = 240, 120
	seen := image.Rect(8, 0, wide-8, high-8)
	front := [2][3]int{{0x99, 0xb4, 0xd1}, {0xb9, 0xd1, 0xea}}
	back := [2][3]int{{0xbf, 0xcd, 0xdb}, {0xd7, 0xe4, 0xf2}}
	// drawn has a title bar of Windows 7 from one row to another, and an app elsewhere.
	drawn := func(bar [2][3]int, from, to, height int) []byte {
		pix := make([]byte, wide*high*4)
		for y := range high {
			c := [3]int{0xe3, 0xe3, 0xe3}
			if y >= from && y < to {
				for i := range c {
					c[i] = bar[0][i] + (bar[1][i]-bar[0][i])*(y-2)/(height-3)
				}
			}
			for x := range wide {
				at := pix[(y*wide+x)*4:]
				at[0], at[1], at[2], at[3] = byte(c[2]), byte(c[1]), byte(c[0]), 255
			}
		}
		return pix
	}
	for _, test := range []struct {
		name string
		pix  []byte
		want bool
	}{
		{"an app", drawn(front, 0, 0, 31), false},
		{"in front", drawn(front, 2, 31, 31), true},
		{"in the back", drawn(back, 2, 31, 31), true},
		{"painted over down to the middle", drawn(front, 20, 31, 31), true},
		{"painted over from the middle on", drawn(back, 2, 12, 31), true},
		{"on a screen with more pixels", drawn(front, 2, 62, 62), true},
		{"a bar in one of its colours", drawn([2][3]int{{0xa9, 0xc3, 0xdd}, {0xa9, 0xc3, 0xdd}}, 0, 31, 31), false},
		{"another gradient", drawn([2][3]int{{0x99, 0xb4, 0xa1}, {0xb9, 0xd1, 0xba}}, 2, 31, 31), false},
		{"the same one upside down", drawn([2][3]int{front[1], front[0]}, 2, 31, 31), false},
	} {
		if got := halfDrawn(test.pix, wide, seen); got != test.want {
			t.Errorf("%s: %v", test.name, got)
		}
	}
}

// handsOver is a window that Windows hands over the pictures of.
func handsOver(t *testing.T) aim {
	t.Helper()
	if os.Getenv("PAIR_STUDIO_CAMERA") == "" {
		t.Skip("PAIR_STUDIO_CAMERA is not set")
	}
	getReady()
	if !mayCapture() {
		t.Skip(errFramed)
	}
	waits := captureWaits
	captureWaits = 20 * time.Second
	t.Cleanup(func() {
		captureWaits = waits
		capturing.end()
		capturing.not = 0
	})
	other, w := shown(t, "window"), shown(t, "window")
	if glares(w.id) {
		t.Skip("it is on a screen in HDR")
	}
	// Windows ends its service with the last capture, and can need half a minute to start it again.
	stays := &capture{of: other.id, as: image.Pt(across*square, down*square)}
	t.Cleanup(stays.end)
	if stays.begin(); stays.err != nil {
		t.Skip(stays.err)
	}
	if _, err := winCapture(w.id, stays.as); err != nil {
		t.Skip(err) // Windows Server 2022 now and then doesn't want a window, and never will
	}
	capturing.end()
	return w
}

func TestCameraWithAWindowThatChanges(t *testing.T) {
	w := handsOver(t)
	for _, size := range []image.Point{{across * square, down * square}, {500, 330}, {200, 120}, {700, 90}, {across * square, down * square}} {
		const stays, back = 0x2, 0x4 | 0x10 // SWP_NOMOVE; SWP_NOZORDER | SWP_NOACTIVATE
		call(user32, "SetWindowPos", w.id, 0, 0, 0, uintptr(size.X), uintptr(size.Y), stays|back)
		for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
			p, err := winCapture(w.id, winBounds(w.id).seen.Size())
			right := err == nil && p.W == size.X && p.H == size.Y
			for i := 0; right && i < across*down; i++ {
				x, y := i%across*square+square/2, i/across*square+square/2
				if want := squareColour(i); x < p.W && y < p.H {
					right = [4]byte(p.Pix()[(y*p.W+x)*4:]) == [4]byte{want[0], want[1], want[2], 255}
				}
			}
			if right {
				break
			}
			if time.Since(start) > 3*time.Second {
				t.Fatalf("a window of %v has another size in its picture, or other colours (%v)", size, err)
			}
		}
	}
}

// It goes on for a moment only, and then gives back all that it was given.
func TestCameraLetsGo(t *testing.T) {
	w := handsOver(t)
	size := image.Pt(across*square, down*square)
	has := func() (n uint32) {
		call(kernel32, "GetProcessHandleCount", ^uintptr(0), uintptr(unsafe.Pointer(&n)))
		return n
	}
	const rounds = 12
	var had uint32
	for i := range rounds {
		if _, err := winCapture(w.id, size); err != nil {
			t.Fatal(i, err)
		}
		c := capturing.now
		capturing.end()
		<-c.over
		if i == 1 {
			had = has()
		}
	}
	t.Logf("%d handles became %d in %d rounds", had, has(), rounds-2)
	if n := has(); n > had+5*rounds { // Windows keeps some each time
		t.Errorf("that is too many")
	}
	if _, err := winCapture(w.id, size); err != nil {
		t.Fatal(err)
	}
	select {
	case <-capturing.now.over:
	case <-time.After(captureStays + 5*time.Second):
		t.Error("it is still going on")
	}
	if _, err := winCapture(w.id, size); err != nil {
		t.Errorf("after that there are no pictures any more: %v", err)
	}
}

// A picture that Windows takes too long for is taken without it.
func TestCameraDoesNotWait(t *testing.T) {
	w := handsOver(t)
	captureWaits = time.Millisecond
	size := image.Pt(across*square, down*square)
	if _, err := winCapture(w.id, size); err != errLate {
		t.Fatalf("it says %v", err)
	}
	for i := range 2 {
		start := time.Now()
		p, err := winTake(w)
		if err != nil || p.W != size.X || p.H != size.Y {
			t.Fatal(i, err)
		}
		if capturing.now != nil || capturing.not != w.id {
			t.Errorf("%d: it tried once more, for %v", i, time.Since(start))
		}
	}
	captureWaits = 20 * time.Second
	capturing.asked = time.Now().Add(-captureRests - time.Second)
	if _, err := winCapture(w.id, size); err != nil {
		t.Errorf("a while later it says %v", err)
	}
}
