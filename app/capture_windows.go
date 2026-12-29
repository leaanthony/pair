package main

import (
	"errors"
	"fmt"
	"image"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/leaanthony/pair/app/internal/document"
)

var (
	combase = syscall.NewLazyDLL("combase.dll")
	d3d11   = syscall.NewLazyDLL("d3d11.dll")
	dxgi    = syscall.NewLazyDLL("dxgi.dll")
)

// object is one of Windows', by the table of what it can do.
type object struct{ can *[64]uintptr }

//go:uintptrescapes
func (o *object) do(n int, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.can[n], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return r
}

func (o *object) free() {
	if o != nil {
		o.do(2)
	}
}

// end is for what goes on until someone ends it.
func (o *object) end() {
	if o == nil {
		return
	}
	var c capture
	if ends := c.also(o, &closable); ends != nil {
		ends.do(6)
		ends.free()
	}
	o.free()
}

// What can be asked of an object, by the names in Windows' own documentation.
var (
	closable       = syscall.GUID{Data1: 0x30d5a829, Data2: 0x7fa4, Data3: 0x4026, Data4: [8]byte{0x83, 0xbb, 0xd7, 0x5b, 0xae, 0x4e, 0xa9, 0x9e}}
	asyncInfo      = syscall.GUID{Data1: 0x36, Data4: [8]byte{0xc0, 7: 0x46}}
	dxgiFactory1   = syscall.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	dxgiOutput6    = syscall.GUID{Data1: 0x068346e8, Data2: 0xaaec, Data3: 0x4b84, Data4: [8]byte{0xad, 0xd7, 0x13, 0x7f, 0x51, 0x3f, 0x77, 0xa1}}
	dxgiDevice     = syscall.GUID{Data1: 0x54ec77fa, Data2: 0x1377, Data3: 0x44e6, Data4: [8]byte{0x8c, 0x32, 0x88, 0xfd, 0x5f, 0x44, 0xc8, 0x4c}}
	direct3DDevice = syscall.GUID{Data1: 0xa37624ab, Data2: 0x8d5f, Data3: 0x4650, Data4: [8]byte{0x9d, 0x3e, 0x9e, 0xae, 0x3d, 0x9b, 0xc6, 0x70}}
	dxgiAccess     = syscall.GUID{Data1: 0xa9b3d012, Data2: 0x3df2, Data3: 0x4ee3, Data4: [8]byte{0xb8, 0xd1, 0x86, 0x95, 0xf4, 0x57, 0xd3, 0xc1}}
	texture2D      = syscall.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
	captureAccess  = syscall.GUID{Data1: 0x743ed370, Data2: 0x06ec, Data3: 0x5040, Data4: [8]byte{0xa5, 0x8a, 0x90, 0x1f, 0x0f, 0x75, 0x70, 0x95}}
	captureItems   = syscall.GUID{Data1: 0x3628e81b, Data2: 0x3cac, Data3: 0x4c60, Data4: [8]byte{0xb7, 0xf4, 0x23, 0xce, 0x0e, 0x0c, 0x33, 0x56}}
	captureItem    = syscall.GUID{Data1: 0x79c3f95b, Data2: 0x31f7, Data3: 0x4ec2, Data4: [8]byte{0xa4, 0x64, 0x63, 0x2e, 0xf5, 0xd3, 0x07, 0x60}}
	capturePools   = syscall.GUID{Data1: 0x589b103f, Data2: 0x6bbc, Data3: 0x5df5, Data4: [8]byte{0xa9, 0x91, 0x02, 0xe2, 0x8b, 0x3b, 0x66, 0xd5}}
	captureCursor  = syscall.GUID{Data1: 0x2c39ae40, Data2: 0x7d2e, Data3: 0x5044, Data4: [8]byte{0x80, 0x4e, 0x8b, 0x67, 0x99, 0xd4, 0xcf, 0x9e}}
	captureBorder  = syscall.GUID{Data1: 0xf2cdd966, Data2: 0x22ae, Data3: 0x5ea1, Data4: [8]byte{0x95, 0x96, 0x3a, 0x28, 0x93, 0x44, 0xc3, 0xbe}}
)

const (
	captureStays = 2 * time.Second
	captureRests = 10 * time.Second // so all of a clip is taken one way or the other
)

// captureWaits is how long a picture may take. Windows has a service for them that it starts when
// one is wanted, and that can hang for half a minute.
var captureWaits = 500 * time.Millisecond

