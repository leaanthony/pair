// PAIR Studio makes and edits PAIR files: many screenshots, in light and dark, in one
// small lossless file.
package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"
)

func main() {
	debug.SetGCPercent(50) // pictures are large, and the app is in the tray all day
	var s *studio
	there := make(chan struct{}) // closed once s is, with its window
	kept := settingsPath()
	if p, ok := os.LookupEnv("PAIR_STUDIO_SETTINGS"); ok { // for tests: a file of their own, or none
		kept = p
	}
	app := application.New(application.Options{
		Name:             "PAIR Studio",
		Description:      "Makes and edits PAIR files",
		FileAssociations: []string{".pair"},
		PanicHandler: noteCrashes(kept, func() {
			if s != nil {
				s.swapBack() // or the whole desktop stays in the other theme
			}
		}),
		// A toast is a window too, and often the last one.
		Windows: application.WindowsOptions{DisableQuitOnLastWindowClosed: true, WndClass: windowClass},
		Linux:   application.LinuxOptions{DisableQuitOnLastWindowClosed: true},
		SingleInstance: onlyOne(func(paths []string) {
			<-there // two can be started at once, for two files
			if len(paths) > 0 {
				s.post(func() { s.take(paths) })
			}
			s.front()
		}),
		ShouldQuit: func() bool {
			if s != nil && !s.askToQuit() {
				return false
			}
			mayQuit.Store(true) // the window closes after this, and must not stay
			return true
		},
		OnShutdown: func() {
			if s != nil {
				s.finish()
			}
		},
	})
	s = newStudio(app, loadSettings(kept))
	s.ask, s.camera, s.glimpse = s.nativeAsker(), newCamera(app.Env.IsDarkMode, s.roomAt), newCamera(app.Env.IsDarkMode, s.roomAt)
	s.aside, s.front, s.toast.open, s.picker.open = application.InvokeAsync, s.comeBack, s.openToast, s.openPicker
	s.picker.openCover, s.picker.foot, s.picker.across, s.picker.outline = s.openCover, s.footAt, s.acrossAt, outline
	if can, change := hasHotkeys(); can {
		s.keys.fixed, s.keys.letGo = !change, untilUp()
		s.keys.bind = func(keys string, press func()) error { return app.GlobalShortcut.Register(keys, press) }
		s.keys.release = func(keys string) { _ = app.GlobalShortcut.Unregister(keys) }
	}
	s.commands = s.allCommands()
	hidden, wait := slices.Contains(os.Args[1:], inTray), time.Duration(0)
	if hidden { // the desktop may be starting as well
		wait = 10 * time.Second
	}
	s.tray.start(wait)
	if mac {
		s.bar = newMacBar(app, s)
		app.Menu.Set(s.bar.menu)
	}
	hidden = hidden && s.tray.icon != nil
	keepKeys(hidden)
	s.window = app.Window.NewFluidUIWindow(application.FluidUIWindowOptions{
		Title: "PAIR Studio", Width: 1320, Height: 840, MinWidth: leastWide, MinHeight: leastHigh, EnableFileDrop: true,
		Frameless: drawn, Hidden: hidden, ShowInactive: hidden && mac, // or Wails has the app come to the front as it starts
		Mac: application.MacWindow{TitleBar: application.MacTitleBarHiddenInsetUnified}, // which has its buttons where lights says
		Content: window.Content(s.content, window.Theme(s.family), window.WithView(func(v *window.View) {
			s.attach(v)
			if runtime.GOOS == "linux" { // where Wails says that a window is shown once a web page is there
				go s.fit()
			}
		})),
	})
	s.frame = s.frameDoes
	files := func(over bool) { s.post(func() { s.dragging = over }) }
	s.window.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		s.fit()
		listen(files)
	})
	if drawn {
		s.window.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) { s.resized() })
	}
	s.window.OnWindowEvent(events.Common.WindowFilesDropped, func(*application.WindowEvent) { files(false) })
	s.window.OnWindowEvent(events.Common.WindowUnFullscreen, func(*application.WindowEvent) {
		if s.tray.next.Load() {
			s.putAway()
		}
	})
	s.window.OnWindowEvent(events.Common.WindowLostFocus, func(*application.WindowEvent) { s.post(s.keys.leave) })
	quietly := false
	if s.tray.icon != nil {
		atLogin(func() {
			quietly = true
			s.window.Hide() // it has not been there yet
		})
	}
	s.askBeforeClosing()
	if err := s.updates.follow(app); err != nil {
		log.Print(err)
	}
	s.post(s.updates.start)
	s.followLogin(app)
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if hidden || quietly {
			application.InvokeAsync(leaveDock)
			s.post(s.leaves)
			s.goOn()
		}
		s.post(s.keys.start) // the system says no only once the app runs
		s.post(s.agents.start)
	})
	if mac { // it was opened again. A window that is there can be a small one
		app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) { s.front() })
	}
	app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) {
		dark := app.Env.IsDarkMode()
		s.post(func() { s.heed(dark) })
	})
	app.Event.OnApplicationEvent(events.Common.ApplicationOpenedWithFile, func(e *application.ApplicationEvent) {
		if path := e.Context().Filename(); path != "" {
			s.post(func() { s.take([]string{path}) })
			s.front()
		}
	})
	if paths := given(os.Args[1:]); len(paths) > 0 {
		app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			s.post(func() { s.take(paths) })
		})
	}
	close(there)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// given are the files named on the command line, whole, as the folder can change.
