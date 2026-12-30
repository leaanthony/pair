package main

import (
	"errors"
	"image"
	"slices"
	"strings"
	"unicode"

	"github.com/leaanthony/pair/app/internal/document"
)

// aim is what to take a picture of. The zero value stands for the window that is in front once it
// comes to that.
type aim struct {
	id    uintptr         // a window, as the system has it,
	part  bool            // or else whatever a screen shows at that place,
	mixed bool            // with more to see in that than one window
	app   string          // what the app that it is of is called
	at    image.Rectangle // where it is on the screens, as the system counts there
}

// none says that it is not known yet what to take.
func (a aim) none() bool { return a.id == 0 && !a.part }

// same says that two are the same thing. A window may be at another place by now.
func (a aim) same(b aim) bool {
	if a.part || b.part {
		return a.part == b.part && a.at == b.at
	}
	return a.id == b.id
}

// camera takes pictures of windows, and of what a screen shows. Each system has its own, and tests
// have one that is made up. Its functions may be called on any goroutine.
type camera struct {
	allowed func() bool                                      // the system lets this app see the windows of others
	ask     func()                                           // has the system ask for that
	front   func(app string) (aim, error)                    // the window in front that is not this app's. With a name it is of that app, whatever is in front of it
	take    func(aim) (*document.Picture, error)             // the window alone, as it is now, or the part of a screen
	pointer func(aim) document.Pointer                       // where that is in the picture just taken, nil if nobody knows
	room    func(near image.Rectangle) image.Rectangle       // all of the screen that something is on, nil if no part of one can be taken
	asSeen  func(image.Rectangle) (*document.Picture, error) // a part of a screen with the small windows of this app, where take has to wait until there are none. nil if it leaves them out
	chosen  bool                                             // the person chooses the window, each time that one is taken
	dark    func() bool                                      // the system's theme
	setDark func(bool) error                                 // nil if only the person can swap it
}

// still is what a screen shows just now. The small windows of this app can be in it.
func (c *camera) still(at image.Rectangle) (*document.Picture, error) {
	if c.asSeen != nil {
		return c.asSeen(at)
	}
	return c.take(aim{part: true, at: at})
}

// called says whether an app is meant by a name. One of the two can have more words: Google Chrome
// is chrome on Windows and Google-chrome on Linux. Without a name any app is.
func called(app, name string) bool {
	words := func(s string) string {
		return " " + strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ") + " "
	}
	return name == "" || strings.Contains(words(app), words(name)) || strings.Contains(words(name), words(app))
}

// noWindow is what there is to say if there is none. If it was to be one of an app, that says which
// others have some, as each system has names of its own for them.
func noWindow(app string, others ...string) error {
	if app == "" {
		return errors.New("there is no window to take a picture of")
	}
	why := "there is no window of " + document.Quoted(app) + " on the screen"
	if slices.Sort(others); len(others) > 0 {
		why += ", but of " + strings.Join(slices.Compact(others), ", ")
	}
	return errors.New(why)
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
