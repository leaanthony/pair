package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/leaanthony/pair"
	"github.com/leaanthony/pair/app/internal/document"
	"github.com/wailsapp/wails/v3/pkg/application"
	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// What a person can do, from the menus, the keys and the buttons alike.

// inFiles is what the system calls showing a file where it is.
var inFiles = map[string]string{"darwin": "Show in Finder", "windows": "Show in Explorer", "linux": "Show in Folder"}[runtime.GOOS]

// asker asks for files, in the system's own dialogs. Tests answer for themselves. An
// empty answer is a cancel.
type asker struct {
	pair   func() (string, error)
	pngs   func(title string, many bool) ([]string, error)
	folder func(title string) (string, error)
	save   func(title, name, kind, pattern string) (string, error)
}

func (s *studio) nativeAsker() asker {
	open := func(title string) *application.OpenFileDialogStruct {
		return s.app.Dialog.OpenFile().SetTitle(title).SetMessage(title).AttachToWindow(s.window)
	}
	return asker{
		pair: func() (string, error) {
			return open("Open a PAIR file").AddFilter("PAIR files", "*.pair").PromptForSingleSelection()
		},
		pngs: func(title string, many bool) ([]string, error) {
			files := open(title).AddFilter("PNG images", "*.png;*.PNG") // on Linux the case counts
			if many && mac {                                            // elsewhere a dialog has either files or folders
				files.SetTitle(title + ", or folders of them").SetMessage(title + ", or folders of them").CanChooseDirectories(true).CanChooseFiles(true)
			}
			if many {
				return files.PromptForMultipleSelection()
			}
			path, err := files.PromptForSingleSelection()
			if path == "" {
				return nil, err
			}
			return []string{path}, err
		},
		folder: func(title string) (string, error) {
			return open(title).CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true).SetButtonText("Export").PromptForSingleSelection()
		},
		save: func(title, name, kind, pattern string) (string, error) {
			d := s.app.Dialog.SaveFile().SetMessage(title).SetFilename(filepath.Base(name)).AddFilter(kind, pattern).CanCreateDirectories(true).AttachToWindow(s.window)
			if filepath.IsAbs(name) {
				d.SetDirectory(filepath.Dir(name))
			}
			return d.PromptForSingleSelection()
		},
	}
}

// asked opens a dialog of the system's away from the UI thread, and then does on it what
// is to be done with the answer.
func asked[T any](s *studio, question func() (T, error), then func(T)) {
	if s.away {
		return
	}
	s.away = true
	doc := s.doc
	go func() {
		answer, err := question()
		s.post(func() {
			s.away = false
			switch {
			case err != nil:
				s.tell(err)
			case s.still(doc):
				then(answer)
			}
		})
	}()
}

// still says whether what was begun with a document can go on. Another one may have been
// opened from outside meanwhile. Without one, a hotkey may have made the first, which has
// no file yet.
func (s *studio) still(doc *document.Document) bool {
	return doc == s.doc || doc == nil && s.doc.Path() == ""
}

// asking reports that a question waits for its answer. Until then nothing changes behind it.
func (s *studio) asking() bool {
	return s.away || s.prompt.open.Get() || s.unsaved.open.Get() || s.keys.open.Get() || s.agents.open.Get()
}

// typed completes a path from the system's save dialog, which does not add the extension
// by itself. It asks before a file is replaced, but only about the name it knows.
func (s *studio) typed(path, ext string, then func(path string)) {
	if strings.EqualFold(filepath.Ext(path), ext) {
		then(path)
		return
	}
	path += ext
	if _, err := os.Lstat(path); err != nil {
		then(path)
		return
	}
	s.spared(path, "is already there", func() { then(path) })
}

// spared says why a file was left as it is, with a way to replace it all the same.
func (s *studio) spared(path, why string, replace func()) {
	s.noted.show(document.Quoted(filepath.Base(path))+" "+why+", and was not replaced.", "triangle-alert", "Replace", replace)
}

