package main

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// menus is the menu bar. Its items follow the document on a goroutine of their own: the
// system changes a menu on its main thread, which may be waiting for the window.
type menus struct {
	bar        *application.Menu
	recents    *application.Menu
	items      map[string]*application.MenuItem
	next       chan func()
	lastRecent []string
}

func newMenus(app *application.App, s *studio) *menus {
	m := &menus{bar: app.Menu.New(), items: map[string]*application.MenuItem{}, next: make(chan func(), 1)}
	add := func(menu *application.Menu, key, label, keys string, fn func()) *application.MenuItem {
		it := menu.Add(label).OnClick(s.command(fn))
		if keys != "" {
			it.SetAccelerator(keys)
		}
		m.items[key] = it
		return it
	}
	// On Windows, Ctrl with Alt types characters, and on Linux it changes the workspace.
	alt, next, previous, again := "Cmd+Alt+", "Cmd+Alt+Down", "Cmd+Alt+Up", "Cmd+Shift+Z"
	switch runtime.GOOS {
	case "darwin":
		m.bar.AddRole(application.AppMenu)
	case "windows":
		alt, next, previous, again = "Alt+", "Ctrl+Page Down", "Ctrl+Page Up", "Ctrl+Y"
	default:
		alt, next, previous, again = "Alt+", "Ctrl+Page Down", "Ctrl+Page Up", "Ctrl+Shift+Z"
	}
	file := m.bar.AddSubmenu("File")
	add(file, "new", "New", "CmdOrCtrl+N", s.newDocument)
	add(file, "open", "Open…", "CmdOrCtrl+O", s.openAny)
	m.recents = file.AddSubmenu("Open Recent")
	file.AddSeparator()
	add(file, "add", "Add Images…", "CmdOrCtrl+I", s.addImages)
	add(file, "export", "Export PNGs…", "CmdOrCtrl+E", s.exportAll)
	file.AddSeparator()
	add(file, "save", "Save", "CmdOrCtrl+S", func() { s.save(nil) })
	add(file, "save-as", "Save As…", "CmdOrCtrl+Shift+S", func() { s.saveAs(nil) })
	add(file, "close", "Close File", "CmdOrCtrl+W", s.closeDocument)
	if runtime.GOOS != "darwin" {
		file.AddSeparator()
		file.AddRole(application.Quit)
	}

	edit := m.bar.AddSubmenu("Edit")
	text := func(key, label, keys string, c ui.EditCommand, fn func()) {
		add(edit, key, label, keys, nil).OnClick(func(*application.Context) { s.post(func() { s.editOr(c, fn) }) })
	}
	text("undo", "Undo", "CmdOrCtrl+Z", ui.EditUndo, s.undo)
	text("redo", "Redo", again, ui.EditRedo, s.redo)
	edit.AddSeparator()
	edit.AddRole(application.Cut)
	edit.AddRole(application.Copy)
	text("paste", "Paste", "CmdOrCtrl+V", ui.EditPaste, s.paste)
	edit.AddRole(application.SelectAll)

	image := m.bar.AddSubmenu("Image")
	add(image, "rename", "Rename…", "CmdOrCtrl+R", s.rename)
	image.AddSeparator()
	add(image, "next", "Next Image", next, func() { s.chooseBy(1) })
	add(image, "previous", "Previous Image", previous, func() { s.chooseBy(-1) })
	image.AddSeparator()
	// These three have no key here. A menu hears its keys before a text field does, and
	// would remove the image when someone deletes a word of its name. See strip.key.
	add(image, "up", "Move Up", "", func() { s.move(s.image, s.now.Index(s.image)-1) })
	add(image, "down", "Move Down", "", func() { s.move(s.image, s.now.Index(s.image)+1) })
	image.AddSeparator()
	add(image, "export-one", "Export This Image…", "CmdOrCtrl+Shift+E", func() { s.exportImage(s.image) })
	add(image, "remove", "Remove", "", func() { s.remove(s.image) })

	mode := m.bar.AddSubmenu("Mode")
	add(mode, "turn", "Turn Over", "CmdOrCtrl+T", s.turnOver)
	mode.AddSeparator()
	for i, digit := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"} {
		add(mode, "mode"+digit, "Mode "+digit, "CmdOrCtrl+"+digit, func() { s.chooseMode(i) }).SetHidden(true)
	}
	mode.AddSeparator()
	add(mode, "mode-add", "Add a Mode…", "CmdOrCtrl+Shift+M", s.addMode)
	add(mode, "mode-rename", "Rename the Mode…", "", func() { s.renameMode(s.mode) })

	view := m.bar.AddSubmenu("View")
	for k, label := range []string{"Reflection", "Split", "Changes"} {
		add(view, "kind"+label, label, alt+string(rune('1'+k)), func() { s.setKind(stageKind(k)) })
	}
	view.AddSeparator()
	add(view, "in", "Zoom In", "CmdOrCtrl+=", func() { s.stage.zoomKey(1.5); s.redraw() })
	add(view, "out", "Zoom Out", "CmdOrCtrl+-", func() { s.stage.zoomKey(1 / 1.5); s.redraw() })
	add(view, "actual", "Actual Size", alt+"0", func() { s.stage.zoomTo(1); s.redraw() })
	add(view, "fit", "Fit the Window", "CmdOrCtrl+0", func() { s.stage.setFit(); s.redraw() })
	view.AddSeparator()
	add(view, "alone", "Only the Picture", "CmdOrCtrl+.", s.onlyPicture)
	look := view.AddSubmenu("Appearance")
	for _, a := range []struct{ key, label string }{{"", "Follow the Picture"}, {"day", "Always Day"}, {"night", "Always Night"}, {"system", "Follow the System"}} {
		m.items["look"+a.key] = look.AddRadio(a.label, a.key == s.kept.Appearance).OnClick(func(*application.Context) { s.post(func() { s.setAppearance(a.key) }) })
	}
	if runtime.GOOS == "darwin" {
		view.AddSeparator()
		view.AddRole(application.ToggleFullscreen)
		m.bar.AddRole(application.WindowMenu) // on Windows its Close would take the key of Close File
	}
	help := m.bar.AddSubmenu("Help")
	help.Add("About the PAIR Format").OnClick(func(*application.Context) { _ = app.Browser.OpenURL("https://pair.leaanthony.com/") })
	go func() {
		for fn := range m.next {
			fn()
		}
	}()
	return m
}

