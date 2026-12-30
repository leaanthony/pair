package main

import (
	"fmt"
	"image"
	"math"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"
)

// Small windows float above all others, and never take the keys from the app in front: the
// toasts, and the capture bar.

// spot says where a small window goes in the part of a screen that is free for windows.
type spot func(room application.Rect, wide, high int) (x, y int)

// atCorner is where the system has its own messages.
func atCorner(room application.Rect, wide, high int) (x, y int) {
	const off = 14
	x, y = room.X+room.Width-wide-off, room.Y+off
	if !mac {
		y = room.Y + room.Height - high - off
	}
	return x, y
}

// atFoot is near the lower edge, in the middle.
func atFoot(room application.Rect, wide, high int) (x, y int) {
	return room.X + max(0, (room.Width-wide)/2), room.Y + room.Height - high - 32
}

// floating is such a window, before it is made. The place is in the units of Wails.
type floating struct {
	title   string
	content func() ui.Element
	at      application.Rect
	covers  *application.Screen // all of this one, nil if it is a small one
	round   float64             // its corners, on a Mac. The others have their own way with them,
	bare    bool                // unless it is one without any frame or shadow of theirs
	view    func(*window.View)  // sees to its theme, on the UI thread
}

// wears is the theme for a window that is dark, or not.
func (s *studio) wears(night bool) ui.Theme {
	if night {
		return s.family.Dark
	}
	return s.family.Light
}

// small opens one on the screen where something is, or on the first one.
func (s *studio) small(title string, content func() ui.Element, wide, high int, near image.Rectangle, at spot) (shut func()) {
	theme := s.wears(s.systemIs)
	return s.float(func() floating {
		p := s.placed(title, content, wide, high, near, at)
		p.round, p.view = 16, func(v *window.View) { v.ShowTheme(theme) }
		return p
	})
}

// placed is one that goes on the screen where something is.
func (s *studio) placed(title string, content func() ui.Element, wide, high int, near image.Rectangle, at spot) floating {
	p := floating{title: title, content: content, at: application.Rect{Width: wide, Height: high}}
	if screen := s.screenAt(near); screen != nil {
		p.at.X, p.at.Y = at(screen.WorkArea, wide, high)
	}
	return p
}

// openCover opens one that covers the whole screen where something is. content hears where in it
// the capture bar goes.
func (s *studio) openCover(content func(bar ui.Rect) ui.Element, wide, high int, near image.Rectangle) (shut func()) {
	view := s.sees(s.picker.behind)
	return s.float(func() floating {
		p := floating{title: "PAIR Studio", covers: s.screenAt(near), bare: true, view: view}
		if p.covers == nil { // and nobody can have asked for this
			return p
		}
		p.at = p.covers.Bounds
		x, y := atFoot(p.covers.WorkArea, wide, high)
		p.content = func() ui.Element {
			return content(ui.Rect{X: float64(x - p.at.X), Y: float64(y - p.at.Y), W: float64(wide), H: float64(high)})
		}
		return p
	})
}

// floats counts them, as each needs a name of its own.
var floats atomic.Int32

func (s *studio) float(what func() floating) (shut func()) {
	made := make(chan func(), 1)
	var gone atomic.Bool
	go func() { // not within a frame of another window
		p := what()
		if p.content == nil || gone.Load() { // where all is slow, it can be over before it is there
			made <- func() {}
			return
		}
		onMac := application.MacWindow{WindowClass: application.MacWindowClassPanel, CornerRadius: p.round, WindowLevel: application.MacWindowLevelFloating,
			PanelPreferences: application.MacPanelPreferences{NonActivating: true, FloatingPanel: true, BecomesKeyOnlyIfNeeded: true},
			CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces | application.MacWindowCollectionBehaviorStationary |
				application.MacWindowCollectionBehaviorFullScreenAuxiliary}
		if p.covers != nil { // also the menu bar and the Dock
			onMac.CornerType, onMac.CornerRadius, onMac.WindowLevel = application.MacWindowCornerTypeSquare, 0, application.MacWindowLevelPopUpMenu
		}
		name := fmt.Sprint("small-", floats.Add(1))
		var u *ui.UI
		w := s.app.Window.NewFluidUIWindow(application.FluidUIWindowOptions{
			Name: name, Title: p.title, Width: p.at.Width, Height: p.at.Height, InitialPosition: application.WindowXY, X: p.at.X, Y: p.at.Y,
			Frameless: true, DisableResize: p.covers == nil, AlwaysOnTop: true, ShowInactive: true,
			Mac: onMac, Windows: application.WindowsWindow{HiddenOnTaskbar: true, ExStyle: smallStyle, DisableFramelessWindowDecorations: p.bare},
			Content: window.Content(p.content, window.Theme(s.family), window.WithView(func(v *window.View) {
				if w, ok := s.app.Window.GetByName(name); ok && p.covers != nil {
					spread(w.(*application.WebviewWindow), p.covers)
				}
				u = v.UI
				u.SetSkin(s.family.Skin)
				p.view(v)
			})),
		})
		lift(w, p)
		deaf := passMouse(w, hand{&u})
		made <- func() { deaf(); w.Close() }
	}()
	return func() {
		gone.Store(true)
		go func() { (<-made)() }()
	}
}

