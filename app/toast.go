package main

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"
)

// A toast is a small window in a corner of the screen. It says what a hotkey did, as the
// app's own window may be away, and never takes the keys from the app in front.

type toast struct {
	s                         *studio
	title, text, icon, button string
	press                     func()
	turn                      int
	held                      bool // the pointer is over it
	passing                   bool // it goes away by itself
	words                     *ui.Property[string]
	until                     time.Time // the words are not to change
	open                      func(content func() ui.Element, high int) (shut func())
	shut                      func()
}

// toastHigh is for a line of each and one more. With more to say, a toast is higher.
const toastWide, toastHigh = 392, 84

// high is how high the window has to be for what is said. It goes by the number of letters, as
// there is nothing to measure them with before the window is there.
func (c *toast) high() int {
	room := 280.0 // beside the sign and the cross
	if c.press != nil {
		room -= 40 + 9*float64(utf8.RuneCountInString(c.button))
	}
	lines := func(text string, letter float64) int {
		n, at := 1, 0.0
		for word := range strings.FieldsSeq(text) {
			wide := letter * float64(utf8.RuneCountInString(word))
			if at > 0 && at+wide > room {
				n, at = n+1, 0
			}
			n += int(wide / room) // a very long one goes on below
			at += wide + letter
		}
		return n
	}
	return max(toastHigh, 27+20*lines(c.title, 8.8)+18*lines(c.text, 7.3))
}

// show says something for as long as it takes to read. With a button, it also offers
// something to do about it.
func (c *toast) show(title, text, icon, button string, press func()) {
	stay := 3200*time.Millisecond + time.Duration(len(title)+len(text))*42*time.Millisecond
	if press != nil {
		stay += 3 * time.Second
	}
	c.stay(title, text, icon, button, press)
	c.passing = true
	c.closeAfter(stay, c.turn, 12)
}

// stay is show for something that goes on. It stays until something else is said.
func (c *toast) stay(title, text, icon, button string, press func()) {
	c.close()
	c.title, c.text, c.icon, c.button, c.press, c.held = title, text, icon, button, press, false
	c.words, c.passing, c.until = ui.NewProperty(text), false, time.Time{}
	if c.open != nil {
		c.shut = c.open(c.view, c.high())
	}
}

// say changes the text of one that stays, from any goroutine. It can be for a while, which
// leaves the time to read it.
func (c *toast) say(text string, while time.Duration) {
	c.s.post(func() {
		if now := time.Now(); c.words != nil && !c.passing && (while > 0 || now.After(c.until)) {
			c.until = now.Add(while)
			c.words.Set(text)
		}
	})
}

// closeAfter waits longer for a pointer that rests on it, but not for ever.
func (c *toast) closeAfter(stay time.Duration, turn, more int) {
	time.AfterFunc(stay, func() {
		c.s.post(func() {
			switch {
			case c.turn != turn:
			case c.held && more > 0:
				c.closeAfter(time.Second, turn, more-1)
			default:
				c.close()
			}
		})
	})
}

func (c *toast) close() {
	c.turn++
	if c.shut != nil {
		c.shut()
		c.shut = nil
	}
}

func (c *toast) view() ui.Element {
	sign := c.icon
	mark := ui.NewCustom(func(r *ui.Renderer, b ui.Rect) {
		n := darkness(r.Theme)
		ink := tint(n)
		if sign == "circle-alert" || sign == "triangle-alert" || sign == "eye-off" {
			ink = warning(n)
		}
		r.Fill(b, b.W/2, alpha(ink, .14))
		_ = r.DrawIcon(b.Inset(b.W/2-9), icon(sign), ui.IconOptions{Color: ink, StrokeWidth: 2.2})
	}).ID("toast-mark").Size(36, 36).NoShrink()
	back := ui.NewCustom(func(r *ui.Renderer, b ui.Rect) {
		r.Fill(b, 0, r.Theme.Popover)
		r.Border(b, 0, 1, veil(darkness(r.Theme), .1))
	}).ID("toast-back").Absolute(ui.Px(0), ui.Px(0), ui.Px(0), ui.Px(0))
	back.Widget.Inert = true
	back = stepped(back, func(u *ui.UI, _ float64) bool {
		c.held = u.Hovered() != ""
		return false
	})
	row := []ui.Element{back, mark, ui.FlexColumn(
		ui.Text(c.title).ID("toast-title").FontSize(14).Weight(680),
		ui.Text("").BindText(c.words).ID("toast-text").FontSize(12.5).Weight(480).Muted(),
	).ID("toast-words").Gap(3).Grow(1).Basis(ui.Px(0))}
	if press := c.press; press != nil {
		row = append(row, pill("toast-do", 0, 30, still(c.button, "", quiet), func() {
			c.close()
			press()
		}))
	}
	row = append(row, pill("toast-close", 0, 26, still("", "x", bare), c.close).AccessibleName("Close"))
	return ui.FlexRow(row...).ID("toast").Fill().Gap(12).Align(ui.AlignCenter).Padding(8, 10, 8, 16)
}

// openToast makes the window of a toast, in the corner where the system has its own.
func (s *studio) openToast(content func() ui.Element, high int) (shut func()) {
	theme := s.family.Light
	if s.systemIs {
		theme = s.family.Dark
	}
	made := make(chan *application.WebviewWindow, 1)
	go func() { // not within a frame of another window
		x, y := 0, 0
		if screen := s.app.Screen.GetPrimary(); screen != nil {
			const off = 14
			room := screen.WorkArea
			x, y = room.X+room.Width-toastWide-off, room.Y+off
			if !mac {
				y = room.Y + room.Height - high - off
			}
		}
		w := s.app.Window.NewFluidUIWindow(application.FluidUIWindowOptions{
			Title: "PAIR Studio", Width: toastWide, Height: high, InitialPosition: application.WindowXY, X: x, Y: y,
			Frameless: true, DisableResize: true, AlwaysOnTop: true, ShowInactive: true,
			Mac: application.MacWindow{WindowClass: application.MacWindowClassPanel, CornerRadius: 16, WindowLevel: application.MacWindowLevelFloating,
				PanelPreferences: application.MacPanelPreferences{NonActivating: true, FloatingPanel: true, BecomesKeyOnlyIfNeeded: true},
				CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces | application.MacWindowCollectionBehaviorStationary |
					application.MacWindowCollectionBehaviorFullScreenAuxiliary},
			Windows: application.WindowsWindow{HiddenOnTaskbar: true, ExStyle: toastStyle},
			Content: window.Content(content, window.Theme(s.family), window.WithView(func(v *window.View) {
				v.UI.SetSkin(s.family.Skin)
				v.ShowTheme(theme)
			})),
		})
		lift(w)
		made <- w
	}()
	return func() { go func() { (<-made).Close() }() }
}