// latest runs fn on the menus' goroutine, unless another comes first.
func (m *menus) latest(fn func()) {
	select {
	case <-m.next:
	default:
	}
	m.next <- fn
}

// changed has the items follow the document.
func (m *menus) changed(s *studio) {
	if m == nil {
		return
	}
	undo, redo := s.steps()
	open, i, n := s.doc != nil, s.now.Index(s.image), len(s.now.Images)
	names := append([]string(nil), s.now.Modes...)
	can := map[string]bool{"add": open, "export": n > 0, "save": n > 0, "save-as": n > 0, "close": open,
		"rename": i >= 0, "next": i >= 0 && i < n-1, "previous": i > 0, "up": i > 0, "down": i >= 0 && i < n-1, "export-one": i >= 0, "remove": i >= 0,
		"turn": len(names) > 1 && i >= 0, "mode-add": open, "mode-rename": open, "alone": open,
		"kindReflection": i >= 0, "kindSplit": i >= 0, "kindChanges": i >= 0, "in": i >= 0, "out": i >= 0, "actual": i >= 0, "fit": i >= 0}
	recent := append([]string(nil), s.kept.Recent...)
	m.latest(func() {
		// Only what differs: an arrow key held down gets here thirty times a second.
		for key, on := range can {
			if it := m.items[key]; it.Enabled() != on {
				it.SetEnabled(on)
			}
		}
		label := func(key, text string) {
			if it := m.items[key]; it.Label() != text {
				it.SetLabel(text)
			}
		}
		label("undo", strings.TrimSpace("Undo "+undo))
		label("redo", strings.TrimSpace("Redo "+redo))
		for d := range 9 {
			key := "mode" + string(rune('1'+d))
			if it, hide := m.items[key], d >= len(names); it.Hidden() != hide {
				it.SetHidden(hide)
			}
			if d < len(names) {
				label(key, names[d])
			}
		}
		m.setRecent(s, recent)
	})
}

// recent has the menu of recent files follow them.
func (m *menus) recent(s *studio) { m.changed(s) }

func (m *menus) setRecent(s *studio, paths []string) {
	if len(paths) == len(m.lastRecent) {
		same := true
		for i := range paths {
			same = same && paths[i] == m.lastRecent[i]
		}
		if same && m.lastRecent != nil {
			return
		}
	}
	m.lastRecent = append([]string{}, paths...)
	m.recents.Clear()
	for _, p := range paths {
		m.recents.Add(filepath.Base(p)).OnClick(s.command(func() { s.open(p) }))
	}
	if len(paths) == 0 {
		m.recents.Add("None Yet").SetEnabled(false)
	} else {
		m.recents.AddSeparator()
		m.recents.Add("Clear").OnClick(s.command(func() { s.setRecent(nil) }))
	}
	m.recents.Update()
}

// command is what a menu item does. The system calls it on a thread of its own, so it
// waits its turn. While a question is open, what is behind it stays as it is.
func (s *studio) command(fn func()) func(*application.Context) {
	return func(*application.Context) {
		s.post(func() {
			if !s.asking() {
				fn()
			}
		})
	}
}

// editOr gives an editing command to the text field that has the focus, or else does
// what it does to the document.
func (s *studio) editOr(c ui.EditCommand, otherwise func()) {
	if s.view != nil {
		if t := s.view.UI.CurrentEditTarget(); t.Supports(c) {
			_, _ = s.view.UI.DispatchEditCommand(t, c)
			return
		}
	}
	if !s.asking() {
		otherwise()
	}
}
