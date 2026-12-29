package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb"
	"github.com/jezek/xgb/composite"
	"github.com/jezek/xgb/xproto"
	"github.com/leaanthony/pair/app/internal/document"
)

// newCamera is for the windows of X11. Under Wayland no app sees another's windows, and the
// desktop takes the picture that the person chooses in a dialog of its own.
func newCamera(dark func() bool, room func(near image.Rectangle) image.Rectangle) camera {
	c := camera{allowed: func() bool { return true }, dark: dark}
	if onWayland() {
		c.chosen = true
		c.front = func(string) (aim, error) { return aim{app: "window"}, nil }
		c.take = func(aim) (*document.Picture, error) { return portalShot() }
		return c
	}
	x := &xcamera{}
	c.front, c.take, c.pointer, c.room, c.asSeen = x.front, x.take, x.pointer, room, x.asSeen
	if strings.Contains(os.Getenv("XDG_CURRENT_DESKTOP"), "GNOME") {
		c.dark, c.setDark = gnomeIsDark, gnomeDark
	}
	return c
}

// xcamera has a connection of its own to the X server, which GTK in this process knows
// nothing of. Another window can go at any time, and is an error here, not the end.
type xcamera struct {
	mu    sync.Mutex
	c     *xgb.Conn
	root  xproto.Window
	atoms map[string]xproto.Atom
	kept  xproto.Window // the one that the server has a whole picture of, whatever covers it
	from  image.Point   // and where in it the last picture starts
	scale float64
}

func (x *xcamera) connect() error {
	if x.c != nil {
		return nil
	}
	c, err := xgb.NewConn()
	if err != nil {
		return errors.New("there is no X server to ask for windows")
	}
	if err := composite.Init(c); err != nil {
		c.Close()
		return errors.New("this X server can't take pictures of one window alone")
	}
	if _, err := composite.QueryVersion(c, 0, 4).Reply(); err != nil { // it wants to be asked first
		c.Close()
		return err
	}
	x.c, x.root, x.atoms, x.kept = c, xproto.Setup(c).DefaultScreen(c).Root, map[string]xproto.Atom{}, 0
	x.scale = 1
	if _, dpi, ok := strings.Cut(string(x.property(x.root, "RESOURCE_MANAGER")), "Xft.dpi:"); ok {
		line, _, _ := strings.Cut(dpi, "\n")
		if v, err := strconv.ParseFloat(strings.TrimSpace(line), 64); err == nil && v > 0 {
			x.scale = v / 96
		}
	}
	return nil
}

func (x *xcamera) atom(name string) xproto.Atom {
	if a, ok := x.atoms[name]; ok {
		return a
	}
	r, err := xproto.InternAtom(x.c, false, uint16(len(name)), name).Reply()
	if err != nil {
		return 0
	}
	x.atoms[name] = r.Atom
	return r.Atom
}

func (x *xcamera) property(w xproto.Window, name string) []byte {
	r, err := xproto.GetProperty(x.c, false, w, x.atom(name), xproto.GetPropertyTypeAny, 0, 1<<16).Reply()
	if err != nil {
		return nil
	}
	return r.Value
}

func (x *xcamera) numbers(w xproto.Window, name string) (out []uint32) {
	for b := x.property(w, name); len(b) >= 4; b = b[4:] {
		out = append(out, xgb.Get32(b))
	}
	return out
}

func (x *xcamera) front(app string) (aim, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if err := x.connect(); err != nil {
		return aim{}, err
	}
	// The one with the keys, and then those below, as this app can be in front itself.
	look := x.numbers(x.root, "_NET_ACTIVE_WINDOW")
	stack := x.numbers(x.root, "_NET_CLIENT_LIST_STACKING")
	for i := len(stack) - 1; i >= 0; i-- {
		look = append(look, stack[i])
	}
	var others []string
	for _, id := range look {
		w := xproto.Window(id)
		if id == 0 || !x.shows(w) {
			continue
		}
		if called(x.app(w), app) {
			return aim{id: uintptr(id), app: x.app(w), at: x.wholePlace(w)}, nil
		}
		others = append(others, x.app(w))
	}
	return aim{}, noWindow(app, others...)
}

