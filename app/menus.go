package main

import (
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/leaanthony/pair/app/internal/document"
	"github.com/wailsapp/wails/v3/pkg/application"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

const mac = runtime.GOOS == "darwin"

// command is something that the app does: from its menu, by a shortcut, or both.
type command struct {
	label string
	keys  string // as Wails writes them
	can   func() bool
	do    func()
	text  ui.EditCommand // what it does to a text field that has the focus, instead
}

// allCommands are what the menu and the shortcuts are made of, by their names.
func (s *studio) allCommands() map[string]command {
	// On Windows, Ctrl with Alt types characters, and on Linux it changes the workspace.
	take := func() bool { return s.camera.take != nil }
	film := func() bool { return take() && !s.camera.chosen }
	hot := func(name string) func() { return func() { go s.everywhere(name)() } } // it takes a while
	alt, next, previous, again := "CmdOrCtrl+Alt+", "CmdOrCtrl+Alt+Down", "CmdOrCtrl+Alt+Up", "CmdOrCtrl+Shift+Z"
	if !mac {
		alt, next, previous = "Alt+", "CmdOrCtrl+Page Down", "CmdOrCtrl+Page Up"
	}
	if runtime.GOOS == "windows" {
		again = "CmdOrCtrl+Y"
	}
	at := func() int { return s.now.Index(s.image) }
	open := func() bool { return s.doc != nil }
	some := func() bool { return len(s.now.Images) > 0 }
	shown := func() bool { return at() >= 0 }
	clip := func() bool { return s.lines.clip != nil }
	before := func() bool { return at() > 0 }
	after := func() bool { return shown() && at() < len(s.now.Images)-1 }
	zoom := func(how func()) func() { return func() { how(); s.redraw() } }
	all := map[string]command{
		"new":   {label: "New File", keys: "CmdOrCtrl+N", do: s.newDocument},
		"open":  {label: "Open…", keys: "CmdOrCtrl+O", do: s.openAny},
		"close": {label: "Close File", keys: "CmdOrCtrl+W", can: open, do: s.closeDocument},

		"save":    {label: "Save", keys: "CmdOrCtrl+S", can: some, do: func() { s.save(nil) }},
		"save-as": {label: "Save As…", keys: "CmdOrCtrl+Shift+S", can: some, do: func() { s.saveAs(nil) }},
		"add":     {label: "Add Images…", keys: "CmdOrCtrl+I", can: open, do: s.addImages},
		"export":  {label: "Export PNGs…", keys: "CmdOrCtrl+E", can: some, do: s.exportAll},

		"undo":  {label: "Undo", keys: "CmdOrCtrl+Z", can: func() bool { undo, _ := s.steps(); return undo != "" }, do: s.undo, text: ui.EditUndo},
		"redo":  {label: "Redo", keys: again, can: func() bool { _, redo := s.steps(); return redo != "" }, do: s.redo, text: ui.EditRedo},
		"paste": {label: "Paste", keys: "CmdOrCtrl+V", do: s.paste, text: ui.EditPaste},

		"rename":     {label: "Rename…", keys: "CmdOrCtrl+R", can: shown, do: s.rename},
		"next":       {label: "Next Image", keys: next, can: after, do: func() { s.chooseBy(1) }},
		"previous":   {label: "Previous Image", keys: previous, can: before, do: func() { s.chooseBy(-1) }},
		"export-one": {label: "Export This Image…", keys: "CmdOrCtrl+Shift+E", can: shown, do: func() { s.exportImage(s.image) }},
		// These have their keys in the list of images: see strip.key. Anywhere else they would
		// remove the image when someone deletes a word of its name.
		"up":     {label: "Move Up", can: before, do: func() { s.move(s.image, at()-1) }},
		"down":   {label: "Move Down", can: after, do: func() { s.move(s.image, at()+1) }},
		"remove": {label: "Remove", can: shown, do: func() { s.remove(s.image) }},

		"turn":        {label: "Turn Over", keys: "CmdOrCtrl+T", can: func() bool { return shown() && len(s.now.Modes) > 1 }, do: s.turnOver},
		"mode-add":    {label: "Add a Mode…", keys: "CmdOrCtrl+Shift+M", can: open, do: s.addMode},
		"mode-rename": {label: "Rename the Mode…", can: open, do: func() { s.renameMode(s.mode) }},

		"play":           {label: "Play", can: clip, do: s.lines.play},
		"frame-next":     {label: "Next Frame", can: clip, do: func() { s.lines.goBy(1) }},
		"frame-previous": {label: "Previous Frame", can: clip, do: func() { s.lines.goBy(-1) }},
		"part-from":      {label: "Start of the Part", can: clip, do: s.lines.chooseFrom},
		"part-to":        {label: "End of the Part", can: clip, do: s.lines.chooseTo},
		"trim":           {label: "Trim to the Part", can: s.lines.picked.Get, do: s.lines.trim},
		"cut-out":        {label: "Cut Out the Part", can: s.lines.picked.Get, do: s.lines.cutOut},
		"pauses":         {label: "Shorten Pauses", can: s.lines.pauses, do: s.lines.shorten},
		"pointer":        {label: "Remove the Pointer", can: s.lines.pointed, do: s.lines.dropPointer},

		"in":     {label: "Zoom In", keys: "CmdOrCtrl+=", can: shown, do: zoom(func() { s.stage.zoomBy(1.5) })},
		"out":    {label: "Zoom Out", keys: "CmdOrCtrl+-", can: shown, do: zoom(func() { s.stage.zoomBy(1 / 1.5) })},
		"actual": {label: "Actual Size", keys: alt + "0", can: shown, do: zoom(func() { s.stage.zoomTo(1) })},
		"fit":    {label: "Fit the Window", keys: "CmdOrCtrl+0", can: shown, do: zoom(s.stage.setFit)},
		"alone":  {label: "Only the Picture", keys: "CmdOrCtrl+.", can: open, do: s.onlyPicture},

		"capture": {label: "Capture…", keys: s.keysFor("capture"), can: take, do: hot("capture")},
		"shoot":   {label: "Take Screenshot", keys: s.keysFor("shoot"), can: take, do: hot("shoot")},
		"both":    {label: "Take Light and Dark", keys: s.keysFor("both"), can: func() bool { return take() && s.camera.setDark != nil }, do: hot("both")},
		"record":  {label: "Record a Clip", keys: s.keysFor("record"), can: film, do: hot("record")},
		"steps":   {label: "Record Step by Step", keys: s.keysFor("steps"), can: film, do: hot("steps")},
		"hotkeys": {label: "Hotkeys…", can: func() bool { return s.keys.bind != nil }, do: s.keys.ask},
		"agents":  {label: "Agents…", can: film, do: s.agents.ask},
		"home":    {label: "Open PAIR Studio", do: func() { s.front() }},
		"login":   {label: "Start at Login", can: func() bool { return s.login.set != nil }, do: s.toggleLogin},
		"quit":    {label: "Quit", keys: "CmdOrCtrl+Q", do: func() { s.quit() }},

		"update": {label: "Check for Updates…", can: s.updates.can, do: s.updates.on},
		"daily":  {label: "Check Every Day", can: func() bool { return s.updates.from != nil }, do: func() { s.kept.ByHand = !s.kept.ByHand; s.keep() }},
		"format": {label: "About the PAIR Format", do: func() { _ = s.app.Browser.OpenURL("https://pair.leaanthony.com/") }},
	}
	for i := range document.MaxModes {
		c := command{can: func() bool { return i < len(s.now.Modes) }, do: func() { s.chooseMode(i) }}
		if i < 9 {
			c.keys = "CmdOrCtrl+" + strconv.Itoa(i+1)
		}
		all["mode"+strconv.Itoa(i+1)] = c
	}
	for i, label := range []string{"Reflection", "Split", "Changes"} {
		all["kind"+strconv.Itoa(i+1)] = command{label: label, keys: alt + strconv.Itoa(i+1), can: shown, do: func() { s.setKind(stageKind(i)) }}
	}
	return all
}

// run does what a command does, if that can be done now. While a question is open, what
// is behind it stays as it is.
func (s *studio) run(name string) {
	c, ok := s.commands[name]
	if !ok || s.asking() || c.can != nil && !c.can() {
		return
	}
	if s.view != nil {
		s.view.UI.CloseSelect() // a shortcut can come while a menu is open
	}
	c.do()
}

// item is a command in a menu, as things are now.
func (s *studio) item(name string) ui.SelectOption {
	c := s.commands[name]
	return ui.SelectOption{Value: name, Label: c.label, Shortcut: spelled(c.keys), Disabled: c.can != nil && !c.can()}
}

func (s *studio) named(name, label string) ui.SelectOption {
	it := s.item(name)
	it.Label = label
	return it
}

// menu is what the button at the top left opens. A Mac has it at the top of the screen: see
// macBar.
func (s *studio) menu() []ui.SelectOption {
	item, named := s.item, s.named
	sub := func(label string, items ...ui.SelectOption) ui.SelectOption {
		return ui.SelectOption{Value: "menu " + label, Label: label, Children: items}
	}
	line := ui.SelectOption{Kind: ui.MenuSeparator}

	recent := []ui.SelectOption{{Value: "none", Label: "None Yet", Disabled: true}}
	if len(s.kept.Recent) > 0 {
		recent = recent[:0]
		for i, p := range s.kept.Recent {
			recent = append(recent, ui.SelectOption{Value: "recent " + strconv.Itoa(i), Label: filepath.Base(p)})
		}
		recent = append(recent, line, ui.SelectOption{Value: "forget", Label: "Clear"})
	}
	modes := []ui.SelectOption{item("turn"), line}
	for i, name := range s.now.Modes {
		modes = append(modes, one("mode", named("mode"+strconv.Itoa(i+1), name), i == s.mode))
	}
	if len(s.now.Modes) > 0 {
		modes = append(modes, line)
	}
	modes = append(modes, item("mode-add"), item("mode-rename"))
	var view []ui.SelectOption
	for i := range 3 {
		view = append(view, one("kind", item("kind"+strconv.Itoa(i+1)), stageKind(i) == s.stage.kind))
	}
	view = append(view, line, item("in"), item("out"), item("actual"), item("fit"), line, item("alone"), sub("Appearance", s.looks()...))
	play := item("play")
	if s.lines.playing {
		play.Label = "Pause"
	}
	remove := item("remove")
	remove.Variant = ui.Destructive
	daily := item("daily")
	daily.Kind, daily.Checked = ui.MenuCheckbox, s.updates.from != nil && !s.kept.ByHand
	help := []ui.SelectOption{named("update", s.updates.label()), daily, line, item("format")}

	undo, redo := s.steps()
	all := []ui.SelectOption{item("new"), item("open"), sub("Open Recent", recent...), item("close"), line,
		item("save"), item("save-as"), line,
		named("undo", strings.TrimSpace("Undo "+undo)), named("redo", strings.TrimSpace("Redo "+redo))}
	if canPaste {
		all = append(all, item("paste"))
	}
	all = append(all, line, item("add"), item("export"), line,
		sub("Capture", s.captureItem("capture"), line, s.captureItem("shoot"), s.captureItem("both"), s.captureItem("record"), s.captureItem("steps"), line, item("hotkeys"), item("agents"), s.loginItem()),
		sub("Image", item("rename"), line, item("next"), item("previous"), line, item("up"), item("down"), line, item("export-one"), remove),
		sub("Clip", play, item("frame-next"), item("frame-previous"), line, item("part-from"), item("part-to"), line, item("trim"), item("cut-out"), item("pauses"), item("pointer")),
		sub("Mode", modes...), sub("View", view...), sub("Help", help...))
	if !mac {
		all = append(all, line, item("quit"))
	}
	return all
}

// one is one of a group, with a mark if it is the chosen one.
func one(group string, it ui.SelectOption, on bool) ui.SelectOption {
	it.Kind, it.Group, it.Checked = ui.MenuRadio, group, on
	return it
}

// looks are the choices of what decides whether it is day or night.
func (s *studio) looks() (all []ui.SelectOption) {
	for _, a := range []struct{ key, label string }{{"", "Follow the Picture"}, {"day", "Always Day"}, {"night", "Always Night"}, {"system", "Follow the System"}} {
		all = append(all, one("look", ui.SelectOption{Value: "look " + a.key, Label: a.label}, a.key == s.kept.Appearance))
	}
	return all
}

// picked does what an item of the menu is for.
func (s *studio) picked(value string) {
	if s.asking() {
		return
	}
	what, which, _ := strings.Cut(value, " ")
	switch what {
	case "recent":
		if i, err := strconv.Atoi(which); err == nil && i < len(s.kept.Recent) {
			s.open(s.kept.Recent[i])
		}
	case "forget":
		s.setRecent(nil)
	case "look":
		s.setAppearance(which)
	default:
		s.run(value)
	}
}

// shortcut does what the keys are for, and says whether they are for anything. A text
// field that has the focus keeps those that edit text, and an open question all of them.
func (s *studio) shortcut(k ui.Key, m ui.Modifiers) bool {
	if s.asking() || m == (ui.Modifiers{}) {
		return false
	}
	for name, c := range s.commands {
		if c.keys == "" {
			continue
		}
		if key, held := pressed(c.keys); key != k || held != m {
			continue
		}
		if s.edits(c) {
			return false
		}
		s.run(name)
		return true
	}
	return false
}

var keyNames = map[string]ui.Key{"Page Down": ui.KeyPageDown, "Page Up": ui.KeyPageUp, "Down": ui.KeyDown, "Up": ui.KeyUp,
	"=": ui.KeyEqual, "-": ui.KeyMinus, ".": ui.KeyPeriod}

// pressed is what the toolkit calls the keys of a shortcut.
func pressed(keys string) (ui.Key, ui.Modifiers) {
	held := strings.Split(keys, "+")
	last := held[len(held)-1]
	k, ok := keyNames[last]
	if !ok {
		k = ui.Key(strings.ToLower(last))
	}
	command := slices.Contains(held, "CmdOrCtrl")
	return k, ui.Modifiers{Control: command && !mac || slices.Contains(held, "Ctrl"), Meta: command && mac || slices.Contains(held, "Super"),
		Alt: slices.Contains(held, "Alt"), Shift: slices.Contains(held, "Shift")}
}

// spelled is a shortcut as the menu has it, or "".
func spelled(keys string) string {
	if keys == "" {
		return ""
	}
	return human(keys)
}

// macBar is the menu bar of a Mac. It is made once, with all there can ever be in it, and
// shows of that what the menu would have elsewhere. The system hears the shortcuts then,
// by the letter that is on a key. FluidUI goes by the key's place, and would close the
// file when a French keyboard says undo.
type macBar struct {
	s     *studio
	menu  *application.Menu
	items map[string]*application.MenuItem // by the values they have in studio.menu
	keys  map[string]string                // that they have
	shown []ui.SelectOption
}

func newMacBar(app *application.App, s *studio) *macBar {
	m := &macBar{s: s, menu: app.Menu.New(), items: map[string]*application.MenuItem{}, keys: map[string]string{}}
	add := func(menu *application.Menu, values ...string) {
		for _, value := range values {
			if value == "" {
				menu.AddSeparator()
				continue
			}
			it := menu.Add(value).OnClick(s.fromSystem(value))
			if keys := s.commands[value].keys; keys != "" {
				it.SetAccelerator(keys)
				m.keys[value] = keys
			}
			m.items[value] = it
		}
	}
	many := func(what string, from, to int) (values []string) {
		for i := from; i <= to; i++ {
			values = append(values, what+strconv.Itoa(i))
		}
		return values
	}

	own := m.menu.AddSubmenu("PAIR Studio")
	own.AddRole(application.About)
	add(own, "update", "daily", "login", "")
	own.AddRole(application.ServicesMenu).AddSeparator()
	own.AddRole(application.Hide).AddRole(application.HideOthers).AddRole(application.UnHide).AddSeparator()
	own.AddRole(application.Quit)

	file := m.menu.AddSubmenu("File")
	add(file, "new", "open")
	recent := file.AddSubmenu("Open Recent")
	add(recent, many("recent ", 0, mostRecent-1)...)
	add(recent, "", "forget")
	add(file, "close", "", "save", "save-as", "", "add", "export")

	edit := m.menu.AddSubmenu("Edit")
	add(edit, "undo", "redo", "")
	edit.AddRole(application.Cut).AddRole(application.Copy)
	add(edit, "paste")
	edit.AddRole(application.SelectAll)

	add(m.menu.AddSubmenu("Capture"), "capture", "", "shoot", "both", "record", "steps", "", "hotkeys", "agents")

	add(m.menu.AddSubmenu("Image"), "rename", "", "next", "previous", "", "up", "down", "", "export-one", "remove")

	add(m.menu.AddSubmenu("Clip"), "play", "frame-next", "frame-previous", "", "part-from", "part-to", "", "trim", "cut-out", "pauses", "pointer")

	mode := m.menu.AddSubmenu("Mode")
	add(mode, "turn", "")
	add(mode, many("mode", 1, document.MaxModes)...)
	add(mode, "", "mode-add", "mode-rename")

	view := m.menu.AddSubmenu("View")
	add(view, many("kind", 1, 3)...)
	add(view, "", "in", "out", "actual", "fit", "", "alone")
	add(view.AddSubmenu("Appearance"), "look ", "look day", "look night", "look system")
	view.AddSeparator()
	view.AddRole(application.ToggleFullscreen)

	m.menu.AddRole(application.WindowMenu)
	add(m.menu.AddSubmenu("Help"), "format")
	m.show(m.now(s))
	return m
}

// follow has the bar be as things are. Whatever changes them draws a frame, and it is
// asked in each: an item that is off by mistake would keep its shortcut from working.
func (m *macBar) follow(s *studio) {
	if m == nil {
		return
	}
	if now := m.now(s); !sameMenu(now, m.shown) {
		m.shown = now
		application.InvokeAsync(func() { m.show(now) }) // on the system's thread, which a frame is on too
	}
}

// now is the menu for the bar. Nothing can be done in it while a question is open, and
// a text field that has the focus has the first word on what edits text.
func (m *macBar) now(s *studio) []ui.SelectOption {
	all := s.menu()
	if s.asking() {
		off(all)
	}
	for i, it := range all {
		if c := s.commands[it.Value]; s.edits(c) {
			all[i].Label, all[i].Disabled = c.label, false
		}
	}
	return all
}

func off(items []ui.SelectOption) {
	for i := range items {
		items[i].Disabled = true
		off(items[i].Children)
	}
}

func sameMenu(a, b []ui.SelectOption) bool {
	return slices.EqualFunc(a, b, func(a, b ui.SelectOption) bool {
		return a.Value == b.Value && a.Label == b.Label && a.Shortcut == b.Shortcut && a.Disabled == b.Disabled && a.Checked == b.Checked && sameMenu(a.Children, b.Children)
	})
}

// stays is what the bar goes on to have when the menu doesn't: a line beside it can't hide.
var stays = map[string]string{"recent 0": "None Yet", "forget": "Clear", "mode1": "Mode 1"}

// show has the items be as those of the menu. The ones that it doesn't have now hide.
func (m *macBar) show(menu []ui.SelectOption) {
	at := map[string]ui.SelectOption{}
	var find func([]ui.SelectOption)
	find = func(items []ui.SelectOption) {
		for _, it := range items {
			at[it.Value] = it
			find(it.Children)
		}
	}
	find(menu)
	for value, it := range m.items {
		now, there := at[value]
		if label, always := stays[value]; always && !there {
			now, there = ui.SelectOption{Label: label, Disabled: true}, true
		}
		if it.Hidden() == there {
			it.SetHidden(!there)
		}
		if !there {
			continue
		}
		if it.Label() != now.Label {
			it.SetLabel(now.Label)
		}
		if keys := m.s.commands[value].keys; keys != m.keys[value] { // the hotkeys can be changed
			if m.keys[value] = keys; keys == "" {
				it.RemoveAccelerator()
			} else {
				it.SetAccelerator(keys)
			}
		}
		if it.Enabled() == now.Disabled {
			it.SetEnabled(!now.Disabled)
		}
		if now.Checked || it.Checked() { // one from before the app ran is not on the screen yet
			it.SetChecked(now.Checked)
		}
	}
}

// edits says whether a command is for the text field that has the focus, if one has.
func (s *studio) edits(c command) bool {
	return c.text != 0 && s.view != nil && s.view.UI.CurrentEditTarget().Supports(c.text)
}

// fromSystem does what an item of the bar is for. The system calls it on a thread of its
// own. A window that is minimised does nothing, so it comes back for that.
func (s *studio) fromSystem(value string) func(*application.Context) {
	return func(*application.Context) {
		if s.window != nil && s.window.IsMinimised() {
			s.front()
		}
		s.post(func() {
			if c := s.commands[value]; s.edits(c) {
				_, _ = s.view.UI.DispatchEditCommand(s.view.UI.CurrentEditTarget(), c.text)
				return
			}
			s.picked(value)
		})
	}
}