// Files.

func (s *studio) newDocument() {
	s.guard(func() { s.show(document.New("light", "dark")) })
}

func (s *studio) openAny() {
	s.guard(func() {
		was := s.now
		asked(s, s.ask.pair, func(path string) {
			if path != "" {
				s.load(path, was)
			}
		})
	})
}

// open opens a file by its path.
func (s *studio) open(path string) { s.guard(func() { s.load(path, s.now) }) }

// load opens a file in the place of what is open now, of which only was may be lost. The
// hotkeys can add to that at any time.
func (s *studio) load(path string, was *document.State) {
	s.work("Opening "+filepath.Base(path), func() func() {
		d, err := document.Open(path)
		return func() {
			if err != nil {
				s.forget(path)
				s.tell(err)
				return
			}
			s.remember(path)
			if s.now == was {
				s.show(d)
			} else {
				s.guard(func() { s.show(d) })
			}
		}
	})
}

// closeDocument goes back to the welcome screen.
func (s *studio) closeDocument() {
	if s.doc != nil {
		s.guard(func() { s.show(nil) })
	}
}

// save writes the document to its file, and then does what is next, if anything.
func (s *studio) save(then func()) {
	if s.doc == nil || s.toFix() {
		return
	}
	switch path := s.doc.Path(); {
	case path == "":
		s.saveAs(then)
	case !s.doc.Dirty():
		if then != nil {
			then()
		}
	default:
		s.saveTo(path, true, then)
	}
}

func (s *studio) saveAs(then func()) {
	if s.doc == nil || s.toFix() {
		return
	}
	name := "Untitled.pair"
	if p := s.doc.Path(); p != "" {
		name = p
	}
	asked(s, func() (string, error) { return s.ask.save("Save as a PAIR file", name, "PAIR files", "*.pair") }, func(path string) {
		if path != "" {
			s.typed(path, ".pair", func(path string) { s.saveTo(path, false, then) })
		}
	})
}

// saveTo writes the document to a file. If it is careful, it leaves alone what another
// program has written there since.
func (s *studio) saveTo(path string, careful bool, then func()) {
	doc, state := s.doc, s.now
	made := s.packer.start(state)
	made.wanted.Store(true)
	saving := "Saving " + filepath.Base(path)
	s.work(saving, func() func() {
		for waiting := true; waiting; {
			select {
			case <-made.ready:
				waiting = false
			case <-time.After(200 * time.Millisecond): // a clip takes its time
				s.progress(fmt.Sprintf("%s, %.0f%%", saving, 100*math.Float64frombits(made.far.Load())))
			}
		}
		err, overtaken := made.err, careful && doc.Overtaken()
		if err == nil && !overtaken {
			err = document.Write(path, made.packed.Bytes)
		}
		return func() {
			if err != nil {
				s.tell(err)
				return
			}
			if overtaken {
				s.spared(path, "was changed by another program", func() { s.saveTo(path, false, then) })
				return
			}
			doc.Saved(state, path)
			s.remember(path)
			if doc == s.doc {
				s.titles()
				s.noted.show("Saved, "+sizeText(int64(len(made.packed.Bytes)))+smaller(made.packed), "circle-check", inFiles, func() { reveal(path) })
			}
			if then != nil {
				s.guard(then) // more may have changed meanwhile
			}
		}
	})
}

// smaller says what packing saved.
func smaller(p *document.Packed) string {
	if n := int64(len(p.Bytes)); p.PNGs > n {
		return fmt.Sprintf(". The same PNGs take %s", sizeText(p.PNGs))
	}
	return ""
}

