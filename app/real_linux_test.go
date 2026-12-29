package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

// screen11 is the test's own way to the X server.
var screen11 = &xcamera{}

func cannotPress() string {
	x := screen11
	if err := x.connect(); err != nil {
		return err.Error()
	}
	if err := xtest.Init(x.c); err != nil {
		return "this X server takes no keys from a program"
	}
	if len(x.numbers(x.root, "_NET_SUPPORTING_WM_CHECK")) == 0 {
		return "without a window manager no window has the keys"
	}
	bus, err := dbus.SessionBus()
	if err != nil {
		return "there is no session bus"
	}
	// The app only goes without a window if the desktop shows icons for apps.
	_ = bus.Export(noTray{}, "/StatusNotifierWatcher", "org.kde.StatusNotifierWatcher")
	_, _ = bus.RequestName("org.kde.StatusNotifierWatcher", dbus.NameFlagDoNotQueue)
	return ""
}

// noTray says that it has the icons, and does nothing with them.
type noTray struct{}

func (noTray) RegisterStatusNotifierItem(string) *dbus.Error { return nil }

func input11(what, detail byte, at image.Point) {
	xtest.FakeInput(screen11.c, what, detail, 0, screen11.root, int16(at.X), int16(at.Y), 0)
	screen11.c.Sync()
	time.Sleep(10 * time.Millisecond)
}

func hover(at image.Point) { input11(xproto.MotionNotify, 0, at) }

func dragged(at image.Point) { hover(at) }

func button(_ image.Point, down bool) {
	if down {
		input11(xproto.ButtonPress, 1, image.Point{})
	} else {
		input11(xproto.ButtonRelease, 1, image.Point{})
	}
}

type realKeys []xproto.Keysym

var theHotkey, theEscape = realKeys{0xffe3, 0xffe1, '2'}, realKeys{0xff1b} // Control_L, Shift_L

func press(keys realKeys) {
	first, last := xproto.Setup(screen11.c).MinKeycode, xproto.Setup(screen11.c).MaxKeycode
	all, err := xproto.GetKeyboardMapping(screen11.c, first, byte(last-first+1)).Reply()
	if err != nil {
		return
	}
	var codes []byte
	for _, k := range keys {
		if i := slices.Index(all.Keysyms, k); i >= 0 {
			codes = append(codes, byte(first)+byte(i/int(all.KeysymsPerKeycode)))
		}
	}
	for _, c := range codes {
		input11(xproto.KeyPress, c, image.Point{})
	}
	for _, c := range slices.Backward(codes) {
		input11(xproto.KeyRelease, c, image.Point{})
	}
}

// scale is what GTK shows everything at.
func scale() float64 {
	if k, err := strconv.ParseFloat(os.Getenv("GDK_SCALE"), 64); err == nil {
		return k
	}
	return 1
}

// lastRoom is the screen on the right, if there are several. The window in front goes there.
func lastRoom(front aim) (room image.Rectangle) {
	x := screen11
	if randr.Init(x.c) != nil {
		return room
	}
	_, _ = randr.QueryVersion(x.c, 1, 5).Reply()
	got, err := randr.GetMonitors(x.c, x.root, true).Reply()
	if err != nil || len(got.Monitors) < 2 {
		return room
	}
	for _, m := range got.Monitors {
		if at := image.Pt(int(m.X), int(m.Y)); at.X >= room.Min.X {
			room = image.Rectangle{Min: at, Max: at.Add(image.Pt(int(m.Width), int(m.Height)))}
		}
	}
	w := xproto.Window(front.id)
	for start := time.Now(); !x.place(w).In(room) && time.Since(start) < 3*time.Second; time.Sleep(100 * time.Millisecond) {
		xproto.ConfigureWindow(x.c, w, xproto.ConfigWindowX|xproto.ConfigWindowY, []uint32{uint32(room.Min.X + 100), uint32(room.Min.Y + 80)})
		x.c.Sync()
	}
	return room
}

func windowsOf(pid uint32) (all []realWindow) {
	x := screen11
	for _, id := range x.numbers(x.root, "_NET_CLIENT_LIST_STACKING") {
		w := xproto.Window(id)
		if of := x.numbers(w, "_NET_WM_PID"); len(of) == 0 || of[0] != pid {
			continue
		}
		if is, err := xproto.GetWindowAttributes(x.c, w).Reply(); err == nil && is.MapState == xproto.MapStateViewable {
			at := x.place(w)
			if room := x.numbers(w, "_GTK_FRAME_EXTENTS"); len(room) == 4 { // for a shadow around it
				at = image.Rect(at.Min.X+int(room[0]), at.Min.Y+int(room[2]), at.Max.X-int(room[1]), at.Max.Y-int(room[3]))
			}
			all = append(all, realWindow{uint64(w), at, string(x.property(w, "_NET_WM_NAME"))})
		}
	}
	return all
}

// troubles keeps what windows there are.
func troubles(pid uint32, dir string) (later func()) {
	return func() {
		x := screen11
		all := fmt.Sprintf("the app is %d\n", pid)
		for _, id := range x.numbers(x.root, "_NET_CLIENT_LIST_STACKING") {
			w := xproto.Window(id)
			is, _ := xproto.GetWindowAttributes(x.c, w).Reply()
			all += fmt.Sprintf("%d of %v at %v, %q, %+v\n", id, x.numbers(w, "_NET_WM_PID"), x.place(w), x.property(w, "_NET_WM_NAME"), is)
		}
		if dir != "" {
			_ = os.WriteFile(filepath.Join(dir, "real-windows.txt"), []byte(all), 0o644)
		}
	}
}

func follow(uintptr, uint32, func(string)) (stranger func() string, stop func()) {
	return func() string { return "" }, func() {}
}
