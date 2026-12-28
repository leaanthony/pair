package main

import (
	"testing"

	"github.com/jezek/xgb/xproto"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// X11 has a name of its own for each key that a hotkey can have.
func TestKeysyms(t *testing.T) {
	for name, want := range map[string]xproto.Keysym{"9": '9', "A": 'a', "=": '=', "-": '-', ".": '.', "Ä": 'ä', "Ж": 0x1000436,
		"F": 'f', "F1": 0xffbe, "F12": 0xffc9, "Up": 0xff52, "Page Down": 0xff56} {
		if got := keysym(name); got != want {
			t.Errorf("%s is %#x, want %#x", name, got, want)
		}
	}
	for name := range keyNames {
		if keys, ok := combination(keyNames[name], ui.Modifiers{Control: true}); !ok || keysym(name) == 0 || len(name) > 1 && keysym(name) < 0xff00 {
			t.Errorf("%s (%s) is %#x", name, keys, keysym(name))
		}
	}
}
