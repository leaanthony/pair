package main

import (
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Closing the window quits, and quitting would lose what is not saved. So both ask
// first.

// mayQuit is set once quitting loses nothing, or was chosen all the same. The system
// asks on a thread of its own.
var mayQuit atomic.Bool

// askToQuit says whether the app may quit now. If something would be lost, it asks, and
// quits when told to.
func (s *studio) askToQuit() bool {
	if mayQuit.Load() || s.view == nil {
		return true
	}
	doc := s.current.Load()
	if doc == nil || !doc.Dirty() {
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
		if !s.askToQuit() {
			e.Cancel()
		}
	})
}
