package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

// The app keeps itself up to date from the releases on GitHub. Once a day it looks
// whether there is a newer one. It fetches that when told to, and starts again as the
// new one when told to. Wails finds, checks and swaps the files: see its updater.

const (
	releasesPage = "https://github.com/leaanthony/pair/releases/latest"
	often        = 20 * time.Hour // short of a day, for whoever starts the app every morning
)

// step is how far an update has come.
type step int

const (
	newest step = iota // as far as anyone knows
	looking
	found
	fetching
	ready
	leaving
)

// source finds, fetches and installs a release. It is Wails' updater, but in tests.
type source interface {
	Check(context.Context) (*updater.Release, error)
	DownloadAndInstall(context.Context) error
	DownloadedPath() string
	Restart(context.Context) error
}

// updates puts a newer release in the place of this copy. Its fields belong to the UI
// thread, but for the last four.
type updates struct {
	s       *studio
	version string // this copy's
	from    source // nil for a copy that is not from a release
	at      step
	next    *updater.Release
	swaps   bool // this copy is where it can be replaced
	line    int  // the notice that shows how far the download is

	browse      func(address string)
	replaceable func() bool

	ctx    context.Context
	cancel context.CancelFunc
	going  atomic.Pointer[chan struct{}] // closed once what goes on elsewhere has ended
	handed atomic.Bool                   // a helper has the new copy, and waits for this one to end
}

func newUpdates(s *studio) *updates {
	u := &updates{s: s, version: version, replaceable: replaceable, browse: func(address string) { _ = s.app.Browser.OpenURL(address) }}
	u.ctx, u.cancel = context.WithCancel(context.Background())
	return u
}

// follow has the releases on GitHub be the source, for a copy that is from one.
func (u *updates) follow(app *application.App) error {
	if u.version == unreleased {
		return nil
	}
	from, err := releases("")
	if err != nil {
		return err
	}
	if err := app.Updater.Init(updater.Config{CurrentVersion: u.version, Providers: []updater.Provider{from}, Window: updater.WindowNone}); err != nil {
		return err
	}
	app.Event.On(updater.EventDownloadProgress, func(e *application.CustomEvent) {
		if p, ok := e.Data.(updater.Progress); ok && p.Total > 0 {
			u.s.post(func() { u.came(int(100 * p.Written / p.Total)) })
		}
	})
	u.from = app.Updater
	return nil
}

// start says how the last update went, and looks for the next one from now on.
func (u *updates) start() {
	if u.from == nil {
		return
	}
	if to, was := u.s.kept.Updating, u.s.kept.Staged; to != "" {
		u.s.kept.Updating, u.s.kept.Staged = "", ""
		u.s.keep()
		if to == u.version {
			u.s.say("PAIR Studio is now " + to)
		} else {
			drop(was)
			u.failed(to, errors.New("the old copy was started again"))
		}
	}
	go func() {
		for time.Sleep(4 * time.Second); u.ctx.Err() == nil; time.Sleep(time.Hour) {
			u.s.post(u.daily)
		}
	}()
}

func (u *updates) daily() {
	if since := time.Since(u.s.kept.Checked); u.s.kept.ByHand || since >= 0 && since < often {
		return
	}
	u.look(false)
}

// look asks for a newer release. That there is none, or no answer, is only for someone
// who asked.
func (u *updates) look(asked bool) {
	if u.from == nil {
		if asked {
			u.none()
		}
		return
	}
	if u.at != newest && u.at != found {
		return
	}
	was := u.at
	u.at = looking
	u.away(func() func() {
		ctx, done := context.WithTimeout(u.ctx, 30*time.Second)
		defer done()
		next, err := u.from.Check(ctx)
		swaps := next != nil && u.replaceable()
		return func() {
			if err != nil {
				u.at = was
				log.Print(err)
				if asked {
					u.s.tell(errors.New("GitHub gave no answer about updates"))
				}
				return
			}
			u.s.kept.Checked = time.Now().Truncate(time.Second)
			u.s.keep()
			u.at, u.next, u.swaps = newest, next, swaps
			if next != nil {
				u.at = found
				u.offer()
			} else if asked {
				u.s.say("You have the newest PAIR Studio, " + u.version)
			}
		}
	})
}

// none says why there are no updates for this copy: it is not from a release, or what
// looks for them did not start.
func (u *updates) none() {
	if u.version == unreleased {
		u.s.noted.show("A copy built from source can't update itself", "info", "", nil)
		return
	}
	u.s.noted.show("This copy can't look for updates", "circle-alert", "Open the Page", func() { u.browse(releasesPage) })
}

// on takes the next step, whatever it is.
func (u *updates) on() {
	switch u.at {
	case newest:
		u.look(true)
	case found:
		if u.swaps {
			u.fetch()
		} else {
			u.browse(releasesPage)
		}
	case ready:
		u.restart()
	}
}

func (u *updates) can() bool {
	return u.at == newest || u.at == found || u.at == ready
}

// label is what the menu calls the next step.
func (u *updates) label() string {
	switch u.at {
	case found:
		if u.swaps {
			return "Update to " + u.next.Version
		}
		return "Get " + u.next.Version + "…"
	case fetching:
		return "Downloading " + u.next.Version
	case ready, leaving:
		return "Restart to Update"
	}
	return "Check for Updates…"
}

// offer says what there is, with a button for the next step.
func (u *updates) offer() {
	says, does := " is out", "Update"
	if u.at == ready {
		says, does = " is ready", "Restart"
	} else if !u.swaps {
		does = "Open the Page"
	}
	u.s.noted.show("PAIR Studio "+u.next.Version+says, "sparkles", does, u.on)
	u.s.noted.stay()
}

