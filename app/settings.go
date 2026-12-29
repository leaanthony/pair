package main

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
)

// settings are what the app remembers from one time to the next.
type settings struct {
	Appearance string   `json:"appearance,omitempty"` // "" follows the picture shown; or system, day or night
	Recent     []string `json:"recent,omitempty"`     // the files last opened or saved, newest first

	ByHand   bool      `json:"update_by_hand,omitempty"` // look for updates only when told to
	Checked  time.Time `json:"checked,omitzero"`         // when there last was an answer about them
	Updating string    `json:"updating,omitempty"`       // the version that the app was to start again as
	Staged   string    `json:"staged,omitempty"`         // and where that one was

	Hotkeys map[string]string `json:"hotkeys,omitempty"` // by command, if they are not the first ones
	Capture choice            `json:"capture,omitzero"`  // what the capture bar was left with
	Area    image.Rectangle   `json:"area,omitzero"`     // and the area that was drawn last, as the system counts on its screens
	Stayed  bool              `json:"stayed,omitempty"`  // it has been said that the app stays once its window is closed
	Agents  access            `json:"agents,omitzero"`

	path string
}

const mostRecent = 8

// settingsPath is where they are kept, or "" if there is nowhere.
func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "PAIR Studio", "settings.json")
}

// loadSettings reads them. Without a file, or with a damaged one, they start afresh.
func loadSettings(path string) settings {
	k := settings{path: path}
	if raw, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(raw, &k) != nil {
			k = settings{}
		}
	}
	k.path = path
	return k
}

// keep writes them. What can't be kept is not worth stopping anyone for.
func (s *studio) keep() {
	k := s.kept
	if k.path == "" {
		return
	}
	raw, err := json.MarshalIndent(k, "", "  ")
	if err != nil {
		return
	}
	s.keeping <- func() {
		if os.MkdirAll(filepath.Dir(k.path), 0o755) != nil {
			return
		}
		if f, err := os.OpenFile(k.path, os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_ = f.Chmod(0o600) // the address for agents is in it, which nobody else is to know
			f.Close()
		}
		_ = document.Write(k.path, append(raw, '\n'))
	}
}

// remember puts a file at the head of the recent ones.
func (s *studio) remember(path string) {
	if full, err := filepath.Abs(path); err == nil {
		path = full
	}
	s.setRecent(append([]string{path}, slices.DeleteFunc(slices.Clone(s.kept.Recent), func(p string) bool { return p == path })...))
}

// forget takes a file that did not open out of the recent ones.
func (s *studio) forget(path string) {
	s.setRecent(slices.DeleteFunc(slices.Clone(s.kept.Recent), func(p string) bool { return p == path }))
}

func (s *studio) setRecent(paths []string) {
	paths = paths[:min(len(paths), mostRecent)]
	if slices.Equal(paths, s.kept.Recent) {
		return
	}
	s.kept.Recent = paths
	s.keep()
	s.showRecent()
}