// toFix goes to the first thing that stops the document being a file, if there is one.
func (s *studio) toFix() bool {
	if s.doc == nil || len(s.problems) == 0 {
		return false
	}
	p := s.problems[0]
	if p.Image != 0 {
		s.choose(p.Image)
	}
	if p.Mode >= 0 {
		s.chooseMode(p.Mode)
	}
	s.inspect.nudge(p.Mode)
	more := ""
	if n := len(s.problems) - 1; n > 0 {
		more = fmt.Sprintf(", and %d more to fix", n)
	}
	s.noted.show("It can't be saved yet. "+p.Text+more+".", "triangle-alert", "", nil)
	return true
}

// Pictures.

func (s *studio) addImages() {
	asked(s, func() ([]string, error) { return s.ask.pngs("Choose PNGs", true) }, func(paths []string) {
		if len(paths) > 0 {
			s.take(paths)
		}
	})
}

// dropped is what to do with files dropped on a part of the window.
func (s *studio) dropped(do func(paths []string)) func([]string) error {
	return func(paths []string) error {
		s.post(func() {
			if s.dragging = false; !s.asking() {
				do(paths)
			}
		})
		return nil
	}
}

// take puts in what was dropped on the window, or chosen.
func (s *studio) take(paths []string) {
	pairs := slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return !strings.EqualFold(filepath.Ext(p), ".pair") })
	if len(pairs) > 0 {
		if len(paths) > 1 {
			s.tell(errors.New("open one PAIR file at a time, and add PNGs on their own"))
			return
		}
		s.open(pairs[0])
		return
	}
	doc, held, rest := s.doc, s.now.Pixels(), s.mode
	s.work("Reading the pictures", func() func() {
		files, err := document.PNGs(paths)
		if err == nil && len(files) == 0 {
			err = errors.New("there are no PNG images in that")
		}
		if err != nil {
			return func() { s.tell(err) }
		}
		loaded, errs := document.Load(files, held, counting(s, len(files)))
		return func() {
			if !s.still(doc) {
				return
			}
			if doc == nil {
				doc, rest = s.doc, s.mode
			}
			fresh := doc == nil
			if fresh {
				doc = document.New("light", "dark")
			}
			if len(loaded) == 0 {
				s.tell(errs[0])
				return
			}
			var added document.Added
			if err := doc.Edit("Add Images", func(st *document.State) (err error) {
				added, err = st.Import(loaded, rest)
				return err
			}); err != nil {
				s.tell(err)
				return
			}
			if fresh {
				s.show(doc)
			} else {
				s.follow(false)
			}
			if i := slices.IndexFunc(s.now.Images, func(im document.Image) bool { return im.Name == added.First }); i >= 0 {
				s.choose(s.now.Images[i].ID)
			}
			switch {
			case len(errs) > 0:
				s.tell(fmt.Errorf("%s added, %d not: %w", count(len(loaded), "picture"), len(errs), errs[0]))
			case added.Replaced > 0 && added.Images == 0:
				s.say(count(added.Replaced, "picture") + " replaced")
			default:
				s.say(count(len(loaded), "picture") + " added")
			}
		}
	})
}

// counting shows how far a long read is.
func counting(s *studio, all int) func() {
	if all < 12 {
		return nil
	}
	ch := make(chan struct{}, all)
	go func() {
		for n := 1; n <= all; n++ {
			<-ch
			s.progress(fmt.Sprintf("Reading the pictures, %d of %d", n, all))
		}
	}()
	return func() { ch <- struct{}{} }
}

// fill puts a PNG in an image's place for a mode.
func (s *studio) fill(id, mode int, paths []string) {
	if s.now.Index(id) < 0 || len(paths) != 1 || !strings.EqualFold(filepath.Ext(paths[0]), ".png") {
		s.take(paths) // more than fits there: they go where their names say
		return
	}
	doc, held := s.doc, s.now.Pixels()
	s.work("Reading "+filepath.Base(paths[0]), func() func() {
		loaded, errs := document.Load(paths, held, nil)
		return func() {
			if len(errs) > 0 {
				s.tell(errs[0])
			} else if doc == s.doc {
				s.put(id, mode, loaded[0].Picture)
			}
		}
	})
}

