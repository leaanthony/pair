package main

import (
	"sync"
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
	if mayQuit.Load() {
		return true
	}
	if s.waits(s.quit) { // and is asked again
		return false
	}
	doc := s.current.Load()
	if doc == nil || !doc.Dirty() {
		return true
	}
	s.post(func() {
		s.guard(func() {
			if s.waits(s.quit) {
				return
			}
			mayQuit.Store(true)
			s.quit()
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
			s.quit()
		default:
			e.Cancel()
		}
	})
}

// coming counts what is being taken and recorded, until it is in the file.
type coming struct {
	sync.Mutex
	n     int
	again func() // what waits for that
}

func (c *coming) add() {
	c.Lock()
	defer c.Unlock()
	c.n++
}

// waits says whether something is still to come into the file, which the end of the app would
// lose. It ends a recording, and does again on the UI thread once everything is there.
func (s *studio) waits(again func()) bool {
	c := &s.coming
	c.Lock()
	defer c.Unlock()
	if c.n == 0 {
		return false
	}
	c.again = again
	if s.recording() {
		s.endRecording()
	}
	return true
}

// arrived is said on the UI thread of each thing that is in the file now, or came to nothing.
func (s *studio) arrived() {
	c := &s.coming
	c.Lock()
	c.n--
	again := c.again
	if c.n > 0 {
		again = nil
	} else {
		c.again = nil
	}
	c.Unlock()
	if again != nil {
		again()
	}
}
