package main

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/leaanthony/pair/app/internal/document"
)

var (
	gdi32     = syscall.NewLazyDLL("gdi32.dll")
	dwmapi    = syscall.NewLazyDLL("dwmapi.dll")
	kernel32  = syscall.NewLazyDLL("kernel32.dll")
	advapi32  = syscall.NewLazyDLL("advapi32.dll")
	version32 = syscall.NewLazyDLL("version.dll")
	shcore    = syscall.NewLazyDLL("shcore.dll")
	ntdll     = syscall.NewLazyDLL("ntdll.dll")
)

// call has Windows do something. What args point to stays where it is meanwhile, if the pointer
// becomes a number within the call.
//
//go:uintptrescapes
func call(dll *syscall.LazyDLL, name string, args ...uintptr) uintptr {
	r, _, _ := dll.NewProc(name).Call(args...)
	return r
}

type winRect struct{ Left, Top, Right, Bottom int32 }

func newCamera(dark func() bool, room func(near image.Rectangle) image.Rectangle) camera {
	c := camera{allowed: func() bool { return true }, front: winFront, take: patient(winTake), pointer: winPointer, dark: dark, setDark: winDark}
	if winBuild() >= 19041 { // or this app's own windows would be in the picture of a screen
		c.room = room
	}
	return c
}

// winBuild is what the versions of Windows count up. Windows 10 of May 2020 is 19041.
func winBuild() uint32 {
	version := struct {
		size, major, minor, build, platform uint32
		pack                                [128]uint16
	}{size: 276}
	call(ntdll, "RtlGetVersion", uintptr(unsafe.Pointer(&version)))
	return version.build
}

var enumerated struct {
	sync.Mutex
	add      func(window uintptr) bool // false for enough
	callback uintptr                   // Windows has room for few, and they stay
}

// eachWindow goes through the windows from front to back.
func eachWindow(add func(window uintptr) bool) {
	e := &enumerated
	e.Lock()
	defer e.Unlock()
	if e.add = add; e.callback == 0 {
		e.callback = syscall.NewCallback(func(window, _ uintptr) uintptr {
			if enumerated.add(window) {
				return 1
			}
			return 0
		})
	}
	call(user32, "EnumWindows", e.callback, 0)
}

// winFront is the window with the keys. After a press on the tray that is the taskbar, and
// then it is the one furthest in front. Those that stay in front of all others, such as a
// small one with a film, come last. With a name it is the same for the windows of that app.
func winFront(name string) (aim, error) {
	var found, above aim
	var others []string
	look := func(w uintptr) bool {
		switch app, ok := winApp(w); {
		case ok && called(app, name):
			found = aim{id: w, app: app, at: winBounds(w).place()}
		case ok:
			others = append(others, app)
		}
		return found.id == 0
	}
	if w := call(user32, "GetForegroundWindow"); w == 0 || look(w) {
		const more, topmost = ^uintptr(19), 0x8 // GWL_EXSTYLE is -20; WS_EX_TOPMOST
		eachWindow(func(w uintptr) bool {
			if look(w); found.id != 0 && call(user32, "GetWindowLongW", w, more)&topmost != 0 {
				if above.id == 0 {
					above = found
				}
				found = aim{}
			}
			return found.id == 0
		})
		if found.id == 0 {
			found = above
		}
	}
	if found.id == 0 {
		return found, noWindow(name, others...)
	}
	return found, nil
}