func (s *studio) put(id, mode int, p *document.Picture) {
	label := "Add Picture"
	if s.now.Picture(id, mode) != nil {
		label = "Replace Picture"
	}
	if s.edit(label, func(st *document.State) error { return st.Put(id, mode, p) }) == nil {
		s.choose(id)
		s.chooseMode(mode)
	}
}

func (s *studio) choosePicture(id, mode int) {
	title := fmt.Sprintf("Choose the %s picture", s.modeName(mode))
	asked(s, func() ([]string, error) { return s.ask.pngs(title, false) }, func(paths []string) {
		if len(paths) > 0 {
			s.fill(id, mode, paths)
		}
	})
}

// useMode has an image look the same in one mode as in another.
func (s *studio) useMode(id, from, to int) {
	if s.now.Picture(id, from) == nil {
		return
	}
	label := "Add Picture"
	if s.now.Picture(id, to) != nil {
		label = "Replace Picture"
	}
	if s.edit(label, func(st *document.State) error { return st.Use(id, from, to) }) == nil {
		s.choose(id)
		s.chooseMode(to)
	}
}

func (s *studio) removePicture(id, mode int) {
	i := s.now.Index(id)
	if i < 0 || s.now.Picture(id, mode) == nil {
		return
	}
	name := s.now.Images[i].Name
	if s.edit("Remove Picture", func(st *document.State) error { return st.Put(id, mode, nil) }) == nil {
		s.noted.offer("The " + s.modeName(mode) + " picture of " + document.Quoted(name) + " was removed")
	}
}

// paste takes a picture from the clipboard into the mode shown: into the image shown if
// that has none there, and otherwise as a new image. Files go where their names say.
func (s *studio) paste() {
	id, mode := s.image, s.mode
	if s.now.Picture(id, mode) != nil {
		id = 0
	}
	if files := s.copied.files(); len(files) == 1 {
		if _, says := document.Split(files[0], s.now.Modes); says != "" {
			id = 0
		}
	}
	s.pasteInto(id, mode)
}

// pasteInto takes a picture from the clipboard into an image's place for a mode, or as
// a new image for 0. Files are as if they were dropped there.
func (s *studio) pasteInto(id, mode int) {
	files := s.copied.files()
	if slices.ContainsFunc(files, usable) {
		s.fill(id, mode, files)
		return
	}
	doc, held := s.doc, s.now.Pixels()
	s.work("Pasting", func() func() {
		raw, err := s.copied.png()
		var p *document.Picture
		if err == nil {
			p, err = document.Decode(raw, held)
		} else if len(files) > 0 {
			err = errors.New("there are no PNG images on the clipboard")
		}
		return func() {
			switch {
			case err != nil:
				s.tell(err)
			case !s.still(doc):
			case s.now.Index(id) >= 0:
				s.put(id, mode, p)
			default:
				s.addPasted(p)
			}
		}
	})
}

// usable is whether a file, or what may be in a folder, can be put in or opened.
func usable(path string) bool {
	if ext := filepath.Ext(path); strings.EqualFold(ext, ".png") || strings.EqualFold(ext, ".pair") {
		return true
	}
	at, err := os.Stat(path)
	return err == nil && at.IsDir()
}

func (s *studio) addPasted(p *document.Picture) {
	fresh, doc := s.doc == nil, s.doc
	mode := s.mode
	if fresh {
		doc = document.New("light", "dark")
	}
	name := "pasted"
	for n := 2; slices.ContainsFunc(s.now.Images, func(im document.Image) bool { return im.Name == name }); n++ {
		name = fmt.Sprintf("pasted-%d", n)
	}
	if err := doc.Edit("Paste", func(st *document.State) error {
		_, err := st.Import([]document.Loaded{{Path: name + ".png", Picture: p}}, mode)
		return err
	}); err != nil {
		s.tell(err)
		return
	}
	if fresh {
		s.show(doc)
	} else {
		s.follow(false)
	}
	s.choose(s.now.Images[len(s.now.Images)-1].ID)
}

