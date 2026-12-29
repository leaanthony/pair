package main

import (
	"image"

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

// small opens such a window on the screen where something is, or on the first one.
func (s *studio) small(title string, content func() ui.Element, wide, high int, near image.Rectangle, at spot) (shut func()) {
	theme := s.family.Light
	if s.systemIs {
		theme = s.family.Dark
	}
	made := make(chan func(), 1)
	go func() { // not within a frame of another window
		x, y := 0, 0
		if screen := s.screenAt(near); screen != nil {
			x, y = at(screen.WorkArea, wide, high)
		}
		var u *ui.UI
		w := s.app.Window.NewFluidUIWindow(application.FluidUIWindowOptions{
			Title: title, Width: wide, Height: high, InitialPosition: application.WindowXY, X: x, Y: y,
			Frameless: true, DisableResize: true, AlwaysOnTop: true, ShowInactive: true,
			Mac: application.MacWindow{WindowClass: application.MacWindowClassPanel, CornerRadius: 16, WindowLevel: application.MacWindowLevelFloating,
				PanelPreferences: application.MacPanelPreferences{NonActivating: true, FloatingPanel: true, BecomesKeyOnlyIfNeeded: true},
				CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces | application.MacWindowCollectionBehaviorStationary |
					application.MacWindowCollectionBehaviorFullScreenAuxiliary},
			Windows: application.WindowsWindow{HiddenOnTaskbar: true, ExStyle: smallStyle},
			Content: window.Content(content, window.Theme(s.family), window.WithView(func(v *window.View) {
				u = v.UI
				u.SetSkin(s.family.Skin)
				v.ShowTheme(theme)
			})),
		})
		lift(w, title, image.Pt(x, y))
		deaf := passMouse(w, hand{&u})
		made <- func() { deaf(); w.Close() }
	}()
	return func() { go func() { (<-made)() }() }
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