var (
	errNoCapture = errors.New("Windows does not hand over pictures of that window")
	errFramed    = errors.New("Windows would draw a yellow frame around the window")
	errLate      = errors.New("Windows takes too long")
	errResized   = errors.New("the window has another size by now")
)

// capturing is the window of which Windows hands over pictures now.
var capturing captures

type captures struct {
	sync.Mutex
	now   *capture
	never bool      // Windows can't do it, or not without a frame
	not   uintptr   // a window that it doesn't work with, until nobody has asked for a while
	asked time.Time // for the last time
}

// winCapture is the latest picture of a window that has some size.
func winCapture(w uintptr, size image.Point) (p *document.Picture, err error) {
	c := &capturing
	c.Lock()
	defer c.Unlock()
	if time.Since(c.asked) > captureRests {
		c.not = 0
	}
	defer func() { c.asked = time.Now() }()
	if c.never || c.not == w {
		return nil, errNoCapture
	}
	late := make(chan struct{})
	defer time.AfterFunc(captureWaits, func() { close(late) }).Stop()
	for range 2 { // the second time with a new one: the graphics card may be another one now
		if was := c.now; was == nil || was.of != w || was.as != size {
			if was != nil && was.of == w { // Windows 10 goes on with the old size until the last one has ended
				was.leave()
				select {
				case <-was.over:
				case <-late:
				}
			} else {
				defer was.leave() // once the next one has begun, so that service goes on
			}
			c.now = &capture{of: w, as: size, asks: make(chan chan taken), stop: make(chan struct{}), over: make(chan struct{})}
			go c.now.run()
		}
		if p, err = c.now.ask(late); err == nil {
			return p, nil
		}
		if c.end(); err == errLate {
			break
		}
	}
	switch err {
	case errFramed:
		c.never = true
	case errResized: // the next picture will be asked for with that
	default:
		c.not = w
	}
	return nil, err
}

func (c *captures) end() {
	c.now.leave()
	c.now = nil
}

// capture has Windows hand over the pictures of one window as it puts them on the screen: with
// what is transparent, such as round corners, and without the app having to draw anything.
type capture struct {
	of   uintptr
	as   image.Point     // how large the window was when this began
	asks chan chan taken // for a picture
	stop chan struct{}   // closed when nobody wants another one
	over chan struct{}   // closed when this has ended
	err  error           // what went wrong first

	device, draws, direct, pool, session *object

	copy  *object // the latest picture, where it can be read
	fresh bool    // it has not been read yet
	last  *document.Picture
}

type taken struct {
	pic *document.Picture
	err error
}

func (c *capture) ask(late <-chan struct{}) (*document.Picture, error) {
	got := make(chan taken, 1)
	select {
	case c.asks <- got:
	case <-c.over:
		return nil, errNoCapture
	case <-late:
		return nil, errLate
	}
	select {
	case t := <-got:
		return t.pic, t.err
	case <-late:
		return nil, errLate
	}
}

// leave tells it to end, whatever it is doing.
func (c *capture) leave() {
	if c != nil {
		close(c.stop)
	}
}

// run goes on for a moment after the last picture that was asked for, as there mostly is another.
// Meanwhile it takes them as they come. Windows waits with the next one until it has got one
// back, and doesn't make up for those left out, so the last change of all could be missing.
func (c *capture) run() {
	defer close(c.over)
	defer c.end()
	c.begin()
	tick := time.NewTicker(4 * time.Millisecond)
	defer tick.Stop()
	for asked := time.Now(); time.Since(asked) < captureStays; {
		select {
		case <-c.stop:
			return
		case <-tick.C:
			c.next()
		case got := <-c.asks:
			p, err := c.picture()
			got <- taken{p, err}
			asked = time.Now()
		}
	}
}

// mayCapture asks whether that goes without a yellow frame around the window. Windows 10 always
// draws one, and in Windows 11 it is a setting, "Screenshot borders".
var mayCapture = sync.OnceValue(func() bool {
	var c capture
	var keeps uintptr
	call(combase, "CoIncrementMTAUsage", uintptr(unsafe.Pointer(&keeps))) // so a goroutine can go on with it on another thread
	access := c.factory("Windows.Graphics.Capture.GraphicsCaptureAccess", &captureAccess)
	defer access.free()
	var answer *object
	const borderless = 0
	c.do(access, 6, borderless, uintptr(unsafe.Pointer(&answer)))
	defer answer.free()
	info := c.also(answer, &asyncInfo)
	defer info.free()
	const waiting, allowed = 0, 4
	state, is := int32(waiting), int32(0)
	for start := time.Now(); c.err == nil && state == waiting && time.Since(start) < time.Second; time.Sleep(time.Millisecond) {
		c.do(info, 7, uintptr(unsafe.Pointer(&state)))
	}
	c.do(answer, 8, uintptr(unsafe.Pointer(&is)))
	return c.err == nil && is == allowed
})

