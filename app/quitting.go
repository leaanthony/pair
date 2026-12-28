package main

import (
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Quitting would lose what is not saved, so it asks first. Closing the window quits where
// there is no tray for the app to stay in.

// mayQuit is set once quitting loses nothing, or was chosen all the same. The system
// asks on a thread of its own.
var mayQuit atomic.Bool

// askToQuit says whether the app may quit now. If something would be lost, it asks, and
// quits when told to.
func (s *studio) askToQuit() bool {
	if s.recording() && !mayQuit.Load() { // it is asked again once that is in the file
		s.recorder.quit.Store(true)
		s.endRecording()
		return false
	}
	doc := s.current.Load()
	if mayQuit.Load() || doc == nil || !doc.Dirty() {
		return true
	}
	s.post(func() {
		s.guard(func() {
			mayQuit.Store(true)
			go s.app.Quit()
		})
	})
	s.front()
	return false
}

func (s *studio) askBeforeClosing() {
	s.window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		switch {
		case mayQuit.Load():
		case s.tray.icon != nil:
			e.Cancel()
			s.putAway()
		case s.askToQuit():
			go s.app.Quit()
		default:
			e.Cancel()
		}
	})
}
