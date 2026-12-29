package main

import (
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

const colourTolerance = 0

var patterns = []string{"window"}

func getReady() {}

func systemIsDark() bool { return gnomeIsDark() }

// showPattern shows the window for as long as the process is there.
func showPattern(how string, there func(window uintptr)) error {
	c, err := xgb.NewConn()
	if err != nil {
		return err
	}
	screen := xproto.Setup(c).DefaultScreen(c)
	w, err := xproto.NewWindowId(c)
	if err != nil {
		return err
	}
	xproto.CreateWindow(c, screen.RootDepth, w, screen.Root, 100, 80, square*across, square*down, 0, xproto.WindowClassInputOutput, screen.RootVisual,
		xproto.CwEventMask, []uint32{xproto.EventMaskExposure | xproto.EventMaskFocusChange})
	number := func(v uint32) []byte { b := make([]byte, 4); xgb.Put32(b, v); return b }
	set := func(of xproto.Window, name string, kind xproto.Atom, bits byte, data []byte) {
		if a, err := xproto.InternAtom(c, false, uint16(len(name)), name).Reply(); err == nil {
			xproto.ChangeProperty(c, xproto.PropModeReplace, of, a.Atom, kind, bits, uint32(len(data)/int(bits/8)), data)
		}
	}
	set(w, "WM_CLASS", xproto.AtomString, 8, []byte("pattern\x00Pattern\x00"))
	set(w, "_NET_WM_PID", xproto.AtomCardinal, 32, number(uint32(os.Getpid())))
	if kind, err := xproto.InternAtom(c, false, 15, "_MOTIF_WM_HINTS").Reply(); err == nil { // no frame
		set(w, "_MOTIF_WM_HINTS", kind.Atom, 32, slices.Concat(number(2), number(0), number(0), number(0), number(0)))
	}
	set(screen.Root, "_NET_CLIENT_LIST_STACKING", xproto.AtomWindow, 32, number(uint32(w))) // if there is no window manager to say so
	xproto.MapWindow(c, w)
	ink, err := xproto.NewGcontextId(c)
	if err != nil {
		return err
	}
	xproto.CreateGC(c, ink, xproto.Drawable(w), 0, nil)
	told, last := false, ""
	says := func(what string) {
		if last = what; how == "keys" && told {
			fmt.Println(what)
		}
	}
	for {
		e, err := c.WaitForEvent()
		if e == nil && err == nil {
			return os.ErrClosed
		}
		switch e := e.(type) {
		case xproto.ExposeEvent:
		case xproto.FocusInEvent: // a hotkey takes the keys while it is held, for which there is another mode
			if e.Mode == xproto.NotifyModeNormal {
				says("keys")
			}
			continue
		case xproto.FocusOutEvent:
			if e.Mode == xproto.NotifyModeNormal {
				says("no keys")
			}
			continue
		default:
			continue
		}
		for i := range across * down {
			v := squareColour(i)
			xproto.ChangeGC(c, ink, xproto.GcForeground, []uint32{uint32(v[0])<<16 | uint32(v[1])<<8 | uint32(v[2])})
			xproto.PolyFillRectangle(c, xproto.Drawable(w), ink, []xproto.Rectangle{{X: int16(i % across * square), Y: int16(i / across * square), Width: square, Height: square}})
		}
		c.Sync()
		if !told {
			told = true
			time.Sleep(50 * time.Millisecond)
			there(uintptr(w))
			if last != "" {
				says(last)
			}
		}
	}
}