// glares says that a window is on a screen that shows more than the usual brightness, HDR. The
// colours that Windows hands over are not those of the app then.
func glares(w uintptr) bool {
	const nearest = 2 // MONITOR_DEFAULTTONEAREST
	on := call(user32, "MonitorFromWindow", w, nearest)
	var cards *object
	call(dxgi, "CreateDXGIFactory1", uintptr(unsafe.Pointer(&dxgiFactory1)), uintptr(unsafe.Pointer(&cards)))
	defer cards.free()
	for i := uintptr(0); cards != nil; i++ {
		var card *object
		if cards.do(12, i, uintptr(unsafe.Pointer(&card))); card == nil {
			break
		}
		defer card.free()
		for j := uintptr(0); ; j++ {
			var screen *object
			if card.do(7, j, uintptr(unsafe.Pointer(&screen))); screen == nil {
				break
			}
			defer screen.free()
			var is struct {
				Name             [32]uint16
				At               winRect
				Attached, Turned int32
				Monitor          uintptr
				Bits, Colours    uint32
				_                [11]float32
			}
			var c capture
			more := c.also(screen, &dxgiOutput6)
			defer more.free()
			const hdr = 12 // DXGI_COLOR_SPACE_RGB_FULL_G2084_NONE_P2020
			if c.do(more, 27, uintptr(unsafe.Pointer(&is))); is.Monitor == on {
				return is.Colours == hdr
			}
		}
	}
	return false
}

// do has an object do something, unless something before that went wrong.
//
//go:uintptrescapes
func (c *capture) do(o *object, n int, args ...uintptr) {
	if c.err == nil && o == nil {
		c.err = errNoCapture
	}
	if c.err != nil {
		return
	}
	if r := uint32(o.do(n, args...)); int32(r) < 0 {
		c.err = fmt.Errorf("%w (%d: %#x)", errNoCapture, n, r)
	}
}

// also is the same object as something else that it can be.
func (c *capture) also(o *object, what *syscall.GUID) (is *object) {
	c.do(o, 0, uintptr(unsafe.Pointer(what)), uintptr(unsafe.Pointer(&is)))
	return is
}

func (c *capture) factory(class string, what *syscall.GUID) (f *object) {
	name, _ := syscall.UTF16FromString(class)
	var s uintptr
	call(combase, "WindowsCreateString", uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)-1), uintptr(unsafe.Pointer(&s)))
	defer call(combase, "WindowsDeleteString", s)
	if r := uint32(call(combase, "RoGetActivationFactory", s, uintptr(unsafe.Pointer(what)), uintptr(unsafe.Pointer(&f)))); c.err == nil && int32(r) < 0 {
		c.err = fmt.Errorf("%w (%s: %#x)", errNoCapture, class, r)
	}
	return f
}

const pixels32 = 87 // DXGI_FORMAT_B8G8R8A8_UNORM

// word is a size as Windows takes it, in one register.
func word(p image.Point) uintptr { return uintptr(uint32(p.X)) | uintptr(uint32(p.Y))<<32 }

