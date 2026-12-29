package main

import (
	"cmp"
	_ "embed"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// The app stays at hand once its window is closed, for the sake of its hotkeys: in the menu
// bar of a Mac, and in the tray elsewhere. A Linux desktop can have none. There the app ends
// with its window.

//go:embed build/tray.png
var trayTemplate []byte

//go:embed build/tray-colour.png
var trayColour []byte

//go:embed build/tray-busy.png
var trayBusy []byte

// tray is the app's icon there, and the menu of that. It belongs to the UI thread, but for
// icon, which is there before the app runs or never.
type tray struct {
	s     *studio
	icon  *application.SystemTray
	shown []ui.SelectOption
	busy  bool                  // the icon says that something is being recorded
	next  atomic.Bool           // the window goes away once it has left the full screen
	was   atomic.Pointer[place] // of the window that went away
}

// place is where the window is. On Linux that is forgotten while it is away.
type place struct {
	x, y  int
	large bool // it fills the screen
}

// inTray is what starts the app without its window.
const inTray = "--tray"

// start puts the icon there. wait is how long the system may take to have a place for it.
func (t *tray) start(wait time.Duration) {
	if !hasTray(wait) {
		return
	}
	t.icon = t.s.app.SystemTray.New()
	t.icon.SetTooltip("PAIR Studio")
	if runtime.GOOS == "linux" { // it is the icon's name there. A Mac would show it as text
		t.icon.SetLabel("PAIR Studio")
	}
	t.show(false)
	if !mac {
		t.icon.OnClick(func() { t.s.front() })
	}
	t.shown = t.menu()
	t.icon.SetMenu(t.made(t.shown))
}

func (t *tray) show(busy bool) {
	switch t.busy = busy; {
	case busy:
		t.icon.SetIcon(trayBusy)
	case mac:
		t.icon.SetTemplateIcon(trayTemplate)
	default:
		t.icon.SetIcon(trayColour)
	}
}

// follow has the icon and its menu be as things are.
func (t *tray) follow() {
	if t.icon == nil {
		return
	}
	now, busy := t.menu(), t.s.recording()
	other, turned := !sameMenu(now, t.shown), busy != t.busy
	if !other && !turned {
		return
	}
	t.shown, t.busy = now, busy
	application.InvokeAsync(func() {
		if turned {
			t.show(busy)
		}
		if other {
			t.icon.SetMenu(t.made(now))
		}
	})
}

// menu is what the icon opens.
func (t *tray) menu() []ui.SelectOption {
	s := t.s
	line := ui.SelectOption{Kind: ui.MenuSeparator}
	all := []ui.SelectOption{s.captureItem("capture")}
	if s.recorder.doing.Load() == stepping {
		all = append(all, s.captureItem("steps"))
	}
	return append(all, line, s.item("home"), s.item("hotkeys"), s.item("agents"), s.loginItem(), line,
		s.named("update", s.updates.label()), s.named("quit", "Quit PAIR Studio"))
}

func (t *tray) made(items []ui.SelectOption) *application.Menu {
	m := application.NewMenu()
	for _, it := range items {
		if it.Kind == ui.MenuSeparator {
			m.AddSeparator()
			continue
		}
		var item *application.MenuItem
		if it.Kind == ui.MenuCheckbox {
			item = m.AddCheckbox(it.Label, it.Checked)
		} else {
			item = m.Add(it.Label)
		}
		if keys := t.s.commands[it.Value].keys; keys != "" && it.Value != "quit" {
			item.SetAccelerator(keys)
		}
		item.SetEnabled(!it.Disabled).OnClick(t.s.fromTray(it.Value))
	}
	return m
}

// menuGoes is how long the window in front may take to have the keyboard again after a menu.
const menuGoes = 300 * time.Millisecond

// fromTray does what an item of the menu is for. What there is to see of it is in the
// window, but for the pictures, which are of another one. Only the end of a recording does not
// wait for that one.
func (s *studio) fromTray(value string) func(*application.Context) {
	return func(*application.Context) {
		switch value {
		case "capture", "steps":
			wait := menuGoes
			if s.atOnce(value) || value == "steps" && s.recording() {
				wait = 0
			}
			handBack()
			time.AfterFunc(wait, s.everywhere(value))
			return
		case "quit":
			s.quit()
			return
		case "home", "hotkeys", "agents", "update":
			s.front()
		}
		s.post(func() { s.run(value) })
	}
}

// putAway closes the window, and leaves the app in the tray.
func (s *studio) putAway() {
	go func() { // the system waits for an answer about the window
		if s.tray.next.Store(false); mac && s.window.IsFullscreen() { // or its screen stays, and is black
			s.tray.next.Store(true)
			s.window.UnFullscreen()
			return
		}
		if runtime.GOOS == "linux" {
			x, y := s.window.Position()
			s.tray.was.Store(&place{x, y, s.window.IsMaximised()})
		}
		s.window.Hide()
		application.InvokeAsync(leaveDock)
		s.post(func() {
			s.keys.close()
			s.agents.open.Set(false)
			s.stayed()
			s.leaves()
		})
	}()
}

// leaves has the app take little memory, and do nothing that is only to be seen, for as long as
// the window is away.
func (s *studio) leaves() {
	s.unseen = true
	s.pictures.leave(2, 0) // what it showed last is there at once when it comes back
	go debug.FreeOSMemory()
}

// returns is called once the window is there again.
func (s *studio) returns() {
	if s.unseen {
		s.unseen = false
		s.packer.changed()
		s.shown(0)
	}
}

// stayed says so, the first time.
func (s *studio) stayed() {
	if s.kept.Stayed {
		return
	}
	s.kept.Stayed = true
	s.keep()
	where := "in the tray"
	if mac {
		where = "in the menu bar"
	}
	s.toast.show("PAIR Studio is "+where, cmp.Or(s.keys.told(), "Its hotkeys go on working."), "camera", "Quit", s.quit)
}

// comeBack shows the window, wherever it was put.
func (s *studio) comeBack() {
	s.queue.Lock()
	first := s.view == nil
	there := !first || s.queue.alone
	s.queue.asked = !there
	s.queue.Unlock()
	if !there { // it is about to come by itself, or goOn sees to it
		return
	}
	go func() { // the system may be waiting for an answer on its thread
		application.InvokeSync(enterDock)
		was := s.tray.was.Swap(nil)
		if first { // on Linux, where only a window that is there from the start is centred
			s.window.Center()
		} else if was != nil && !was.large {
			s.window.SetPosition(was.x, was.y)
		}
		s.fit() // before anybody sees it
		s.window.Show()
		if was != nil && was.large {
			s.window.Maximise()
		}
		s.window.UnMinimise()
		s.window.Focus()
		s.post(s.returns)
	}()
}

// login is whether the app starts when someone logs in, which it then does in the tray.
type login struct {
	on  bool
	set func(on bool) error // nil if that can't be
}

func (s *studio) loginItem() ui.SelectOption {
	it := s.item("login")
	it.Kind, it.Checked = ui.MenuCheckbox, s.login.on
	return it
}

func (s *studio) toggleLogin() {
	on := !s.login.on
	s.work("Asking the system", func() func() {
		err := s.login.set(on)
		return func() {
			if err != nil {
				s.tell(err)
				return
			}
			s.login.on = on
		}
	})
}

// followLogin finds out how that is. A copy that was built from the source would leave the
// system with one that is soon gone.
func (s *studio) followLogin(app *application.App) {
	if version == unreleased || s.tray.icon == nil || !canLogin {
		return
	}
	o := application.AutostartOptions{}
	if !mac {
		o.Arguments = []string{inTray}
	}
	go func() {
		on, err := app.Autostart.IsEnabled()
		if err != nil {
			return
		}
		s.post(func() {
			s.login = login{on: on, set: func(on bool) error {
				if on {
					return app.Autostart.EnableWithOptions(o)
				}
				return app.Autostart.Disable()
			}}
		})
	}()
}

// files are those named on a command line, whole. The folder that they start from is not
// always this copy's.
func files(args []string, dir string) []string {
	var out []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue // an option of the system's, or inTray
		}
		if !filepath.IsAbs(a) {
			a = filepath.Join(dir, a)
		}
		out = append(out, a)
	}
	return out
}
