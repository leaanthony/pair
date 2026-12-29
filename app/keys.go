package main

import (
	"errors"
	"slices"
	"strings"
	"sync/atomic"

	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// Hotkeys work whatever app is in front. One is enough: it opens the capture bar. The others do
// one thing at once, and have no keys until someone gives them some. All can be changed, as
// another app may want the same ones, and turned off.

// hotkey is a command that has keys everywhere, and the keys that it starts with.
type hotkey struct{ name, keys string }

var firstKeys = []hotkey{{"capture", "CmdOrCtrl+Shift+2"}, {"shoot", ""}, {"both", ""}, {"record", ""}, {"steps", ""}}

const noKeys = "none" // in the settings

// hotkeys belong to the UI thread, but for what the system says to them.
type hotkeys struct {
	s       *studio
	bind    func(keys string, press func()) error // nil if there can be none
	release func(keys string)
	letGo   func(keys string) // waits until they are up, where a press is repeated until then
	fixed   bool              // the desktop has the say about them, and is asked only once
	on      map[string]string // the keys that the system gave, by command
	refused map[string]bool   // and the commands that it gave none

	open    *ui.Property[bool] // the dialog about them
	wrong   *ui.Property[string]
	waiting string               // the command that the next keys are for
	free    bool                 // no command has any meanwhile, so that all can be pressed
	hint    *ui.Property[string] // what they do, for the first page
}

func newHotkeys(s *studio) hotkeys {
	return hotkeys{s: s, on: map[string]string{}, refused: map[string]bool{}, open: ui.NewProperty(false), wrong: ui.NewProperty(""), hint: ui.NewProperty("")}
}

// keysFor are the keys that a command has everywhere, or "".
func (s *studio) keysFor(name string) string {
	if s.keys.bind == nil {
		return ""
	}
	if keys, ok := s.kept.Hotkeys[name]; ok {
		if keys == noKeys {
			return ""
		}
		return keys
	}
	for _, h := range firstKeys {
		if h.name == name {
			return h.keys
		}
	}
	return ""
}

// start is for when the app does.
func (h *hotkeys) start() {
	h.takeAll()
	h.tellRefused()
}

// takeAll asks the system for all of them.
func (h *hotkeys) takeAll() {
	for _, k := range firstKeys {
		h.take(k.name)
	}
	h.hint.Set(h.told())
}

// told is for someone who has not used them yet.
func (h *hotkeys) told() string {
	keys := h.on["capture"]
	switch {
	case keys == "":
		return ""
	case h.s.camera.chosen: // the desktop asks which window
		return "Press " + human(keys) + " in any app to take a picture."
	}
	return "Press " + human(keys) + " in any app to capture its window."
}

func (h *hotkeys) take(name string) {
	h.drop(name)
	keys := h.s.keysFor(name)
	delete(h.refused, name)
	if can := h.s.commands[name].can; h.bind == nil || keys == "" || can != nil && !can() {
		return
	}
	do := h.s.everywhere(name)
	if h.letGo != nil {
		do = once(do, func() { h.letGo(keys) }, func() bool { return h.s.atOnce(name) })
	}
	if h.bind(keys, do) != nil {
		h.refused[name] = true
		return
	}
	h.on[name] = keys
}

func (h *hotkeys) drop(name string) {
	if keys, ok := h.on[name]; ok {
		h.release(keys)
		delete(h.on, name)
	}
}

// lost is about a command that got none, as another app has its keys.
func (h *hotkeys) lost() (why, label string) {
	for _, k := range firstKeys {
		if h.refused[k.name] {
			return "Another app has " + human(h.s.keysFor(k.name)), h.s.commands[k.name].label
		}
	}
	return "", ""
}

// tellRefused says so, in the dialog if that is open.
func (h *hotkeys) tellRefused() {
	switch why, label := h.lost(); {
	case why == "":
	case h.open.Get():
		h.wrong.Set(why + ".")
	default:
		h.s.noted.show(why+", so “"+label+"” needs other keys", "keyboard", "Choose", h.ask)
	}
}

// once has a hotkey do something once, however long it is held down, and not before it is let
// go: until then the window in front does not have the keyboard, and looks like it, without a
// cursor for one. But a film would show that, so now says when not to wait. A hotkey that was
// chosen just now is still held down.
func once(do, letGo func(), now func() bool) func() {
	var held atomic.Bool
	wait := func() {
		letGo()
		held.Store(false)
	}
	held.Store(true)
	go wait()
	return func() {
		switch {
		case !held.CompareAndSwap(false, true):
		case now():
			go wait()
			do()
		default:
			wait()
			do()
		}
	}
}

// atOnce says whether a hotkey has nothing to wait for: there is a film to end, or the bar to
// open.
func (s *studio) atOnce(name string) bool {
	switch s.recorder.doing.Load() {
	case filming:
		return true
	case 0:
		return name == "capture" && !s.picker.asking.Load() && !s.camera.chosen
	}
	return false
}

// everywhere is what a command does when its hotkey is pressed. The system calls it on a
// goroutine of its own.
func (s *studio) everywhere(name string) func() {
	return func() {
		if mayQuit.Load() { // it ends just now, and what is taken would be lost
			return
		}
		switch name {
		case "capture":
			s.capture()
		case "shoot":
			s.shoot(aim{}, asItIs)
		case "both":
			s.shootBoth(aim{})
		case "record":
			s.toggleRecording()
		case "steps":
			s.toggleSteps()
		}
	}
}

// ask opens the dialog.
func (h *hotkeys) ask() {
	if h.fixed {
		h.s.noted.show("Your desktop keeps the hotkeys. Change them in its settings.", "keyboard", "", nil)
		return
	}
	h.waiting = ""
	h.wrong.Set("")
	h.open.Set(true)
	for _, k := range firstKeys {
		if h.refused[k.name] { // they may be free by now
			h.take(k.name)
		}
	}
	h.hint.Set(h.told())
	h.tellRefused()
}

// follow frees the keys of all commands while one waits for others. Then it takes them back,
// so that they can be tried with the dialog still open.
func (h *hotkeys) follow() {
	if !h.open.Get() {
		h.waiting = ""
	}
	choosing := h.waiting != ""
	if choosing == h.free {
		return
	}
	if h.free = choosing; !choosing {
		h.takeAll()
		h.tellRefused()
		return
	}
	for name := range h.on {
		h.drop(name)
	}
}

// leave is for when the keys go to another window.
func (h *hotkeys) leave() {
	h.waiting = ""
	h.follow()
}

// close closes the dialog, if it is open.
func (h *hotkeys) close() {
	h.open.Set(false)
	h.leave()
}

// set gives a command other keys, or none for "".
func (h *hotkeys) set(name, keys string) error {
	for _, k := range firstKeys {
		if keys != "" && k.name != name && h.s.keysFor(k.name) == keys {
			return errors.New("“" + h.s.commands[k.name].label + "” has those keys")
		}
	}
	if keys != "" && h.bind != nil {
		if h.bind(keys, func() {}) != nil {
			return errors.New("another app has those keys")
		}
		h.release(keys)
	}
	all := map[string]string{}
	for k, v := range h.s.kept.Hotkeys {
		all[k] = v
	}
	if all[name] = keys; keys == "" {
		all[name] = noKeys
	}
	h.s.kept.Hotkeys = all
	h.s.keep()
	h.s.commands = h.s.allCommands() // which have the keys in them
	if !h.free {
		h.take(name)
		h.hint.Set(h.told())
	}
	return nil
}

// key hears the keys that are to be a hotkey. Escape is not among them, as it closes the dialog.
func (h *hotkeys) key(k ui.Key, m ui.Modifiers) bool {
	if !h.open.Get() || h.waiting == "" {
		return false
	}
	k, ok := onLayout(k)
	if !ok {
		h.wrong.Set("That key can't be one of them with this keyboard layout.")
		return true
	}
	keys, ok := combination(k, m)
	if !ok {
		return true
	}
	if err := h.set(h.waiting, keys); err != nil {
		h.wrong.Set(sentence(err))
		return true
	}
	h.wrong.Set("")
	h.leave()
	return true
}

// combination is what Wails calls keys that are pressed together. A letter alone is none:
// it would be gone from every other app.
func combination(k ui.Key, m ui.Modifiers) (string, bool) {
	name := strings.ToUpper(string(k))
	for spelled, key := range keyNames {
		if key == k {
			name = spelled
		}
	}
	function := len(k) > 1 && k[0] == 'f' && strings.Trim(string(k[1:]), "0123456789") == ""
	if len(name) > 1 && !function && keyNames[name] == "" {
		return "", false // a key like Shift by itself, or one that no hotkey can have
	}
	if !function && !m.Control && !m.Meta && !m.Alt {
		return "", false
	}
	var held []string
	add := func(on bool, name string) {
		if on {
			held = append(held, name)
		}
	}
	add(m.Meta && mac || m.Control && !mac, "CmdOrCtrl")
	add(m.Control && mac, "Ctrl")
	add(m.Meta && !mac, "Super")
	add(m.Alt, "Alt")
	add(m.Shift, "Shift")
	return strings.Join(append(held, name), "+"), true
}

// human is a combination as the system writes it.
func human(keys string) string {
	if keys == "" {
		return "None"
	}
	held := strings.Split(keys, "+")
	last := held[len(held)-1]
	if !mac {
		return strings.Replace(keys, "CmdOrCtrl", "Ctrl", 1)
	}
	out := ""
	for _, sign := range [][2]string{{"Ctrl", "⌃"}, {"Alt", "⌥"}, {"Shift", "⇧"}, {"CmdOrCtrl", "⌘"}} { // in Apple's order
		if slices.Contains(held[:len(held)-1], sign[0]) {
			out += sign[1]
		}
	}
	return out + last
}

// view is the dialog.
func (h *hotkeys) view() ui.Element {
	var rows []ui.Element
	for _, k := range firstKeys {
		rows = append(rows, ui.FlexRow(
			ui.Text(h.s.commands[k.name].label).FontSize(14).Weight(560),
			ui.FlexRow().Grow(1),
			panelPill("keys-"+k.name, 168, 34, func() face {
				if h.waiting == k.name {
					return face{text: "Press the keys…", kind: hot}
				}
				return face{text: human(h.s.keysFor(k.name)), kind: quiet}
			}, func() {
				h.wrong.Set("")
				h.waiting = k.name
				h.follow()
			}),
			panelPill("keys-off-"+k.name, 34, 34, func() face { return face{icon: "x", kind: bare, off: h.s.keysFor(k.name) == ""} }, func() {
				h.leave()
				_ = h.set(k.name, "")
				h.wrong.Set("")
				h.tellRefused() // of another one
			}).AccessibleName("No keys").WithTooltip("No keys for this"),
		).ID("keys-row-"+k.name).Gap(8).Align(ui.AlignCenter))
	}
	rows = append(rows,
		ui.Text("").BindText(h.wrong).ID("keys-wrong").FontSize(13).Weight(560).Height(ui.Px(20)),
		ui.FlexRow(pill("keys-done", 0, 36, still("Done", "", hot), func() { h.open.Set(false) })).ID("keys-buttons").Justify(ui.JustifyEnd))
	return ui.Dialog(ui.FlexColumn(rows...).ID("keys-rows").Gap(8)).ID("keys").
		BindTitle(ui.NewProperty("Hotkeys")).BindDescription(ui.NewProperty("They work whatever app is in front.")).BindOpen(h.open)
}