func (c *capture) begin() {
	if !mayCapture() {
		c.err = errFramed
	} else if glares(c.of) {
		c.err = errNoCapture
	}
	if c.err != nil {
		return
	}
	const card, software, forSystem, version = 1, 5, 0x20, 7 // D3D_DRIVER_TYPE_HARDWARE and _WARP, D3D11_CREATE_DEVICE_BGRA_SUPPORT
	for _, by := range []uintptr{card, software} {
		if int32(call(d3d11, "D3D11CreateDevice", 0, by, 0, forSystem, 0, 0, version, uintptr(unsafe.Pointer(&c.device)), 0, uintptr(unsafe.Pointer(&c.draws)))) >= 0 {
			break
		}
	}
	its := c.also(c.device, &dxgiDevice)
	defer its.free()
	if c.err != nil {
		return
	}
	var device *object
	call(d3d11, "CreateDirect3D11DeviceFromDXGIDevice", uintptr(unsafe.Pointer(its)), uintptr(unsafe.Pointer(&device)))
	defer device.free()
	c.direct = c.also(device, &direct3DDevice)

	items := c.factory("Windows.Graphics.Capture.GraphicsCaptureItem", &captureItems)
	defer items.free()
	pools := c.factory("Windows.Graphics.Capture.Direct3D11CaptureFramePool", &capturePools)
	defer pools.free()
	var item *object
	c.do(items, 3, c.of, uintptr(unsafe.Pointer(&captureItem)), uintptr(unsafe.Pointer(&item)))
	defer item.free()
	var size struct{ W, H int32 }
	c.do(item, 7, uintptr(unsafe.Pointer(&size)))
	c.fits(size.W, size.H)
	const atOnce = 2 // how many pictures Windows makes before it wants the first one back
	c.do(pools, 6, uintptr(unsafe.Pointer(c.direct)), pixels32, atOnce, word(c.as), uintptr(unsafe.Pointer(&c.pool)))
	c.do(c.pool, 10, uintptr(unsafe.Pointer(item)), uintptr(unsafe.Pointer(&c.session)))

	const no = 0
	cursor, border := c.also(c.session, &captureCursor), c.also(c.session, &captureBorder)
	defer cursor.free()
	defer border.free()
	c.do(cursor, 7, no)
	c.do(border, 7, no)
	c.do(c.session, 6)
}

func (c *capture) end() {
	c.session.end()
	c.pool.end()
	for _, o := range []*object{c.copy, c.direct, c.draws, c.device} {
		o.free()
	}
}

// fits makes sure that the pictures are of the size that is asked for.
func (c *capture) fits(w, h int32) {
	if c.err == nil && c.as != image.Pt(int(w), int(h)) {
		c.err = errResized
	}
}

// next keeps the latest picture that there is.
func (c *capture) next() {
	for c.err == nil {
		var frame *object
		if c.do(c.pool, 7, uintptr(unsafe.Pointer(&frame))); frame == nil {
			return
		}
		c.keep(frame)
		frame.end()
	}
}

func (c *capture) keep(frame *object) {
	var size struct{ W, H int32 }
	c.do(frame, 8, uintptr(unsafe.Pointer(&size)))
	c.fits(size.W, size.H)
	var surface, texture *object
	c.do(frame, 6, uintptr(unsafe.Pointer(&surface)))
	defer surface.free()
	access := c.also(surface, &dxgiAccess)
	defer access.free()
	c.do(access, 3, uintptr(unsafe.Pointer(&texture2D)), uintptr(unsafe.Pointer(&texture)))
	defer texture.free()
	if c.copy == nil {
		const staging, reads = 3, 0x20000 // D3D11_USAGE_STAGING, D3D11_CPU_ACCESS_READ
		is := struct{ W, H, Mips, Array, Format, Samples, Quality, Usage, Bind, Access, Misc uint32 }{
			W: uint32(c.as.X), H: uint32(c.as.Y), Mips: 1, Array: 1, Format: pixels32, Samples: 1, Usage: staging, Access: reads,
		}
		c.do(c.device, 5, uintptr(unsafe.Pointer(&is)), 0, uintptr(unsafe.Pointer(&c.copy)))
	}
	if c.err == nil {
		c.draws.do(47, uintptr(unsafe.Pointer(c.copy)), uintptr(unsafe.Pointer(texture)))
		c.fresh = true
	}
}

// picture is the window as it is now. If there is nothing new, that is the picture from before.
func (c *capture) picture() (*document.Picture, error) {
	start := time.Now()
	for c.next(); c.err == nil && !c.fresh && c.last == nil; c.next() {
		if time.Since(start) > time.Second {
			c.err = errNoCapture
		}
		time.Sleep(time.Millisecond)
	}
	if c.err != nil || !c.fresh {
		return c.last, c.err
	}
	var at struct {
		Pixels     *byte
		Row, Depth uint32
	}
	const reads = 1 // D3D11_MAP_READ
	if c.do(c.draws, 14, uintptr(unsafe.Pointer(c.copy)), 0, reads, 0, uintptr(unsafe.Pointer(&at))); c.err != nil {
		return nil, c.err
	}
	wide, high := c.as.X, c.as.Y
	out, row := make([]byte, wide*high*4), wide*4
	from := unsafe.Slice(at.Pixels, int(at.Row)*high)
	for y := range high {
		copy(out[y*row:(y+1)*row], from[y*int(at.Row):])
	}
	c.draws.do(15, uintptr(unsafe.Pointer(c.copy)), 0)
	straight(out, true)
	c.last, c.fresh = document.NewPicture(wide, high, out), false
	return c.last, nil
}