// winApp is the name of the app that a window is of. It is not ok for one that isn't there
// to be seen, belongs to the desktop, or is this app's own.
func winApp(w uintptr) (name string, ok bool) {
	const cloaked, exStyle, toolWindow = 14, ^uintptr(19), 0x80 // DWMWA_CLOAKED; GWL_EXSTYLE is -20
	if call(user32, "IsWindowVisible", w) == 0 || call(user32, "IsIconic", w) != 0 || call(user32, "GetWindowLongW", w, exStyle)&toolWindow != 0 {
		return "", false
	}
	var hidden uint32
	if call(dwmapi, "DwmGetWindowAttribute", w, cloaked, uintptr(unsafe.Pointer(&hidden)), 4); hidden != 0 { // on another desktop, or asleep
		return "", false
	}
	var pid uint32
	call(user32, "GetWindowThreadProcessId", w, uintptr(unsafe.Pointer(&pid)))
	if int(pid) == os.Getpid() {
		return "", false
	}
	buf := make([]uint16, 512)
	of := func(n uintptr) string { return syscall.UTF16ToString(buf[:min(int(n), len(buf))]) }
	class := of(call(user32, "GetClassNameW", w, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))))
	switch class {
	case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "NotifyIconOverflowWindow", "TopLevelWindowForOverflowXamlIsland":
		return "", false
	}
	var at winRect
	if call(user32, "GetWindowRect", w, uintptr(unsafe.Pointer(&at))); at.Right-at.Left < 60 || at.Bottom-at.Top < 40 {
		return "", false
	}
	title := of(call(user32, "GetWindowTextW", w, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))))
	const query = 0x1000 // PROCESS_QUERY_LIMITED_INFORMATION
	if p := call(kernel32, "OpenProcess", query, 0, uintptr(pid)); p != 0 {
		defer call(kernel32, "CloseHandle", p)
		n := uint32(len(buf))
		if call(kernel32, "QueryFullProcessImageNameW", p, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))) != 0 {
			path := of(uintptr(n))
			if name = strings.TrimSuffix(filepath.Base(path), ".exe"); !strings.EqualFold(name, storeApps) {
				name = cmp.Or(winCalled(path), name)
			}
		}
	}
	if name == "" || strings.EqualFold(name, storeApps) {
		name = title
	}
	return name, name != ""
}

// storeApps holds the windows of the apps of the store.
const storeApps = "ApplicationFrameHost"

// winCalled is what a program says that it is called: "Microsoft Edge" for msedge.exe. It is
// empty if it doesn't say. There are two places for it, and with the one some tell a story, and
// with the other they are all "Microsoft Office", so it is the shorter one.
func winCalled(path string) string {
	text := func(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
	size := call(version32, "GetFileVersionInfoSizeW", uintptr(unsafe.Pointer(text(path))), 0)
	if size == 0 {
		return ""
	}
	all := make([]byte, size)
	if call(version32, "GetFileVersionInfoW", uintptr(unsafe.Pointer(text(path))), 0, size, uintptr(unsafe.Pointer(&all[0]))) == 0 {
		return ""
	}
	var at *uint16
	var n uint32
	find := func(what string) []uint16 {
		if call(version32, "VerQueryValueW", uintptr(unsafe.Pointer(&all[0])), uintptr(unsafe.Pointer(text(what))), uintptr(unsafe.Pointer(&at)), uintptr(unsafe.Pointer(&n))) == 0 {
			return nil
		}
		return unsafe.Slice(at, n)
	}
	language := find(`\VarFileInfo\Translation`)
	if len(language) < 4 { // its size is in bytes, and that of a text in letters
		return ""
	}
	name := ""
	for _, where := range []string{"FileDescription", "ProductName"} {
		s := strings.TrimSpace(syscall.UTF16ToString(find(fmt.Sprintf(`\StringFileInfo\%04x%04x\%s`, language[0], language[1], where))))
		if s != "" && (name == "" || len(s) < len(name)) {
			name = s
		}
	}
	return name
}

type bitmapHeader struct {
	Size                         uint32
	Width, Height                int32
	Planes, Bits                 uint16
	Compression, SizeImage       uint32
	XPerMeter, YPerMeter         int32
	ColoursUsed, ColoursThatHelp uint32
	_                            [4]uint32
}

// winRoom is what a window takes, in pixels as its program counts them. An old program knows
// nothing of screens with more pixels. Windows enlarges what it draws, and its picture is
// better without that.
type winRoom struct {
	size             image.Point
	seen             image.Rectangle // what can be seen of that: it has borders that nobody sees
	left, top, scale float64         // where that begins on the screen, and how many of its pixels one has
}

func winBounds(w uintptr) (r winRoom) {
	var on, own, seen winRect
	call(user32, "GetWindowRect", w, uintptr(unsafe.Pointer(&on)))
	const frame = 9 // DWMWA_EXTENDED_FRAME_BOUNDS
	if call(dwmapi, "DwmGetWindowAttribute", w, frame, uintptr(unsafe.Pointer(&seen)), 16) != 0 {
		seen = on
	}
	asItsProgram(w, func() { call(user32, "GetWindowRect", w, uintptr(unsafe.Pointer(&own))) })
	r.size = image.Pt(int(own.Right-own.Left), int(own.Bottom-own.Top))
	r.left, r.top, r.scale = float64(seen.Left), float64(seen.Top), 1
	if r.size.X > 0 {
		r.scale = float64(on.Right-on.Left) / float64(r.size.X)
	}
	from := func(a, b int32) int { return int(math.Round(float64(a-b) / r.scale)) }
	r.seen = image.Rect(from(seen.Left, on.Left), from(seen.Top, on.Top), from(seen.Right, on.Left), from(seen.Bottom, on.Top)).Intersect(image.Rectangle{Max: r.size})
	return r
}

// place is where that can be seen on the screen.
func (r winRoom) place() image.Rectangle {
	at, long := image.Pt(int(r.left), int(r.top)), func(n int) int { return int(math.Round(float64(n) * r.scale)) }
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(long(r.seen.Dx()), long(r.seen.Dy())))}
}