// shows says whether a window is there to be seen, is one of an app, and not of this one.
func (x *xcamera) shows(w xproto.Window) bool {
	if pid := x.numbers(w, "_NET_WM_PID"); len(pid) > 0 && int(pid[0]) == os.Getpid() {
		return false
	}
	for _, kind := range x.numbers(w, "_NET_WM_WINDOW_TYPE") {
		switch xproto.Atom(kind) {
		case x.atom("_NET_WM_WINDOW_TYPE_DOCK"), x.atom("_NET_WM_WINDOW_TYPE_DESKTOP"):
			return false
		}
	}
	at, err := xproto.GetWindowAttributes(x.c, w).Reply()
	return err == nil && at.MapState == xproto.MapStateViewable
}

// place is where a window is on the screen.
func (x *xcamera) place(w xproto.Window) image.Rectangle {
	g, err := xproto.GetGeometry(x.c, xproto.Drawable(w)).Reply()
	if err != nil {
		return image.Rectangle{}
	}
	at, err := xproto.TranslateCoordinates(x.c, w, x.root, 0, 0).Reply()
	if err != nil {
		return image.Rectangle{}
	}
	return image.Rect(0, 0, int(g.Width), int(g.Height)).Add(image.Pt(int(at.DstX), int(at.DstY)))
}

// whole is the frame that a window manager can put a window in, which has the title. in is what
// nobody sees of it on each side: apps that draw their own frame have its shadow in the window.
func (x *xcamera) whole(w xproto.Window) (frame xproto.Window, in struct{ left, right, top, foot int }, err error) {
	for frame = w; ; {
		t, err := xproto.QueryTree(x.c, frame).Reply()
		if err != nil {
			return frame, in, err
		}
		if t.Parent == t.Root || t.Parent == 0 {
			break
		}
		frame = t.Parent
	}
	if cut := x.numbers(w, "_GTK_FRAME_EXTENTS"); len(cut) == 4 && frame == w {
		in.left, in.right, in.top, in.foot = int(cut[0]), int(cut[1]), int(cut[2]), int(cut[3])
	}
	return frame, in, nil
}

// wholePlace is where all of that is on the screen.
func (x *xcamera) wholePlace(w xproto.Window) image.Rectangle {
	frame, in, err := x.whole(w)
	if err != nil {
		return x.place(w)
	}
	at := x.place(frame)
	return image.Rectangle{Min: at.Min.Add(image.Pt(in.left, in.top)), Max: at.Max.Sub(image.Pt(in.right, in.foot))}
}

// app is the second name in WM_CLASS: Firefox, or org.gnome.Nautilus.
func (x *xcamera) app(w xproto.Window) string {
	names := strings.Split(strings.TrimRight(string(x.property(w, "WM_CLASS")), "\x00"), "\x00")
	name := names[len(names)-1]
	return name[strings.LastIndexByte(name, '.')+1:]
}

func (x *xcamera) take(of aim) (*document.Picture, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if err := x.connect(); err != nil {
		return nil, err
	}
	var p *document.Picture
	var err error
	if of.part {
		p, err = x.part(of.at)
	} else {
		p, err = x.picture(xproto.Window(of.id))
	}
	if err != nil {
		if _, gone := err.(xgb.Error); !gone {
			x.c.Close() // it may be the connection
			x.c = nil
		}
		if of.part {
			return nil, errors.New("the screen has another size now")
		}
		return nil, errors.New("the window has gone")
	}
	return p, nil
}

// part is what the screen shows at a place. Nothing can be left out of that.
func (x *xcamera) part(at image.Rectangle) (*document.Picture, error) {
	x.clears(at)
	return x.pixels(xproto.Drawable(x.root), at)
}

// asSeen is what the screen shows at a place, with all that is there.
func (x *xcamera) asSeen(at image.Rectangle) (*document.Picture, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if err := x.connect(); err != nil {
		return nil, err
	}
	return x.pixels(xproto.Drawable(x.root), at)
}

