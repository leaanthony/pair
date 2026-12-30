package main

import (
	"os"
	"testing"
)

func TestInFront(t *testing.T) {
	window := func(id, pid uint32, x, y, w, h float64) seen {
		return seen{id: id, pid: pid, shared: true, name: "a title", alpha: 1, app: "app", at: cgPoint{x, y}, size: cgSize{w, h}}
	}
	with := func(w seen, change func(*seen)) seen { change(&w); return w }
	nameless := func(w *seen) { w.name = "" }
	const terminal, editor, other = 100, 200, 300
	// This is what the system says of a terminal that fills the screen of a notebook.
	bar := with(window(9653, terminal, 0, 33, 1512, 68), nameless)
	full := window(9652, terminal, 0, 69, 1512, 913)
	menus := with(window(7, other, 0, 0, 1512, 33), func(w *seen) { w.layer = 24 })
	free := window(20, editor, 100, 100, 800, 600)
	for name, c := range map[string]struct {
		all    []seen
		keys   uint32
		parent map[uint32]uint32
		want   uint32
		bars   []uint32
		room   cgRect
	}{
		"the first one":                 {all: []seen{menus, free, full}, want: 20, room: cgRect{free.at, free.size}},
		"of the app with the keys":      {all: []seen{menus, free, window(8, other, 5, 5, 300, 300)}, keys: other, want: 8, room: cgRect{cgPoint{5, 5}, cgSize{300, 300}}},
		"which has none here":           {all: []seen{free, full}, keys: other, want: 20, room: cgRect{free.at, free.size}},
		"not this app":                  {all: []seen{window(1, uint32(os.Getpid()), 0, 0, 900, 900), free}, keys: uint32(os.Getpid()), want: 20, room: cgRect{free.at, free.size}},
		"not a small one":               {all: []seen{window(1, editor, 0, 0, 30, 900), free}, keys: editor, want: 20, room: cgRect{free.at, free.size}},
		"what a sheet belongs to":       {all: []seen{window(21, editor, 200, 100, 400, 300), free}, keys: editor, parent: map[uint32]uint32{21: 20}, want: 20, room: cgRect{free.at, free.size}},
		"two that belong to each other": {all: []seen{window(21, editor, 200, 100, 400, 300), free}, keys: editor, parent: map[uint32]uint32{21: 20, 20: 21}, want: 21, room: cgRect{cgPoint{200, 100}, cgSize{400, 300}}},
		"with its bar":                  {all: []seen{menus, bar, full}, keys: terminal, want: 9652, bars: []uint32{9653}, room: cgRect{cgPoint{0, 33}, cgSize{1512, 949}}},
		"with a low one": {all: []seen{with(bar, func(w *seen) { w.size.H = 37 }), full}, keys: terminal, want: 9652, bars: []uint32{9653},
			room: cgRect{cgPoint{0, 33}, cgSize{1512, 949}}},
		"with two": {all: []seen{with(window(3, terminal, 0, 33, 1512, 41), nameless), with(window(4, terminal, 0, 74, 1512, 45), nameless), window(5, terminal, 0, 74, 1512, 908)},
			keys: terminal, want: 5, bars: []uint32{3, 4}, room: cgRect{cgPoint{0, 33}, cgSize{1512, 949}}},
		"one below another": {all: []seen{window(1, terminal, 0, 33, 1512, 300), window(2, terminal, 0, 333, 1512, 649)}, keys: terminal, want: 1, room: cgRect{cgPoint{0, 33}, cgSize{1512, 300}}},
	} {
		got, err := inFront(c.all, c.keys, func(id uint32) uint32 { return c.parent[id] })
		if err != nil || !got.same(sight{seen: seen{id: c.want}, bars: c.bars, room: c.room}) || got.room != c.room {
			t.Errorf("%s: %d with %v in %v (%v), want %d with %v in %v", name, got.id, got.bars, got.room, err, c.want, c.bars, c.room)
		}
	}
	// The filter for a window is made again where a screen has other pixels.
	moved, there := alone(with(free, func(w *seen) { w.at.X = 1600 })), alone(free)
	if !moved.same(there) {
		t.Error("a window that moved needs another filter")
	}
	if moved.on, there.on = []display{{1, 1512, 3024}}, []display{{2, 1920, 1920}}; moved.same(there) {
		t.Error("a window on another screen has the filter of the first")
	}
	if _, err := inFront([]seen{menus}, terminal, func(uint32) uint32 { return 0 }); err == nil {
		t.Error("the menu bar is a window")
	}
	if _, err := inFront([]seen{with(free, func(w *seen) { w.shared = false })}, editor, func(uint32) uint32 { return 0 }); err == nil {
		t.Error("a window that nobody may see is in front")
	}
}

func TestDisplays(t *testing.T) {
	quartz.once.Do(openQuartz)
	on := displaysOf(cgRect{cgPoint{10, 10}, cgSize{300, 200}})
	if len(on) == 0 {
		t.Skip("there is no screen here")
	}
	if on[0].wide < 600 || on[0].pixels < on[0].wide {
		t.Errorf("the screen is %+v", on[0])
	}
	t.Logf("%+v", on)
	if on := displaysOf(cgRect{cgPoint{-90000, -90000}, cgSize{300, 200}}); len(on) > 0 {
		t.Errorf("far away there is %+v", on)
	}
}
