// PAIR Studio makes and edits PAIR files: many screenshots, in light and dark, in one
// small lossless file.
package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"
)

func main() {
	var s *studio
	app := application.New(application.Options{
		Name:             "PAIR Studio",
		Description:      "Makes and edits PAIR files",
		FileAssociations: []string{".pair"},
		Mac:              application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		ShouldQuit:       func() bool { return s == nil || s.askToQuit() },
		OnShutdown: func() {
			if s != nil {
				s.finish()
			}
		},
	})
	kept := settingsPath()
	if p, ok := os.LookupEnv("PAIR_STUDIO_SETTINGS"); ok { // for tests: a file of their own, or none
		kept = p
	}
	s = newStudio(app, loadSettings(kept))
	s.ask = s.nativeAsker()
	if mac {
		s.bar = newMacBar(app, s)
		app.Menu.Set(s.bar.menu)
	}
	s.window = app.Window.NewFluidUIWindow(application.FluidUIWindowOptions{
		Title: "PAIR Studio", Width: 1320, Height: 840, MinWidth: 980, MinHeight: 640, EnableFileDrop: true,
		Frameless: drawn,
		Mac:       application.MacWindow{TitleBar: application.MacTitleBarHiddenInsetUnified}, // which has its buttons where lights says
		Content:   window.Content(s.content, window.Theme(s.family), window.WithView(s.attach)),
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
	s.front = func() {
		s.early.Lock()
		there := s.view != nil
		s.early.Unlock()
		if there {
			go func() { // the system may be waiting for an answer on its thread
				s.window.UnMinimise()
				s.window.Focus()
			}()
		}
	}
	s.askBeforeClosing()
	if err := s.updates.follow(app); err != nil {
		log.Print(err)
	}
	s.post(s.updates.start)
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
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// given are the files named on the command line, whole, as the folder can change.
func given(args []string) []string {
	if runtime.GOOS != "darwin" && len(args) == 1 && filepath.Ext(args[0]) == ".pair" {
		return nil // Wails hands that over itself, as a file opened from the system
	}
	var out []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue // an option of the system's
		}
		if full, err := filepath.Abs(a); err == nil {
			out = append(out, full)
		}
	}
	return out
}

// fit keeps the window on a screen too small for it. macOS sees to that itself.
func (s *studio) fit() {
	screen, err := s.window.GetScreen()
	if err != nil || screen == nil {
		return
	}
	if now := s.window.Bounds(); within(now, screen.WorkArea) != now {
		s.window.SetBounds(within(now, screen.WorkArea))
	}
}

// within is a window as large as there is room for, in the middle if it had to shrink.
func within(b, room application.Rect) application.Rect {
	w, h := min(b.Width, room.Width), min(b.Height, room.Height)
	if w == b.Width && h == b.Height {
		return b
	}
	return application.Rect{X: room.X + (room.Width-w)/2, Y: room.Y + (room.Height-h)/2, Width: w, Height: h}
}

// finish waits for the settings to be written, and leaves nothing half done.
func (s *studio) finish() {
	s.updates.stop()
	done := make(chan struct{})
	s.keeping <- func() { close(done) }
	<-done
}