func given(args []string) []string {
	if runtime.GOOS != "darwin" && len(args) == 1 && filepath.Ext(args[0]) == ".pair" {
		return nil // Wails hands that over itself, as a file opened from the system
	}
	dir, _ := os.Getwd()
	return files(args, dir)
}

// windowClass is what Windows calls the kind of window that this app has.
const windowClass = "WailsWebviewWindow"

// onlyOne has a second start hand its files over to the first, whose hotkeys it would
// lack. A Mac sees to that itself. Tests, and copies built from the source, are apart.
func onlyOne(again func(paths []string)) *application.SingleInstanceOptions {
	if _, test := os.LookupEnv("PAIR_STUDIO_SETTINGS"); mac || test {
		return nil
	}
	id := "com.leaanthony.pair-studio"
	if version == unreleased {
		id += "-source"
	}
	return &application.SingleInstanceOptions{UniqueID: id, OnSecondInstanceLaunch: func(d application.SecondInstanceData) {
		if !slices.Contains(d.Args, inTray) { // or it is there already, as it should be
			again(files(d.Args[min(1, len(d.Args)):], d.WorkingDir))
		}
	}}
}

// The window can't be made smaller than this, where a screen has so much room.
const leastWide, leastHigh = 980, 640

// fit keeps the window on a screen too small for it. macOS sees to that itself.
func (s *studio) fit() {
	screen, err := s.window.GetScreen()
	if err != nil || screen == nil {
		return
	}
	if room := screen.WorkArea; room.Width < leastWide || room.Height < leastHigh { // it shows everything large
		s.window.SetMinSize(min(leastWide, room.Width), min(leastHigh, room.Height))
	}
	now, shade := s.window.Bounds(), shadeOf(s.window)
	now.X, now.Y = now.X+shade.X, now.Y+shade.Y
	if fits := within(now, screen.WorkArea); fits != now {
		fits.X, fits.Y = fits.X-shade.X, fits.Y-shade.Y
		s.window.SetBounds(fits)
	}
}

// within is a window that is as wide and as high as there is room for, and no more.
func within(b, room application.Rect) application.Rect {
	if b.Width >= room.Width {
		b.X, b.Width = room.X, room.Width
	}
	if b.Height >= room.Height {
		b.Y, b.Height = room.Y, room.Height
	}
	return b
}

// finish waits for the settings to be written, and leaves nothing half done.
func (s *studio) finish() {
	s.updates.stop()
	s.agents.stop()
	s.swapBack()
	done := make(chan struct{})
	s.keeping <- func() { close(done) }
	<-done
}