// clears waits for the small windows of this app to go from a place, but not for ever.
func (x *xcamera) clears(at image.Rectangle) {
	waited := false
	for start := time.Now(); time.Since(start) < time.Second; waited = true {
		there := false
		for _, id := range x.numbers(x.root, "_NET_CLIENT_LIST_STACKING") {
			w := xproto.Window(id)
			if pid := x.numbers(w, "_NET_WM_PID"); len(pid) == 0 || int(pid[0]) != os.Getpid() {
				continue
			}
			hints := x.numbers(w, "WM_HINTS") // see wantsNoKeys
			there = there || len(hints) > 1 && hints[0]&1 != 0 && hints[1] == 0 && x.place(w).Overlaps(at)
		}
		if !there {
			if waited {
				time.Sleep(100 * time.Millisecond) // what was covered is drawn now
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// pixels is a part of a window, or of a picture that the server has.
func (x *xcamera) pixels(of xproto.Drawable, at image.Rectangle) (*document.Picture, error) {
	r, err := xproto.GetImage(x.c, xproto.ImageFormatZPixmap, of, int16(at.Min.X), int16(at.Min.Y), uint16(at.Dx()), uint16(at.Dy()), ^uint32(0)).Reply()
	if err != nil {
		return nil, err
	}
	if r.Depth != 24 && r.Depth != 32 || len(r.Data) < at.Dx()*at.Dy()*4 {
		return nil, fmt.Errorf("the screen has %d bits for a pixel, and Studio needs 24", r.Depth)
	}
	if xproto.Setup(x.c).ImageByteOrder == xproto.ImageOrderMSBFirst {
		return nil, errors.New("the pixels of this screen are the other way round")
	}
	out := r.Data[:at.Dx()*at.Dy()*4]
	straight(out, r.Depth == 32)
	return document.NewPicture(at.Dx(), at.Dy(), out), nil
}

// pointer is where the pointer is in the last picture.
func (x *xcamera) pointer(of aim) document.Pointer {
	x.mu.Lock()
	defer x.mu.Unlock()
	in, from := x.kept, x.from
	if of.part {
		in, from = x.root, of.at.Min
	}
	if x.c == nil || in == 0 {
		return document.Pointer{}
	}
	r, err := xproto.QueryPointer(x.c, in).Reply()
	if err != nil || !r.SameScreen {
		return document.Pointer{}
	}
	return document.Pointer{X: int(r.WinX) - from.X, Y: int(r.WinY) - from.Y, Scale: x.scale}
}

func (x *xcamera) picture(w xproto.Window) (*document.Picture, error) {
	frame, in, err := x.whole(w)
	if err != nil {
		return nil, err
	}
	if frame != x.kept {
		if x.kept != 0 {
			composite.UnredirectWindow(x.c, x.kept, composite.RedirectAutomatic)
		}
		if err := composite.RedirectWindowChecked(x.c, frame, composite.RedirectAutomatic).Check(); err != nil {
			return nil, err
		}
		x.kept = frame
		time.Sleep(120 * time.Millisecond) // what was covered is drawn now
	}
	g, err := xproto.GetGeometry(x.c, xproto.Drawable(frame)).Reply()
	if err != nil {
		return nil, err
	}
	pix, err := xproto.NewPixmapId(x.c)
	if err != nil {
		return nil, err
	}
	if err := composite.NameWindowPixmapChecked(x.c, frame, pix).Check(); err != nil {
		return nil, err
	}
	defer xproto.FreePixmap(x.c, pix)
	b := int(g.BorderWidth) // the pixmap has it around the window
	x.from = image.Pt(in.left, in.top)
	wide, high := int(g.Width)-in.left-in.right, int(g.Height)-in.top-in.foot
	if wide <= 0 || high <= 0 {
		return nil, errors.New("the window is empty")
	}
	return x.pixels(xproto.Drawable(pix), image.Rect(0, 0, wide, high).Add(image.Pt(b+in.left, b+in.top)))
}

// portalShot has the desktop take a picture, and its own dialog ask of what.
func portalShot() (*document.Picture, error) {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, errors.New("the desktop can't be asked for a picture")
	}
	defer bus.Close()
	gnome := gnomeVersion(bus)
	said := make(chan *dbus.Signal, 8)
	bus.Signal(said)
	if err := bus.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.portal.Request"), dbus.WithMatchMember("Response")); err != nil {
		return nil, err
	}
	const desktop = "org.freedesktop.portal.Desktop"
	if err := bus.AddMatchSignal(dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, desktop)); err != nil {
		return nil, err
	}
	var asked dbus.ObjectPath
	options := map[string]dbus.Variant{"interactive": dbus.MakeVariant(true), "modal": dbus.MakeVariant(false)}
	if err := bus.Object(desktop, "/org/freedesktop/portal/desktop").
		Call("org.freedesktop.portal.Screenshot.Screenshot", 0, "", options).Store(&asked); err != nil {
		return nil, errors.New("this desktop takes no pictures for other apps")
	}
	for s := range said {
		if s.Name == "org.freedesktop.DBus.NameOwnerChanged" {
			if len(s.Body) == 3 && s.Body[1] == "" { // it was started for this
				continue
			}
			break // the one that was asked is gone, and says no more
		}
		if s.Path != asked || len(s.Body) != 2 {
			continue
		}
		if code, _ := s.Body[0].(uint32); code != 0 {
			if gnome > 0 && gnome < 49 {
				if p := late(time.Now().Add(-time.Second)); p != nil {
					return p, nil
				}
			}
			return nil, errNever
		}
		results, _ := s.Body[1].(map[string]dbus.Variant)
		at, _ := results["uri"].Value().(string)
		u, err := url.Parse(at)
		if err != nil || u.Scheme != "file" {
			return nil, errors.New("the desktop gave no picture")
		}
		if gnome == 0 { // which keeps what its dialog takes, and says so
			defer os.Remove(u.Path)
		}
		raw, err := os.ReadFile(u.Path)
		if err != nil {
			return nil, err
		}
		p, err := document.Decode(raw, 0)
		if err != nil {
			return nil, err
		}
		return framed(p), nil
	}
	return nil, errors.New("the desktop gave no answer")
}

// framed is a picture of a window without the shadow around it, as Studio takes them itself.
// The window is the part that nothing shines through. If its sides are not whole, or what is
// around it doesn't fade, that is not all of the window, and the picture stays as it is.
func framed(p *document.Picture) *document.Picture {
	pix, all := p.Pix(), image.Rect(0, 0, p.W, p.H)
	alpha := func(x, y int) int { return int(pix[(y*p.W+x)*4+3]) }
	in, most := image.Rectangle{}, 0
	for y := range p.H {
		first, last := 0, p.W-1
		for first < p.W && alpha(first, y) < 255 {
			first++
		}
		for last > first && alpha(last, y) < 255 {
			last--
		}
		in = in.Union(image.Rect(first, y, last+1, y+1))
	}
	if in.Empty() || in == all {
		return p
	}
	for y := range p.H {
		for x := range p.W {
			if !image.Pt(x, y).In(in) {
				most = max(most, alpha(x, y))
			}
		}
	}
	for _, side := range []struct {
		edge image.Rectangle
		out  image.Point // the way from it to the edge of the picture
		far  int         // and how far that is
	}{
		{image.Rect(in.Min.X, in.Min.Y, in.Max.X, in.Min.Y+1), image.Pt(0, -1), in.Min.Y},
		{image.Rect(in.Min.X, in.Max.Y-1, in.Max.X, in.Max.Y), image.Pt(0, 1), p.H - in.Max.Y},
		{image.Rect(in.Min.X, in.Min.Y, in.Min.X+1, in.Max.Y), image.Pt(-1, 0), in.Min.X},
		{image.Rect(in.Max.X-1, in.Min.Y, in.Max.X, in.Max.Y), image.Pt(1, 0), p.W - in.Max.X},
	} {
		whole := 0
		for y := side.edge.Min.Y; y < side.edge.Max.Y; y++ {
			for x := side.edge.Min.X; x < side.edge.Max.X; x++ {
				if alpha(x, y) == 255 {
					whole++
				}
			}
		}
		beside := func(n int) int {
			at := side.edge.Min.Add(side.edge.Size().Div(2)).Add(side.out.Mul(n))
			return alpha(at.X, at.Y)
		}
		if whole*2 < side.edge.Dx()*side.edge.Dy() || most > 200 || side.far > 0 && beside((side.far+1)/2) > beside(1)*2/3+4 {
			return p
		}
	}
	out := make([]byte, 0, in.Dx()*in.Dy()*4)
	for y := in.Min.Y; y < in.Max.Y; y++ {
		out = append(out, pix[(y*p.W+in.Min.X)*4:][:in.Dx()*4]...)
	}
	q := document.NewPicture(in.Dx(), in.Dy(), out)
	q.Space, q.Profile = p.Space, p.Profile
	return q
}

// gnomeVersion is 46 for GNOME 46.2, and 0 for another desktop.
func gnomeVersion(bus *dbus.Conn) int {
	var v dbus.Variant
	if bus.Object("org.gnome.Shell", "/org/gnome/Shell").
		Call("org.freedesktop.DBus.Properties.Get", dbus.FlagNoAutoStart, "org.gnome.Shell", "ShellVersion").Store(&v) != nil {
		return 0
	}
	said, _ := v.Value().(string)
	major, _, _ := strings.Cut(said, ".")
	n, _ := strconv.Atoi(major)
	return n
}

// late is the picture that was saved since a moment. GNOME before version 49 says that there is
// none once its dialog has faded away, and that can be before it has saved it. It does so
// in a folder among the pictures, with a name in the language of the desktop. If nothing comes,
// it was cancelled.
func late(since time.Time) *document.Picture {
	dir := picturesDir()
	for range 15 {
		time.Sleep(100 * time.Millisecond)
		folders, _ := os.ReadDir(dir)
		for _, folder := range folders {
			if at, err := folder.Info(); err != nil || at.ModTime().Before(since.Add(-10*time.Second)) {
				continue // nothing new is in it
			}
			files, _ := os.ReadDir(filepath.Join(dir, folder.Name()))
			for _, f := range files {
				if at, err := f.Info(); err != nil || at.ModTime().Before(since) || filepath.Ext(f.Name()) != ".png" {
					continue
				}
				raw, err := os.ReadFile(filepath.Join(dir, folder.Name(), f.Name()))
				if err != nil || !gnomeMade(raw) {
					continue
				}
				if p, err := document.Decode(raw, 0); err == nil { // or it is still being written
					return framed(p)
				}
			}
		}
	}
	return nil
}

// gnomeMade says whether a PNG is a screenshot of GNOME, which writes so in it. Other programs
// save pictures as well.
func gnomeMade(raw []byte) bool {
	head, _, _ := bytes.Cut(raw, []byte("IDAT"))
	return bytes.Contains(head, []byte("gnome-screenshot"))
}

// picturesDir is where someone has their pictures. GNOME takes the home folder if nothing says so.
func picturesDir() string {
	home, _ := os.UserHomeDir()
	config, err := os.UserConfigDir()
	if err != nil {
		return home
	}
	raw, _ := os.ReadFile(filepath.Join(config, "user-dirs.dirs"))
	for line := range strings.Lines(string(raw)) {
		if at, ok := strings.CutPrefix(strings.TrimSpace(line), "XDG_PICTURES_DIR="); ok {
			return strings.Replace(strings.Trim(at, `"`), "$HOME", home, 1)
		}
	}
	return home
}

// gnomeTheme is what the settings of GNOME say about light and dark. Apps of an older GTK go
// by the name of their theme, and some themes have a dark one beside them.
type gnomeTheme struct{ scheme, theme string }

// gnomeSwap is the last swap, so that the next one leaves everything as it was.
var gnomeSwap struct {
	sync.Mutex
	was, is gnomeTheme
}

func gnomeSetting(name string) string {
	raw, _ := exec.Command("gsettings", "get", "org.gnome.desktop.interface", name).Output()
	return strings.Trim(strings.TrimSpace(string(raw)), "'")
}

func gnomeSet(name, value string) error {
	if out, err := exec.Command("gsettings", "set", "org.gnome.desktop.interface", name, value).CombinedOutput(); err != nil {
		return errors.New("the theme can't be swapped: " + strings.TrimSpace(string(out)))
	}
	return nil
}

func (t gnomeTheme) dark() bool { return strings.Contains(t.scheme, "dark") }

func gnomeIsDark() bool { return gnomeTheme{scheme: gnomeSetting("color-scheme")}.dark() }

func gnomeDark(on bool) error {
	swap := &gnomeSwap
	swap.Lock()
	defer swap.Unlock()
	is := gnomeTheme{gnomeSetting("color-scheme"), gnomeSetting("gtk-theme")}
	to := gnomeTheme{"default", strings.TrimSuffix(is.theme, "-dark")}
	if on {
		to.scheme, to.theme = "prefer-dark", to.theme+"-dark"
	}
	if _, err := os.Stat(filepath.Join(gnomeThemes, to.theme)); err != nil {
		to.theme = is.theme
	}
	if is == swap.is && swap.was.dark() == on {
		to = swap.was
	}
	if err := gnomeSet("color-scheme", to.scheme); err != nil {
		return err
	}
	if to.theme != is.theme {
		_ = gnomeSet("gtk-theme", to.theme)
	}
	swap.was, swap.is = is, to
	return nil
}

var gnomeThemes = "/usr/share/themes"
