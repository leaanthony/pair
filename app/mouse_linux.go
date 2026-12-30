package main

import (
	"fmt"
	"image"
	"sync"
	"time"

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
	looks           func(widget uintptr, class string)
	moves, leaves   uintptr
	presses, lifts  uintptr
}

// bareLook is for a window that has a shape of its own. GTK has a shadow and a thin line around others.
const bareLook = "window.pair-bare.csd { box-shadow: none; outline: none; border-radius: 0; }"

var openGTK = sync.OnceValue(func() *gtk {
	lib, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	g := &gtk{}
	var display, looks func() uintptr
	var read func(looks uintptr, css string, size int)
	var use func(display, looks uintptr, priority uint32)
	for name, fn := range map[string]any{"gtk_event_controller_motion_new": &g.motion, "gtk_gesture_click_new": &g.click,
		"gtk_event_controller_set_propagation_phase": &g.phase, "gtk_gesture_set_state": &g.claim, "gtk_widget_add_controller": &g.add,
		"g_signal_connect_data": &g.connect, "gtk_native_get_surface": &g.surface, "gdk_x11_surface_get_xid": &g.window,
		"gtk_widget_add_css_class": &g.looks, "gdk_display_get_default": &display, "gtk_css_provider_new": &looks,
		"gtk_css_provider_load_from_data": &read, "gtk_style_context_add_provider_for_display": &use} {
		if _, err := purego.Dlsym(lib, name); err != nil { // such as a GTK without X11
			return nil
		}
		purego.RegisterLibFunc(fn, lib, name)
	}
	if d := display(); d != 0 {
		look := looks()
		read(look, bareLook, -1)
		use(d, look, 802) // FluidUI rounds a frameless window with 801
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

// window11 is a window as X11 knows it, or 0. Only the main thread may ask.
func window11(w *application.WebviewWindow) xproto.Window {
	g, window := openGTK(), uintptr(w.NativeWindow())
	if g == nil || window == 0 || onWayland() {
		return 0
	}
	surface := g.surface(window)
	if surface == 0 {
		return 0
	}
	return xproto.Window(g.window(surface))
}

// passMouse hears the mouse before FluidUI does. Under Wayland there are no small windows.
func passMouse(w *application.WebviewWindow, h hand) (stop func()) {
	var window uintptr
	application.InvokeAsync(func() {
		if window11(w) == 0 {
			return
		}
		g := openGTK()
		window = uintptr(w.NativeWindow())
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
	})
	return func() { application.InvokeAsync(func() { delete(hands, window) }) }
}

// spread leaves it to lift to have a window cover a screen: here it draws nothing before it is there.
func spread(*application.WebviewWindow, *application.Screen) {}

// lift puts a small window where it is meant to be, and has the window manager not give it the
// keys, even if it is pressed.
func lift(w *application.WebviewWindow, p floating) {
	application.InvokeAsync(func() {
		id := window11(w)
		if id == 0 {
			return
		}
		if p.bare {
			openGTK().looks(uintptr(w.NativeWindow()), "pair-bare")
		}
		go func() {
			x := &xcamera{}
			if x.connect() != nil {
				return
			}
			defer x.c.Close()
			x.wantsNoKeys(id)
			x.blank(id)
			move := func(to image.Point) {
				_ = xproto.ConfigureWindowChecked(x.c, id, xproto.ConfigWindowX|xproto.ConfigWindowY, []uint32{uint32(to.X), uint32(to.Y)}).Check()
			}
			if p.covers != nil { // GTK has no shadow around it then, and the panels are below it
				move(image.Pt(p.covers.PhysicalBounds.X, p.covers.PhysicalBounds.Y)) // or another screen would be covered
				w.Fullscreen()
				return
			}
			place := application.Get().Screen.DipToPhysicalRect(p.at)
			// GTK settles the room for its shadow only as it draws the window, and that can take a while.
			for start, was := time.Now(), image.Pt(-1, -1); time.Since(start) < 3*time.Second; time.Sleep(20 * time.Millisecond) {
				if shade := x.shade(id); shade != was {
					move(image.Pt(place.X, place.Y).Sub(shade))
					was = shade
				}
			}
		}()
	})
}

// shadeOf is how far the corner that is seen of a window is from the one that has its place.
func shadeOf(w *application.WebviewWindow) image.Point {
	var id xproto.Window
	application.InvokeSync(func() { id = window11(w) })
	x := &xcamera{}
	if id == 0 || x.connect() != nil {
		return image.Point{}
	}
	defer x.c.Close()
	return x.shade(id)
}

// shade is the room for a shadow that GTK has around a window, on the left and above.
func (x *xcamera) shade(w xproto.Window) (room image.Point) {
	if sides := x.numbers(w, "_GTK_FRAME_EXTENTS"); len(sides) == 4 { // left, right, top and bottom
		room = image.Pt(int(sides[0]), int(sides[2]))
	}
	return room
}

func (x *xcamera) wantsNoKeys(w xproto.Window) {
	const inputHint, longs = 1, 9 // the first number of WM_HINTS says which of the others count. The second is about the keys
	hints := make([]byte, 4*longs)
	copy(hints, x.property(w, "WM_HINTS"))
	xgb.Put32(hints, xgb.Get32(hints)|inputHint)
	xgb.Put32(hints[4:], 0)
	_ = xproto.ChangePropertyChecked(x.c, xproto.PropModeReplace, w, xproto.AtomWmHints, xproto.AtomWmHints, 32, longs, hints).Check()

	var rest []byte
	take := uint32(x.atom("WM_TAKE_FOCUS"))
	for b := x.property(w, "WM_PROTOCOLS"); len(b) >= 4; b = b[4:] {
		if xgb.Get32(b) != take {
			rest = append(rest, b[:4]...)
		}
	}
	_ = xproto.ChangePropertyChecked(x.c, xproto.PropModeReplace, w, x.atom("WM_PROTOCOLS"), xproto.AtomAtom, 32, uint32(len(rest)/4), rest).Check()
}

// blank has a window that is not drawn yet be transparent, or it shows a piece of the desktop that
// it takes along when it is moved. That is only for a desktop which puts its windows together: on
// others it would be black.
func (x *xcamera) blank(w xproto.Window) {
	if by, err := xproto.GetSelectionOwner(x.c, x.atom(fmt.Sprint("_NET_WM_CM_S", x.c.DefaultScreen))).Reply(); err != nil || by.Owner == 0 {
		return
	}
	if g, err := xproto.GetGeometry(x.c, xproto.Drawable(w)).Reply(); err != nil || g.Depth != 32 {
		return
	}
	_ = xproto.ChangeWindowAttributesChecked(x.c, w, xproto.CwBackPixel, []uint32{0}).Check()
	_ = xproto.ClearAreaChecked(x.c, true, w, 0, 0, 0, 0).Check() // GTK draws it again if it has been
}
