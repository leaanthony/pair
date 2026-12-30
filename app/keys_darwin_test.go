package main

import (
	"testing"

	"github.com/ebitengine/purego/objc"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// layout is one that macOS comes with. It need not be one of those that are set up.
func layout(t *testing.T, id string) map[uint16]rune {
	t.Helper()
	typed(0)
	c := &carbon
	if c.list == nil || c.identifier == 0 {
		t.Skip("this macOS doesn't list its keyboard layouts")
	}
	var types map[uint16]rune
	pooled(func() {
		with := objc.ID(objc.GetClass("NSDictionary")).Send(objc.RegisterName("dictionaryWithObject:forKey:"), text("com.apple.keylayout."+id), c.identifier)
		all := c.list(with, true)
		if all == 0 {
			return
		}
		defer quartz.release(all)
		if objc.Send[uint](all, objc.RegisterName("count")) > 0 {
			types = typed(all.Send(objc.RegisterName("objectAtIndex:"), uint(0)))
		}
	})
	if len(types) == 0 {
		t.Skip("there is no layout " + id)
	}
	return types
}

func TestKeysOfOtherLayouts(t *testing.T) {
	for id, want := range map[string]map[ui.Key]ui.Key{ // by the place on an American keyboard
		"US":      {"a": "a", "q": "q", "y": "y", "2": "2", ui.KeyMinus: ui.KeyMinus, ui.KeyF5: ui.KeyF5},
		"French":  {"q": "a", "a": "q", "w": "z", "z": "w", "m": "", "b": "b", "2": "2"},
		"German":  {"y": "z", "z": "y", "a": "a"},
		"Dvorak":  {"s": "o", "q": "", "k": "t", ui.KeyPeriod: "v", ui.KeyComma: "w", ui.KeySlash: "z"},
		"Russian": {"a": "a", "q": "q"}, // it has no Latin letters, and Wails goes by the place as well
	} {
		types := layout(t, id)
		for k, name := range want {
			if got, ok := named(k, types); got != name || ok != (name != "") {
				t.Errorf("%s: %q is %q, %v, want %q", id, k, got, ok, name)
			}
		}
	}
	if types := typed(0); len(types) < 30 {
		t.Errorf("the layout in use types only %d characters", len(types))
	}
}
