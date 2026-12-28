package main

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// untilUp returns what waits until a hotkey is no longer held down. X11 says again and again
// that it is pressed until then.
func untilUp() func(keys string) {
	if onWayland() { // the desktop says it once
		return nil
	}
	return func(keys string) {
		x, err := xgb.NewConn()
		if err != nil {
			return
		}
		defer x.Close()
		for codes := keycodes(x, keys); ; time.Sleep(20 * time.Millisecond) {
			down, err := xproto.QueryKeymap(x).Reply()
			if err != nil || !slices.ContainsFunc(codes, func(c xproto.Keycode) bool { return down.Keys[c/8]>>(c%8)&1 != 0 }) {
				break
			}
		}
		time.Sleep(50 * time.Millisecond) // the last one may be on its way
	}
}

// keycodes are where the last of some keys can be: the 9 of Ctrl+Shift+9.
func keycodes(x *xgb.Conn, keys string) (codes []xproto.Keycode) {
	first, last := xproto.Setup(x).MinKeycode, xproto.Setup(x).MaxKeycode
	all, err := xproto.GetKeyboardMapping(x, first, byte(last-first+1)).Reply()
	if err != nil || all.KeysymsPerKeycode == 0 {
		return nil
	}
	want := keysym(keys[strings.LastIndexByte(keys, '+')+1:])
	for i, is := range all.Keysyms {
		if is == want {
			codes = append(codes, first+xproto.Keycode(i/int(all.KeysymsPerKeycode)))
		}
	}
	return codes
}

// keysym is what X11 calls a key: one with a letter by that.
func keysym(name string) xproto.Keysym {
	switch name {
	case "Up":
		return 0xff52
	case "Down":
		return 0xff54
	case "Page Up":
		return 0xff55
	case "Page Down":
		return 0xff56
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(name, "F")); err == nil && len(name) > 1 {
		return 0xffbe + xproto.Keysym(n) - 1
	}
	r, _ := utf8.DecodeRuneInString(strings.ToLower(name))
	if r > 0xff {
		r |= 0x1000000
	}
	return xproto.Keysym(r)
}
