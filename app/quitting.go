package main

import (
	"sync"
	"sync/atomic"
	"time"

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
	turn  int         // another one once all of it was given up
	again func()      // what waits for that,
	long  *time.Timer // and says so if it takes long
	told  int         // the turn of the toast that did
}

// silent is how long something is waited for without a word. It may never come, such as a
// picture of a window that hangs.
const silent = 3 * time.Second

// add counts one more. What it returns is for arrived.
func (c *coming) add() (turn int) {
	c.Lock()
	defer c.Unlock()
	c.n++
	return c.turn
}

// less takes back what add counted.
func (c *coming) less(turn int) {
	c.Lock()
	defer c.Unlock()
	if turn == c.turn {
		c.n--
	}
}

// waits says whether something is still to come into the file, which the end of the app would
// lose. It ends a recording, and does again on the UI thread once everything is there.
func (s *studio) waits(again func()) bool {
	s.noSteps()
	s.noAgain()
	c := &s.coming
	c.Lock()
	defer c.Unlock()
	if c.n == 0 {
		return false
	}
	wait := silent
	if c.again != nil { // it was asked for before
		c.long.Stop()
		wait = 0
	}
	c.again, c.long = again, time.AfterFunc(wait, func() { s.post(s.tellWaits) })
	if s.recording() {
		s.endRecording()
	}
	return true
}

func (s *studio) tellWaits() {
	c := &s.coming
	c.Lock()
	defer c.Unlock()
	if c.again != nil {
		s.toast.stay("Not done yet", "PAIR Studio quits once what you took is in the file.", "camera", "Don't Wait", s.goWithout)
		c.told = s.toast.turn
	}
}

// goWithout ends the waiting, and gives up what is still to come.
func (s *studio) goWithout() {
	c := &s.coming
	c.Lock()
	again := c.again
	c.n, c.again = 0, nil
	c.turn++
	c.Unlock()
	if again != nil {
		go func() {
			s.swapBack()
			s.post(again)
		}()
	}
}

// arrived is said on the UI thread of each thing that is in the file now, or came to nothing.
func (s *studio) arrived(turn int) {
	c := &s.coming
	c.Lock()
	if turn != c.turn { // it was given up, and has come after all
		c.Unlock()
		return
	}
	c.n--
	again, told := c.again, c.told
	if c.n > 0 || again == nil {
		c.Unlock()
		return
	}
	c.again = nil
	c.long.Stop()
	c.Unlock()
	if s.toast.turn == told {
		s.toast.close()
	}
	again()
}