// asItsProgram has Windows count pixels as it does for the program of a window.
func asItsProgram(w uintptr, do func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	was := call(user32, "SetThreadDpiAwarenessContext", call(user32, "GetWindowDpiAwarenessContext", w))
	defer call(user32, "SetThreadDpiAwarenessContext", was)
	do()
}

// winPointer is where the pointer is in a picture.
func winPointer(of aim) document.Pointer {
	var at struct{ X, Y int32 }
	if call(user32, "GetCursorPos", uintptr(unsafe.Pointer(&at))) == 0 {
		return document.Pointer{}
	}
	if of.part {
		on := winRect{int32(of.at.Min.X), int32(of.at.Min.Y), int32(of.at.Max.X), int32(of.at.Max.Y)}
		dpi, same := uint32(96), uint32(0)
		const nearest = 2 // MONITOR_DEFAULTTONEAREST
		call(shcore, "GetDpiForMonitor", call(user32, "MonitorFromRect", uintptr(unsafe.Pointer(&on)), nearest), 0, uintptr(unsafe.Pointer(&dpi)), uintptr(unsafe.Pointer(&same)))
		return document.Pointer{X: int(at.X) - of.at.Min.X, Y: int(at.Y) - of.at.Min.Y, Scale: float64(dpi) / 96}
	}
	r := winBounds(of.id)
	in := func(at int32, from float64) int { return int(math.Floor((float64(at) - from) / r.scale)) }
	return document.Pointer{X: in(at.X, r.left), Y: in(at.Y, r.top), Scale: float64(call(user32, "GetDpiForWindow", of.id)) / 96}
}

// hangsAfter is how long an app has to draw its window.
const hangsAfter = 2 * time.Second

// patient takes pictures like take, but does not wait for ever: Windows has the app draw its
// window, and one that hangs doesn't. That one is not asked again before it has answered.
func patient(take func(aim) (*document.Picture, error)) func(aim) (*document.Picture, error) {
	type answer struct {
		pic *document.Picture
		err error
	}
	var owed chan answer
	var by aim
	return func(of aim) (*document.Picture, error) {
		select {
		case <-owed: // it came too late, and is old by now
			owed = nil
		default:
		}
		if owed == nil || !by.same(of) {
			got := make(chan answer, 1)
			owed, by = got, of
			go func() {
				runtime.LockOSThread() // that has what it draws with
				defer runtime.UnlockOSThread()
				p, err := take(of)
				got <- answer{p, err}
			}()
		}
		select {
		case a := <-owed:
			owed = nil
			return a.pic, a.err
		case <-time.After(hangsAfter):
			return nil, errHangs
		}
	}
}

