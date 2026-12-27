package main

import (
	"time"

	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// The modes are at the top of the window, over the middle of the stage, and the window
// moves by all that is beside them. The panels are below. On Windows and Linux they are
// in a bar, with the menu at its left and the window's own buttons at its right. A Mac
// has its menu at the top of the screen, and puts buttons of its own at the left. Nothing
// is drawn behind those.

const (
	edge    = 10.0 // around the bar and the panels
	corner  = 10.0 // how round they are
	inner   = 7.0  // and what is in the panels
	barEdge = 6.0  // around what is in the bar
	barKey  = 34.0 // a button in it
	barGap  = 2.0
	barHigh = barKey + 2*barEdge

	modesHigh = 36.0
	lights    = 26.0 // how far down the middle of a Mac's buttons is
	lightsEnd = 80.0 // and how far to the right they go
)

// drawn is whether the app draws the bar, and the window's buttons in it.
var drawn = !mac

// level is how far down the middle of the modes is. A Mac's buttons stay where the
// system puts them, so there the modes are level with those.
func level() float64 {
	if drawn {
		return edge + barHigh/2
	}
	return lights
}

// under is where the panels start.
func under() float64 {
	if drawn {
		return edge + barHigh + edge
	}
	return lights + modesHigh/2 + 14
}

func (s *studio) barView() ui.Element {
	return glassy("bar-back", ui.FlexRow(s.menuButton()).ID("bar").Align(ui.AlignCenter).Height(ui.Px(barHigh)).Padding(0, barEdge), corner, s.thicker(corner)).
		Absolute(ui.Px(edge), ui.Px(edge), ui.Length{}, ui.Px(edge))
}

// menuButton opens the menu of the app.
func (s *studio) menuButton() ui.Element {
	const id = "menu"
	var u *ui.UI
	there := false // the focus was on the button before, and not by a press of the pointer
	e := ui.NewDropdownMenu("Menu", ui.DropdownMenuProps{OnAction: s.picked}).ID(id).
		Width(ui.Px(barKey)).Height(ui.Px(barKey)).NoShrink().AccessibleName("Menu")
	act := e.Widget.OnEvent
	e.Widget.OnEvent = func(ev ui.Event) {
		if ev.Type == ui.OpenChange {
			if ev.Value == true {
				e.Widget.Options = s.menu()
			} else if !there {
				u.Blur() // as with pill
			}
		}
		act(ev)
	}
	e = e.WithBeforeLayout(func(host *ui.UI, w *ui.Widget) {
		if u = host; u.SelectOpen(id) {
			return
		}
		// With items there already, it opens at the first: that is for the keys.
		w.Options = nil
		if there = u.Focused() == id && u.Hovered() != id; there {
			w.Options = s.menu()
		}
	})
	return dress(e, id, 15, still("", "menu", bare))
}

// windowButtons are the window's own, where the system draws none. They are above any
// dialog and in reach: a window that waits for an answer can still be put away.
func (s *studio) windowButtons() ui.Element {
	button := func(does, name string, look func() face) ui.Element {
		return pill("window-"+does, barKey, barKey, look, func() { s.frame(does) }).AccessibleName(name)
	}
	e := ui.FlexRow(
		button("minimise", "Minimise", still("", "minus", bare)),
		button("maximise", "Maximise or restore", func() face {
			switch {
			case s.full:
				return face{icon: "minimize", kind: bare}
			case s.large:
				return face{icon: "copy", kind: bare}
			}
			return face{icon: "square", kind: bare}
		}),
		button("close", "Close", still("", "x", closing)),
	).ID("window-buttons").Gap(barGap).Justify(ui.JustifyEnd).Height(ui.Px(under())).Padding(edge+barEdge, edge+barEdge) // as wide as the window
	e.Widget.Guide = true
	return e
}

// frameDoes is what the buttons do.
func (s *studio) frameDoes(what string) {
	go func() { // the system answers on its own thread, which may be waiting for this one
		switch what {
		case "minimise":
			s.window.Minimise()
		case "maximise":
			if s.window.IsFullscreen() {
				s.window.UnFullscreen()
			} else {
				s.window.ToggleMaximise()
			}
		case "close":
			s.window.Close() // which asks first, if something would be lost
		}
	}()
}

// resized finds out how large the window is, soon after that has changed.
func (s *studio) resized() {
	if s.measuring.Swap(true) {
		return
	}
	time.AfterFunc(150*time.Millisecond, func() {
		s.measuring.Store(false)
		large, full := s.window.IsMaximised(), s.window.IsFullscreen()
		s.post(func() { s.large, s.full = large, full })
	})
}

// barRoom is the most width there is for the modes: they keep to the middle of the stage,
// and clear of what is at the sides.
func (s *studio) barRoom() float64 {
	at, window := s.stage.hand, s.stage.window
	mid := at.X + at.W/2
	left, right := lightsEnd, window.W-edge-barEdge
	if drawn {
		left, right = edge+barEdge+barKey, right-3*barKey-2*barGap
	}
	return min(at.W, 2*(mid-left), 2*(right-mid)) - 24
}
