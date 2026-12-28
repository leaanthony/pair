package main

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// FluidUI names the key of a letter by its place on an American keyboard. Wails looks for
// the key that types the letter in the layout that is in use.

// places are the numbers of the keys that have a letter on an American keyboard, or can have
// one in another layout.
var places = map[ui.Key]uint16{"a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7, "c": 8, "v": 9, "b": 11, "q": 12, "w": 13, "e": 14, "r": 15,
	"y": 16, "t": 17, "o": 31, "u": 32, "i": 34, "p": 35, "l": 37, "j": 38, "k": 40, "n": 45, "m": 46, ui.KeyComma: 43, ui.KeySlash: 44, ui.KeyPeriod: 47, ui.KeyMinus: 27, ui.KeyEqual: 24}

// onLayout is the key as Wails calls it, or false if it can't be told which one is meant.
func onLayout(k ui.Key) (ui.Key, bool) { return named(k, typed(0)) }

// named is onLayout for what the keys type.
func named(k ui.Key, types map[uint16]rune) (ui.Key, bool) {
	place, ok := places[k]
	if !ok || len(types) == 0 {
		return k, true
	}
	if r := types[place]; r >= 'a' && r <= 'z' {
		return ui.Key(r), true
	}
	for _, r := range types {
		if ui.Key(r) == k && k >= "a" && k <= "z" {
			return "", false // the letter is on another key, which Wails would take
		}
	}
	return k, true
}

// carbon is what tells about keyboards. It wants to be asked on the main thread.
var carbon struct {
	once               sync.Once
	current, latin     func() objc.ID // the layout in use, and the last one with Latin letters
	property           func(source, key objc.ID) objc.ID
	kind               func() uint8
	translate          func(layout unsafe.Pointer, key, action uint16, held, kind, options uint32, dead *uint32, room uint, n *uint, out *uint16) int32
	layout, identifier objc.ID // names of properties
	list               func(with objc.ID, all bool) objc.ID
}

func openCarbon() {
	c := &carbon
	lib, err := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	for name, fn := range map[string]any{"TISCopyCurrentKeyboardLayoutInputSource": &c.current, "TISCopyCurrentASCIICapableKeyboardLayoutInputSource": &c.latin,
		"TISGetInputSourceProperty": &c.property, "LMGetKbdType": &c.kind, "UCKeyTranslate": &c.translate, "TISCreateInputSourceList": &c.list} {
		if at, err := purego.Dlsym(lib, name); err == nil && at != 0 {
			purego.RegisterFunc(fn, at)
		}
	}
	for name, id := range map[string]*objc.ID{"kTISPropertyUnicodeKeyLayoutData": &c.layout, "kTISPropertyInputSourceID": &c.identifier} {
		if at, err := purego.Dlsym(lib, name); err == nil && at != 0 {
			*id = **(**objc.ID)(unsafe.Pointer(&at))
		}
	}
}

// typed is what each key types by itself in a layout, or in the one in use for 0.
func typed(source objc.ID) map[uint16]rune {
	c := &carbon
	c.once.Do(openCarbon)
	quartz.once.Do(openQuartz)
	if c.current == nil || c.latin == nil || c.property == nil || c.kind == nil || c.translate == nil || c.layout == 0 {
		return nil
	}
	var data objc.ID
	for _, ask := range []func() objc.ID{c.current, c.latin} { // one for Chinese has none
		if source == 0 {
			if source = ask(); source == 0 {
				return nil
			}
			defer quartz.release(source)
		}
		if data = c.property(source, c.layout); data != 0 {
			break
		}
		source = 0
	}
	if data == 0 {
		return nil
	}
	layout := objc.Send[unsafe.Pointer](data, objc.RegisterName("bytes"))
	out := map[uint16]rune{}
	for key := range uint16(128) {
		var dead uint32
		var n uint
		var said [4]uint16
		if c.translate(layout, key, 0, 0, uint32(c.kind()), 1, &dead, uint(len(said)), &n, &said[0]) == 0 && n == 1 {
			out[key] = rune(said[0])
		}
	}
	return out
}