// Images.

func (s *studio) move(id, to int) {
	_ = s.edit("Move Image", func(st *document.State) error { return st.Move(id, to) })
}

func (s *studio) remove(id int) {
	i := s.now.Index(id)
	if i < 0 {
		return
	}
	name := s.now.Images[i].Name
	if s.edit("Remove Image", func(st *document.State) error { return st.Remove(id) }) == nil {
		s.noted.offer(document.Quoted(name) + " was removed")
	}
}

func (s *studio) rename() {
	id := s.image
	i := s.now.Index(id)
	if i < 0 {
		return
	}
	s.prompt.show("Rename the image", "Images are found by name, so no two can share one.", s.now.Images[i].Name, "Rename", func(name string) error {
		return s.doc.Edit("Rename Image", func(st *document.State) error { return st.Rename(id, name) })
	})
}

// Modes.

func (s *studio) addMode() {
	if s.doc == nil {
		return
	}
	s.prompt.show("Add a mode", "Every image then has a place for its picture in this mode.", "", "Add Mode", func(name string) error {
		if err := s.doc.Edit("Add Mode", func(st *document.State) error { return st.AddMode(name) }); err != nil {
			return err
		}
		s.follow(false)
		s.chooseMode(len(s.now.Modes) - 1)
		return nil
	})
}

func (s *studio) renameMode(m int) {
	if m < 0 || m >= len(s.now.Modes) {
		return
	}
	s.prompt.show("Rename the mode", "A web page or an app asks for pictures by this name.", s.now.Modes[m], "Rename", func(name string) error {
		return s.doc.Edit("Rename Mode", func(st *document.State) error { return st.RenameMode(m, name) })
	})
}

func (s *studio) moveMode(m, to int) {
	_ = s.edit("Move Mode", func(st *document.State) error { return st.MoveMode(m, to) })
}

func (s *studio) removeMode(m int) {
	name := s.modeName(m)
	if s.edit("Remove Mode", func(st *document.State) error { return st.RemoveMode(m) }) == nil {
		s.noted.offer("The mode " + document.Quoted(name) + " and its pictures were removed")
	}
}

// How it is packed.

func (s *studio) setDepth(depth int) {
	_ = s.edit("Change Chains", func(st *document.State) error {
		if st.Depth == depth {
			return document.ErrNoChange
		}
		st.Depth = depth
		return nil
	})
}

func (s *studio) setColour(p pair.Policy) {
	_ = s.edit("Change Colours", func(st *document.State) error {
		if st.Colour == p {
			return document.ErrNoChange
		}
		st.Colour = p
		return nil
	})
}

// Export.

// exportAll writes every picture as a PNG.
func (s *studio) exportAll() { s.export(s.now) }

func (s *studio) exportImage(id int) {
	if i := s.now.Index(id); i >= 0 {
		s.export(&document.State{Modes: s.now.Modes, Images: s.now.Images[i : i+1]})
	}
}

func (s *studio) export(what *document.State) {
	if len(what.Images) == 0 {
		return
	}
	asked(s, func() (string, error) { return s.ask.folder("Choose a folder for the PNGs") }, func(dir string) {
		if dir == "" {
			return
		}
		s.work("Exporting", func() func() {
			n, err := what.Export(dir)
			return func() {
				if err != nil {
					s.tell(err)
					return
				}
				s.noted.show(count(n, "PNG")+" exported to "+filepath.Base(dir), "circle-check", inFiles, func() { reveal(dir) })
			}
		})
	})
}