func winTake(of aim) (*document.Picture, error) {
	if of.part {
		return winPart(of.at)
	}
	w := of.id
	if call(user32, "IsWindow", w) == 0 {
		return nil, errors.New("the window has gone")
	}
	if call(user32, "IsIconic", w) != 0 {
		return nil, errors.New("the window is minimised")
	}
	room := winBounds(w)
	if room.seen.Empty() || max(room.size.X, room.size.Y) > 1<<15 {
		return nil, errors.New("the window is empty")
	}
	if room.scale == 1 { // or it is one that Windows enlarges
		if p, err := winCapture(w, room.seen.Size()); err == nil {
			return p, nil
		}
	}
	return winPrint(of, room)
}

// winPrint has the app draw its window once more, and is what became of that. Windows knows no
// other way for a program that it enlarges, and none that nobody sees before Windows 11.
func winPrint(of aim, room winRoom) (*document.Picture, error) {
	wide, seen := room.size.X, room.seen
	return winDrawn(room.size, seen, func(ctx, _ uintptr, pix []byte) error {
		for start := time.Now(); ; {
			const whole = 2 // PW_RENDERFULLCONTENT: also what the graphics card draws
			drawn := false
			if asItsProgram(of.id, func() { drawn = call(user32, "PrintWindow", of.id, ctx, whole) != 0 }); !drawn {
				return errors.New(of.app + " doesn't let others see that window")
			}
			if call(gdi32, "GdiFlush"); !halfDrawn(pix, wide, seen) || time.Since(start) > hangsAfter/4 {
				return nil
			}
		}
	})
}

// winPart is what a screen shows at a place, without the small windows of this app.
func winPart(at image.Rectangle) (*document.Picture, error) {
	return winDrawn(at.Size(), image.Rectangle{Max: at.Size()}, func(ctx, screen uintptr, _ []byte) error {
		for winUnseen(); ; {
			const copied = 0x40cc0020 // SRCCOPY | CAPTUREBLT: also windows that one can see through
			if call(gdi32, "BitBlt", ctx, 0, 0, uintptr(at.Dx()), uintptr(at.Dy()), screen, uintptr(at.Min.X), uintptr(at.Min.Y), copied) == 0 {
				return errors.New("Windows doesn't let others see the screen now")
			}
			if call(gdi32, "GdiFlush"); !winUnseen() { // or one came up meanwhile
				return nil
			}
		}
	})
}

// winUnseen has Windows leave the small windows of this app out of what others see of a screen. It
// says whether one of them was not left out before.
func winUnseen() (new bool) {
	const exStyle, leftOut = ^uintptr(19), 0x11 // GWL_EXSTYLE is -20; WDA_EXCLUDEFROMCAPTURE
	const small = 0x80 | 0x8000000              // WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE
	eachWindow(func(w uintptr) bool {
		var pid, now uint32
		if call(user32, "GetWindowThreadProcessId", w, uintptr(unsafe.Pointer(&pid))); int(pid) != os.Getpid() ||
			call(user32, "IsWindowVisible", w) == 0 || call(user32, "GetWindowLongW", w, exStyle)&small != small {
			return true
		}
		if call(user32, "GetWindowDisplayAffinity", w, uintptr(unsafe.Pointer(&now))); now != leftOut && call(user32, "SetWindowDisplayAffinity", w, leftOut) != 0 {
			new = true
		}
		return true
	})
	if new { // the screen has them until it is drawn anew
		for range 2 {
			call(dwmapi, "DwmFlush")
		}
	}
	return new
}