func (u *updates) fetch() {
	u.at = fetching
	u.s.noted.show("", "arrow-down-to-line", "", nil)
	u.line = u.s.noted.stay()
	u.came(0)
	u.away(func() func() {
		err := u.from.DownloadAndInstall(u.ctx)
		return func() {
			if err != nil {
				u.at = found
				u.failed(u.next.Version, err)
				return
			}
			u.at = ready
			u.offer()
		}
	})
}

// came shows how much of the download is here, unless something else is said by now.
func (u *updates) came(percent int) {
	if u.at == fetching && u.s.noted.turn == u.line {
		u.s.noted.text.Set(fmt.Sprintf("Downloading PAIR Studio %s, %d%%", u.next.Version, percent))
	}
}

func (u *updates) failed(to string, err error) {
	log.Print(err)
	u.s.noted.show("PAIR Studio "+to+" could not be installed", "circle-alert", "Open the Page", func() { u.browse(releasesPage) })
}

// restart ends this copy and starts the new one. The helper that puts it in place only
// waits for so long, so what is to be asked is asked before, and work goes to its end.
func (u *updates) restart() {
	s := u.s
	if s.waits(u.restart) {
		return
	}
	s.work("Restarting", func() func() {
		return func() {
			if s.doc != nil && s.doc.Dirty() {
				s.front() // where it is asked about that
			}
			s.guard(func() {
				if s.waits(u.restart) {
					return
				}
				u.at = leaving
				u.handed.Store(true)
				mayQuit.Store(true)
				s.kept.Updating, s.kept.Staged = u.next.Version, u.from.DownloadedPath()
				s.keep()
				s.work("Restarting", func() func() {
					err := u.from.Restart(u.ctx)
					if err == nil {
						return nil // it quits
					}
					return func() {
						u.at = ready
						u.handed.Store(false)
						mayQuit.Store(false)
						s.kept.Updating, s.kept.Staged = "", ""
						s.keep()
						u.failed(u.next.Version, err)
					}
				})
			})
		}
	})
}

// away works on another goroutine, and comes back to the UI thread with what that returns.
func (u *updates) away(work func() func()) {
	done := make(chan struct{})
	u.going.Store(&done)
	go func() {
		defer close(done)
		after := work()
		u.s.post(func() { after(); u.s.redraw() })
	}()
}

// stop ends a download, and takes away a new copy that is not to be put in place now. It
// would stay beside the app otherwise.
func (u *updates) stop() {
	u.cancel()
	if done := u.going.Load(); done != nil {
		select {
		case <-*done:
		case <-time.After(3 * time.Second):
		}
	}
	if u.from != nil && !u.handed.Load() {
		drop(u.from.DownloadedPath())
	}
}

// drop takes away a new copy, with the folder that was made for it.
func drop(path string) {
	if dir := filepath.Dir(path); strings.HasPrefix(filepath.Base(dir), "wails-update-") {
		_ = os.RemoveAll(dir)
	}
}

// replaceable is whether this copy can be replaced: the folder it is in must let it. A
// package of a Linux system is for that system to update.
func replaceable() bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	switch runtime.GOOS {
	case "darwin":
		for filepath.Ext(self) != ".app" {
			if self = filepath.Dir(self); self == filepath.Dir(self) {
				return false
			}
		}
	case "linux":
		image, mounted := os.Getenv("APPIMAGE"), os.Getenv("APPDIR")
		if image == "" || mounted == "" || !strings.HasPrefix(self, filepath.Clean(mounted)+"/") { // of another program
			return false
		}
		self = image
	}
	dir, err := os.MkdirTemp(filepath.Dir(self), "pair-studio-*")
	return err == nil && os.Remove(dir) == nil
}

// updateFile is the file of a release that a copy on such a computer is replaced with.
// Copies out there look for it by this name.
func updateFile(system, arch string) string {
	name := "pair-studio-" + system + "-" + arch
	if system == "linux" {
		return name + ".AppImage"
	}
	return name + ".zip" // with the app in it, and nothing else
}

// shelf is where the releases are. One without the app is none to it: the packages come
// a while after the release.
type shelf struct {
	*github.Provider
	bare bool // the release has nothing for this computer
}

// releases are GitHub's, or those of a server that answers like it.
func releases(server string) (*shelf, error) {
	p := new(shelf)
	var err error
	p.Provider, err = github.New(github.Config{
		Repository:    "leaanthony/pair",
		BaseURL:       server,
		ChecksumAsset: "pair-studio-SHA256SUMS",
		HTTPClient:    new(http.Client), // the one it has by itself gives up on a download after 30 seconds
		AssetMatcher: func(req updater.CheckRequest, assets []github.ReleaseAsset) int {
			i := slices.IndexFunc(assets, func(a github.ReleaseAsset) bool { return a.Name == updateFile(req.Platform, req.Arch) })
			p.bare = i < 0
			return i
		},
	})
	return p, err
}

func (p *shelf) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	p.bare = false
	r, err := p.Provider.Check(ctx, req)
	if p.bare || r != nil && r.Verification == nil {
		return nil, nil
	}
	return r, err
}

// Download gives up when nothing has come for a while.
func (p *shelf) Download(ctx context.Context, r *updater.Release, to io.Writer, came func(written, total int64)) error {
	const patience = time.Minute
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	quiet := time.AfterFunc(patience, stop)
	defer quiet.Stop()
	return p.Provider.Download(ctx, r, to, func(written, total int64) {
		quiet.Reset(patience)
		came(written, total)
	})
}