// exportPicture writes one picture.
func (s *studio) exportPicture(id, mode int) {
	i := s.now.Index(id)
	if i < 0 || s.now.Picture(id, mode) == nil {
		return
	}
	frame := 0
	if id == s.image {
		frame = s.lines.frame
	}
	p := s.now.Images[i].At(frame)[mode]
	name, err := document.ExportName(s.now.Images[i].NameAt(frame), s.modeName(mode))
	if err != nil {
		s.tell(err)
		return
	}
	asked(s, func() (string, error) { return s.ask.save("Export the picture as a PNG", name, "PNG images", "*.png") }, func(path string) {
		if path == "" {
			return
		}
		s.typed(path, ".png", func(path string) {
			s.work("Exporting", func() func() {
				err := p.Export(path)
				return func() {
					if err != nil {
						s.tell(err)
						return
					}
					s.noted.show(filepath.Base(path)+" exported", "circle-check", inFiles, func() { reveal(path) })
				}
			})
		})
	})
}

// The window.

func (s *studio) setAppearance(how string) {
	s.kept.Appearance = how
	s.keep()
	s.dark = s.systemIs
	s.light()
}

func (s *studio) setKind(k stageKind) {
	s.stage.setKind(k)
	s.redraw()
}

// onlyPicture puts the panels away, or brings them back.
func (s *studio) onlyPicture() {
	if s.doc == nil {
		return
	}
	s.alone = !s.alone
	s.panels.Set(!s.alone)
	s.redraw()
}

// key is what a key does. It comes here before a text field that has the focus hears it.
func (s *studio) key(k ui.Key, m ui.Modifiers) bool {
	if s.view == nil {
		return false
	}
	if s.keys.key(k, m) {
		s.redraw()
		return true
	}
	if !mac && s.shortcut(k, m) { // the menu bar of a Mac hears them
		s.redraw()
		return true
	}
	if runtime.GOOS == "linux" && k == ui.KeyF10 && m == (ui.Modifiers{}) && !s.asking() {
		return s.view.UI.OpenMenu("menu") == nil // as in other apps there
	}
	if s.doc == nil || s.asking() {
		return false
	}
	focused := s.view.UI.Focused()
	if !s.view.UI.Visible(focused) {
		focused = "" // nothing, or the button of a notice that has gone
	}
	if focused == "" && s.strip.key(k, m) {
		s.redraw()
		return true
	}
	if m.Alt || m.Control || m.Meta {
		return false
	}
	if w, ok := s.view.UI.Lookup(focused); ok {
		switch w.Kind {
		case ui.InputKind, ui.TextareaKind, ui.SelectKind, ui.SliderKind:
			return false // the arrows are its own
		}
	}
	free := focused == "" || strings.HasPrefix(focused, stageID) || focused == stripID
	if (free || focused == linesID) && s.lines.key(k, m) {
		s.redraw()
		return true
	}
	switch k {
	case ui.KeyDelete, ui.KeyBackspace:
		m, err := strconv.Atoi(strings.TrimPrefix(focused, "slot-"))
		if err != nil {
			return false
		}
		s.removePicture(s.image, m)
	case ui.KeyUp:
		s.chooseBy(-1)
	case ui.KeyDown:
		s.chooseBy(1)
	case ui.KeyLeft:
		s.chooseMode(s.mode - 1)
	case ui.KeyRight:
		s.chooseMode(s.mode + 1)
	case ui.KeySpace:
		if !free { // it presses what has the focus
			return false
		}
		s.turnOver()
	case ui.KeyF:
		s.onlyPicture()
	case ui.KeyEqual, ui.KeyNumpadAdd:
		s.stage.zoomBy(1.5)
	case ui.KeyMinus, ui.KeyNumpadSubtract:
		s.stage.zoomBy(1 / 1.5)
	case ui.KeyEscape:
		if !s.alone && s.stage.fit && !s.stage.actual {
			return false
		}
		if s.alone {
			s.onlyPicture()
		}
		s.stage.setFit()
	default:
		return false
	}
	s.redraw()
	return true
}

// guard runs then once nothing would be lost by it: at once, or after asking.
func (s *studio) guard(then func()) {
	if s.doc == nil || !s.doc.Dirty() {
		then()
		return
	}
	s.unsaved.show(then)
}