// onceDrawn calls something when an element has been drawn for the first time. What is posted comes
// between two frames, and before the first one if the element was laid out before that.
func onceDrawn(e ui.Element, there func()) ui.Element {
	asked := false
	return e.WithBeforeLayout(func(u *ui.UI, _ *ui.Widget) {
		if !asked {
			asked = true
			u.Post(func() { u.Post(there) })
		}
	})
}

// hand is the mouse over a small window, in points from its corner. FluidUI hears it only in the
// window that has the keys, and a small one never has them: the app in front would look as if
// nobody used it, in its picture. On Linux what is in a window is there only once it is drawn.
type hand struct{ ui **ui.UI }

func (h hand) post(fn func(u *ui.UI)) {
	if u := *h.ui; u != nil {
		u.Post(func() { fn(u) })
	}
}

func (h hand) moves(x, y float64) { h.post(func(u *ui.UI) { u.PointerMove(x, y) }) }
func (h hand) leaves()            { h.moves(-1, -1) }
func (h hand) presses(x, y float64) {
	h.post(func(u *ui.UI) { u.PointerMove(x, y); u.PointerDown(x, y) })
}
func (h hand) lifts(x, y float64) { h.post(func(u *ui.UI) { u.PointerMove(x, y); u.PointerUp(x, y) }) }

// footAt is where the bar goes on the screen that something is on, as the system counts there.
func (s *studio) footAt(near image.Rectangle, wide, high int) image.Rectangle {
	screen := s.screenAt(near)
	if screen == nil {
		return image.Rectangle{}
	}
	x, y := atFoot(screen.WorkArea, wide, high)
	at := application.Rect{X: x, Y: y, Width: wide, Height: high}
	if !mac {
		at = s.app.Screen.DipToPhysicalRect(at)
	}
	return image.Rect(at.X, at.Y, at.X+at.Width, at.Y+at.Height)
}

// acrossAt is how wide the screen is that something is on, in the units of Wails.
func (s *studio) acrossAt(near image.Rectangle) int {
	screen := s.screenAt(near)
	if screen == nil {
		return math.MaxInt
	}
	return screen.WorkArea.Width
}

// roomAt is where the screen is that something is on, all of it.
func (s *studio) roomAt(near image.Rectangle) image.Rectangle {
	screen := s.screenAt(near)
	if screen == nil {
		return image.Rectangle{}
	}
	at := screen.PhysicalBounds
	if mac {
		at = screen.Bounds
	}
	return image.Rect(at.X, at.Y, at.X+at.Width, at.Y+at.Height)
}

// screenAt is the screen that something is on, as the system counts there: a Mac in points, and
// the others in pixels.
func (s *studio) screenAt(at image.Rectangle) *application.Screen {
	r := application.Rect{X: at.Min.X, Y: at.Min.Y, Width: at.Dx(), Height: at.Dy()}
	switch {
	case at.Empty():
		return s.app.Screen.GetPrimary()
	case mac:
		return s.app.Screen.ScreenNearestDipRect(r)
	}
	return s.app.Screen.ScreenNearestPhysicalRect(r)
}