// winDrawn is a part of what draw makes of a bitmap, whose pixels it has too.
func winDrawn(size image.Point, part image.Rectangle, draw func(ctx, screen uintptr, pix []byte) error) (*document.Picture, error) {
	screen := call(user32, "GetDC", 0)
	defer call(user32, "ReleaseDC", 0, screen)
	ctx := call(gdi32, "CreateCompatibleDC", screen)
	defer call(gdi32, "DeleteDC", ctx)
	head := bitmapHeader{Size: 40, Width: int32(size.X), Height: -int32(size.Y), Planes: 1, Bits: 32}
	var bits unsafe.Pointer
	bitmap := call(gdi32, "CreateDIBSection", ctx, uintptr(unsafe.Pointer(&head)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		return nil, errors.New("there is no room for the picture")
	}
	defer call(gdi32, "DeleteObject", bitmap)
	was := call(gdi32, "SelectObject", ctx, bitmap)
	defer call(gdi32, "SelectObject", ctx, was)
	pix := unsafe.Slice((*byte)(bits), size.X*size.Y*4)
	if err := draw(ctx, screen, pix); err != nil {
		return nil, err
	}
	out := make([]byte, 0, part.Dx()*part.Dy()*4)
	for y := part.Min.Y; y < part.Max.Y; y++ {
		out = append(out, pix[(y*size.X+part.Min.X)*4:(y*size.X+part.Max.X)*4]...)
	}
	straight(out, false)
	return document.NewPicture(part.Dx(), part.Dy(), out), nil
}

// halfDrawn says that a title bar of Windows 7 is in a picture, or a part of one. Windows begins
// with that when an app is to draw its window again. An app that has a title bar of its own, such
// as a browser, paints over it. Without a graphics card, that can come too late for the picture.
func halfDrawn(pix []byte, wide int, seen image.Rectangle) bool {
	for _, bar := range [][2][3]int{ // blue, green and red at its top and at its bottom
		{{0xd1, 0xb4, 0x99}, {0xea, 0xd1, 0xb9}},
		{{0xdb, 0xcd, 0xbf}, {0xf2, 0xe4, 0xd7}}, // of a window that is not in front
	} {
		top, height := bar[0], [3]int{bar[1][0] - bar[0][0], bar[1][1] - bar[0][1], bar[1][2] - bar[0][2]}
		for third := 2; third <= 4; third++ { // at half its width and beside it, as there can be a title
			x, rows, first := seen.Min.X+seen.Dx()*third/6, 0, 0
			for y := seen.Min.Y; y < min(seen.Min.Y+100, seen.Max.Y); y++ {
				at := pix[(y*wide+x)*4:]
				down := int(at[0]) - top[0]
				on := down >= -1 && down <= height[0]+1
				for i := 1; i < 3 && on; i++ {
					off := (int(at[i])-top[i])*height[0] - down*height[i]
					on = max(off, -off) <= 2*height[0]
				}
				switch {
				case !on:
					rows = 0
				case rows == 0:
					rows, first = 1, down
				default:
					if rows++; rows >= 5 && down-first >= 3 { // it gets lighter with every row
						return true
					}
				}
			}
		}
	}
	return false
}

// winDark swaps the theme of the apps, and tells every window. The taskbar has one of its own,
// which many people have the other way round.
func winDark(on bool) error {
	key, err := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	if err != nil {
		return err
	}
	light := uint32(1)
	if on {
		light = 0
	}
	const user, number = 0x80000001, 4 // HKEY_CURRENT_USER, REG_DWORD
	value, _ := syscall.UTF16PtrFromString("AppsUseLightTheme")
	if call(advapi32, "RegSetKeyValueW", user, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(value)), number, uintptr(unsafe.Pointer(&light)), 4) != 0 {
		return errors.New("Windows did not swap the theme")
	}
	what, _ := syscall.UTF16PtrFromString("ImmersiveColorSet")
	const all, changed, unlessHung = 0xffff, 0x1a, 2 // HWND_BROADCAST, WM_SETTINGCHANGE, SMTO_ABORTIFHUNG
	call(user32, "SendMessageTimeoutW", all, changed, 0, uintptr(unsafe.Pointer(what)), unlessHung, 500, 0)
	return nil
}
