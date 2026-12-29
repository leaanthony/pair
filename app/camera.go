package main

import (
	"image"

	"github.com/leaanthony/pair/app/internal/document"
)

// aim is a window to take a picture of.
type aim struct {
	id  uintptr         // the system's
	app string          // what the app that it is of is called
	at  image.Rectangle // where it is on the screens, as the system counts there
}

// camera takes pictures of windows. Each system has its own, and tests have one that is
// made up. Its functions may be called on any goroutine.
type camera struct {
	allowed func() bool                          // the system lets this app see the windows of others
	ask     func()                               // has the system ask for that
	front   func() (aim, error)                  // the window in front that is not this app's
	take    func(aim) (*document.Picture, error) // the window alone, as it is now
	pointer func(aim) document.Pointer           // where that is in the picture just taken of a window, nil if nobody knows
	chosen  bool                                 // the person chooses the window, each time that one is taken
	dark    func() bool                          // the system's theme
	setDark func(bool) error                     // nil if only the person can swap it
}

// straight turns pixels as screens have them, blue first and with their alpha multiplied
// in, into those of a picture. Those without alpha get to be opaque.
func straight(p []byte, alpha bool) {
	if !alpha {
		for i := 0; i+3 < len(p); i += 4 {
			p[i], p[i+2], p[i+3] = p[i+2], p[i], 255
		}
		return
	}
	for i := 0; i+3 < len(p); i += 4 {
		switch a := uint32(p[i+3]); a {
		case 255:
			p[i], p[i+2] = p[i+2], p[i]
		case 0:
			p[i], p[i+1], p[i+2] = 0, 0, 0
		default:
			whole := func(v byte) byte { return byte(min(255, (uint32(v)*255+a/2)/a)) }
			p[i], p[i+1], p[i+2] = whole(p[i+2]), whole(p[i+1]), whole(p[i])
		}
	}
}
