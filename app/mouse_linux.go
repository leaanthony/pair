package main

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// hands are for the small windows that are open. Only the main thread has to do with them.
var hands = map[uintptr]hand{}

// gtk is what passMouse needs of GTK, which Wails has loaded already.
type gtk struct {
	motion, click   func() uintptr
	phase           func(controller uintptr, phase int32)
	claim           func(gesture uintptr, state int32) int32
	add             func(widget, controller uintptr)
	connect         func(of uintptr, signal string, do, data, destroy uintptr, flags uint32) uint64
	surface, window func(uintptr) uintptr // of a window, for GDK, and of that, for X11
	moves, leaves   uintptr
	presses, lifts  uintptr
}

var openGTK = sync.OnceValue(func() *gtk {
	lib, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	g := &gtk{}
	for name, fn := range map[string]any{"gtk_event_controller_motion_new": &g.motion, "gtk_gesture_click_new": &g.click,
		"gtk_event_controller_set_propagation_phase": &g.phase, "gtk_gesture_set_state": &g.claim, "gtk_widget_add_controller": &g.add,
		"g_signal_connect_data": &g.connect, "gtk_native_get_surface": &g.surface, "gdk_x11_surface_get_xid": &g.window} {
		if _, err := purego.Dlsym(lib, name); err != nil { // such as a GTK without X11
			return nil
		}
		purego.RegisterLibFunc(fn, lib, name)
	}
	g.moves = purego.NewCallback(func(_ uintptr, x, y float64, w uintptr) {
		if h, ok := hands[w]; ok {
			h.moves(x, y)
		}
	})
	g.leaves = purego.NewCallback(func(_, w uintptr) {
		if h, ok := hands[w]; ok {
			h.leaves()
		}
	})
	const claimed = 1 // GTK_EVENT_SEQUENCE_CLAIMED: FluidUI is not to hear it as well
	g.presses = purego.NewCallback(func(gesture uintptr, _ int32, x, y float64, w uintptr) {
		g.claim(gesture, claimed)
		if h, ok := hands[w]; ok {
			h.presses(x, y)
		}
	})
	g.lifts = purego.NewCallback(func(_ uintptr, _ int32, x, y float64, w uintptr) {
		if h, ok := hands[w]; ok {
			h.lifts(x, y)
		}
	})
	return g
})

// passMouse hears the mouse before FluidUI does. Under Wayland there are no small windows.
func passMouse(w *application.WebviewWindow, h hand) (stop func()) {
	var window uintptr
	application.InvokeAsync(func() {
		g := openGTK()
		if window = uintptr(w.NativeWindow()); g == nil || window == 0 || onWayland() {
			return
		}
		surface := g.surface(window)
		if surface == 0 {
			return
		}
		hands[window] = h
		const first = 1 // GTK_PHASE_CAPTURE
		motion, click := g.motion(), g.click()
		for _, c := range []uintptr{motion, click} {
			g.phase(c, first)
		}
		g.connect(motion, "enter", g.moves, window, 0, 0)
		g.connect(motion, "motion", g.moves, window, 0, 0)
		g.connect(motion, "leave", g.leaves, window, 0, 0)
		g.connect(click, "pressed", g.presses, window, 0, 0)
		g.connect(click, "released", g.lifts, window, 0, 0)
		g.add(window, motion)
		g.add(window, click)
		id := xproto.Window(g.window(surface))
		go wantsNoKeys(id)
	})
	return func() { application.InvokeAsync(func() { delete(hands, window) }) }
}

// wantsNoKeys tells the window manager not to give a window the keys, even if it is pressed.
func wantsNoKeys(w xproto.Window) {
	x, err := xgb.NewConn()
	if err != nil {
		return
	}
	defer x.Close()
	const inputHint, longs = 1, 9 // the first number of WM_HINTS says which of the others count. The second is about the keys
	hints := make([]byte, 4*longs)
	if r, err := xproto.GetProperty(x, false, w, xproto.AtomWmHints, xproto.AtomWmHints, 0, longs).Reply(); err == nil {
		copy(hints, r.Value)
	}
	xgb.Put32(hints, xgb.Get32(hints)|inputHint)
	xgb.Put32(hints[4:], 0)
	_ = xproto.ChangePropertyChecked(x, xproto.PropModeReplace, w, xproto.AtomWmHints, xproto.AtomWmHints, 32, longs, hints).Check()

	atom := func(name string) xproto.Atom {
		if r, err := xproto.InternAtom(x, false, uint16(len(name)), name).Reply(); err == nil {
			return r.Atom
		}
		return 0
	}
	protocols, take := atom("WM_PROTOCOLS"), uint32(atom("WM_TAKE_FOCUS"))
	r, err := xproto.GetProperty(x, false, w, protocols, xproto.AtomAtom, 0, 100).Reply()
	if err != nil {
		return
	}
	var rest []byte
	for b := r.Value; len(b) >= 4; b = b[4:] {
		if xgb.Get32(b) != take {
			rest = append(rest, b[:4]...)
		}
	}
	_ = xproto.ChangePropertyChecked(x, xproto.PropModeReplace, w, protocols, xproto.AtomAtom, 32, uint32(len(rest)/4), rest).Check()
}
