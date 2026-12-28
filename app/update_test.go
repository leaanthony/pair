package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// The files of v1.2.0, which came before the app could update itself, by their names.
const v120 = `SHA256SUMS pair-darwin-amd64.tar.gz pair-darwin-arm64.tar.gz pair-linux-amd64.tar.gz pair-linux-arm64.tar.gz
pair-studio-SHA256SUMS pair-studio-darwin-arm64.dmg pair-studio-linux-amd64.AppImage pair-studio-linux-amd64.deb pair-studio-linux-amd64.rpm
pair-studio-linux-arm64.AppImage pair-studio-linux-arm64.deb pair-studio-linux-arm64.rpm pair-studio-windows-amd64.exe pair-studio-windows-arm64.exe
pair-windows-amd64.zip pair-windows-arm64.zip`

// gitHub answers like GitHub does about the latest release, which has these files.
func gitHub(t *testing.T, tag string, files map[string][]byte) string {
	t.Helper()
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	var assets []map[string]any
	for name, data := range files {
		assets = append(assets, map[string]any{"name": name, "size": len(data), "url": server.URL + "/assets/" + name})
	}
	mux.HandleFunc("/repos/leaanthony/pair/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "assets": assets})
	})
	mux.HandleFunc("/assets/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(files[strings.TrimPrefix(r.URL.Path, "/assets/")])
	})
	return server.URL
}

// sums are the checksums of files, as sha256sum writes them.
func sums(files map[string][]byte) []byte {
	var out bytes.Buffer
	for name, data := range files {
		fmt.Fprintf(&out, "%x  %s\n", sha256.Sum256(data), name)
	}
	return out.Bytes()
}

// zipped is an archive with one file in it.
func zipped(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	w, err := z.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// deaf is an app that an updater can tell things.
type deaf struct{ quits int }

func (*deaf) Emit(string, ...any) bool                              { return false }
func (*deaf) OnEvent(string, func(any)) func()                      { return func() {} }
func (*deaf) OpenWindow(updater.WindowOptions) updater.WindowHandle { return nil }
func (d *deaf) Quit()                                               { d.quits++ }

func updaterFor(t *testing.T, server, system, arch string) *updater.Updater {
	t.Helper()
	from, err := releases(server)
	if err != nil {
		t.Fatal(err)
	}
	u := updater.New(new(deaf))
	if err := u.Init(updater.Config{CurrentVersion: "1.3.0", Platform: system, Arch: arch, Providers: []updater.Provider{from}, Window: updater.WindowNone}); err != nil {
		t.Fatal(err)
	}
	return u
}

// A copy takes the file that is for it, and no other: not the command-line tool, which is
// in the same release, nor an installer.
func TestReleases(t *testing.T) {
	old := map[string][]byte{}
	for _, name := range strings.Fields(v120) {
		old[name] = []byte(name)
	}
	next := map[string][]byte{}
	for name, data := range old {
		next[name] = data
	}
	for _, name := range []string{"pair-studio-darwin-arm64.zip", "pair-studio-windows-amd64.zip", "pair-studio-windows-arm64.zip"} {
		next[name] = []byte(name)
	}
	next["pair-studio-SHA256SUMS"] = sums(next)
	unsummed := map[string][]byte{"pair-studio-darwin-arm64.zip": []byte("there before the checksums")}
	for _, c := range []struct {
		what, tag, system, arch, want string
		files                         map[string][]byte
	}{
		{"a Mac", "v1.4.0", "darwin", "arm64", "pair-studio-darwin-arm64.zip", next},
		{"Windows", "v1.4.0", "windows", "amd64", "pair-studio-windows-amd64.zip", next},
		{"Windows on ARM", "v1.4.0", "windows", "arm64", "pair-studio-windows-arm64.zip", next},
		{"Linux", "v1.4.0", "linux", "amd64", "pair-studio-linux-amd64.AppImage", next},
		{"Linux on ARM", "v1.4.0", "linux", "arm64", "pair-studio-linux-arm64.AppImage", next},
		{"a computer that there is no app for", "v1.4.0", "darwin", "amd64", "", next},
		{"a release without the app", "v1.4.0", "darwin", "arm64", "", old},
		{"one whose checksums are not there yet", "v1.4.0", "darwin", "arm64", "", unsummed},
		{"the same version", "v1.3.0", "darwin", "arm64", "", next},
		{"an older one", "v1.2.0", "darwin", "arm64", "", next},
	} {
		got, err := updaterFor(t, gitHub(t, c.tag, c.files), c.system, c.arch).Check(context.Background())
		if err != nil {
			t.Errorf("%s: %v", c.what, err)
		} else if name := assetName(got); name != c.want {
			t.Errorf("%s gets %q, want %q", c.what, name, c.want)
		}
	}
	if _, err := updaterFor(t, "http://127.0.0.1:1", "darwin", "arm64").Check(context.Background()); err == nil {
		t.Error("no answer is taken for none newer")
	}
}

func assetName(r *updater.Release) string {
	if r == nil {
		return ""
	}
	return r.Artifact.Filename
}

// What comes is checked, unpacked, and put beside this copy until it is wanted.
func TestDownload(t *testing.T) {
	fetch := func(files map[string][]byte) (string, error) {
		u := updaterFor(t, gitHub(t, "v1.4.0", files), "windows", "amd64")
		if _, err := u.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
		err := u.DownloadAndInstall(context.Background())
		return u.DownloadedPath(), err
	}
	files := map[string][]byte{"pair-studio-windows-amd64.zip": zipped(t, "pair-studio.exe", []byte("the new one"))}
	files["pair-studio-SHA256SUMS"] = sums(files)
	at, err := fetch(files)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(at); err != nil || string(got) != "the new one" || filepath.Base(at) != "pair-studio.exe" {
		t.Errorf("%s holds %q (%v)", at, got, err)
	}
	s := newStudio(nil, settings{})
	s.updates.from = fake{path: at}
	s.updates.stop()
	if _, err := os.Stat(filepath.Dir(at)); !os.IsNotExist(err) {
		t.Errorf("%s is still there once the app has ended: %v", filepath.Dir(at), err)
	}

	files["pair-studio-windows-amd64.zip"] = zipped(t, "pair-studio.exe", []byte("something else"))
	if at, err := fetch(files); err == nil {
		t.Errorf("%s is not what the checksums are for", at)
	}
}

// PAIR_STUDIO_UPDATE is a folder with the packages of a release. The app must be able to
// update itself with the one for this computer.
func TestPackagedUpdate(t *testing.T) {
	dir, named := os.LookupEnv("PAIR_STUDIO_UPDATE")
	if !named {
		t.Skip("PAIR_STUDIO_UPDATE names no folder with packages")
	}
	name := updateFile(runtime.GOOS, runtime.GOARCH)
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{name: data}
	files["pair-studio-SHA256SUMS"] = sums(files)
	u := updaterFor(t, gitHub(t, "v99.0.0", files), "", "")
	if next, err := u.Check(context.Background()); err != nil || next == nil {
		t.Fatal(next, err)
	}
	if err := u.DownloadAndInstall(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(u.DownloadedPath()))
	want := map[string]string{"darwin": "PAIR Studio.app", "windows": "pair-studio.exe", "linux": name}[runtime.GOOS]
	if got := filepath.Base(u.DownloadedPath()); got != want {
		t.Errorf("%s has %q in it, want %q", name, got, want)
	}
	// Once it is in place, the old app comes back if this fails.
	if runtime.GOOS == "darwin" {
		if said, err := exec.Command("codesign", "--verify", "--deep", "--strict", u.DownloadedPath()).CombinedOutput(); err != nil {
			t.Errorf("the signature is broken: %v: %s", err, said)
		}
	}
}

// fake is an updater that finds what a test wants it to.
type fake struct {
	next    *updater.Release
	err     error // of whatever comes next
	path    string
	hold    chan struct{} // the download goes on until this is closed
	started func()        // it was told to restart
}

func (f fake) Check(context.Context) (*updater.Release, error) { return f.next, f.err }
func (f fake) DownloadAndInstall(ctx context.Context) error {
	if f.hold != nil {
		select {
		case <-f.hold:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return f.err
}
func (f fake) DownloadedPath() string { return f.path }
func (f fake) Restart(context.Context) error {
	if f.started != nil {
		f.started()
	}
	return f.err
}

// An update, from the first word of it to the last.
func TestUpdate(t *testing.T) {
	t.Cleanup(func() { mayQuit.Store(false) })
	b := newBench(t)
	page := ""
	b.updates.browse = func(a string) { page = a }
	b.updates.replaceable = func() bool { return true }
	says := func(text, button string) {
		t.Helper()
		b.until(text, func() bool { return b.noted.on.Get() && b.noted.text.Get() == text })
		b.run(.5)
		does := ""
		if b.noted.hasDo.Get() {
			does = b.noted.button
		}
		b.want("the button of "+text, does, button)
	}
	item := func() string { it, _ := inMenu(b.studio.menu(), "update"); return it.Label }

	// A copy built from the source looks for none, and says why.
	b.updates.start()
	b.want("the item", item(), "Check for Updates…")
	b.picked("update")
	says("A copy built from source can't update itself", "")
	b.shoot("update-none")
	daily, _ := inMenu(b.studio.menu(), "daily")
	b.want("nor can it look every day", daily.Disabled && !daily.Checked, true)

	// One from a release that cannot look has the page.
	b.updates.version = "1.3.0"
	b.picked("update")
	says("This copy can't look for updates", "Open the Page")
	b.click("notice-do")
	b.want("the page", page, releasesPage)
	page = ""

	// Nothing newer, and no answer.
	b.updates.from = fake{}
	b.updates.daily()
	b.until("it has looked", func() bool { return !b.kept.Checked.IsZero() && b.updates.at == newest })
	b.want("nobody hears that there is nothing new", b.noted.on.Get(), false)
	b.picked("update")
	says("You have the newest PAIR Studio, 1.3.0", "")
	b.updates.from = fake{err: errors.New("no route")}
	b.picked("update")
	says("GitHub gave no answer about updates.", "")
	b.want("it can be tried again", b.updates.can(), true)

	// Once a day is enough, and none if they say so.
	hold := make(chan struct{})
	b.updates.from = fake{next: &updater.Release{Version: "1.4.0"}, hold: hold}
	b.updates.daily()
	b.want("it looked today", b.updates.at, newest)
	b.kept.Checked = time.Now().Add(-21 * time.Hour)
	b.picked("daily")
	b.updates.daily()
	b.want("it was told not to look", b.updates.at, newest)
	b.picked("daily")
	b.updates.daily()
	says("PAIR Studio 1.4.0 is out", "Update")
	b.want("the item", item(), "Update to 1.4.0")
	b.shoot("update-out")
	b.run(20)
	b.want("it is still offered after a while", b.noted.on.Get(), true)

	// It comes while the app is in use.
	b.click("notice-do")
	says("Downloading PAIR Studio 1.4.0, 0%", "")
	b.want("the item", item(), "Downloading 1.4.0")
	b.updates.came(43)
	says("Downloading PAIR Studio 1.4.0, 43%", "")
	b.shoot("update-comes")
	b.openPath(madeFile(t, []string{"light", "dark"}, "one", "two"))
	b.remove(b.image)
	b.want("the last word is about the image", strings.Contains(b.noted.text.Get(), "removed"), true)
	b.updates.came(44)
	b.want("and stays that", strings.Contains(b.noted.text.Get(), "removed"), true)
	close(hold)
	says("PAIR Studio 1.4.0 is ready", "Restart")
	b.want("the item", item(), "Restart to Update")
	b.shoot("update-ready")

	// What is not saved is asked about before anything else.
	restarted := make(chan bool, 1)
	b.updates.from = fake{started: func() { restarted <- mayQuit.Load() }}
	b.click("notice-do")
	b.until("it asks", b.unsaved.open.Get)
	b.run(.4)
	b.click("unsaved-cancel")
	b.run(.4)
	b.want("the app may not quit", mayQuit.Load() || b.kept.Updating != "" || len(restarted) > 0, false)
	b.picked("update")
	b.until("it asks again", b.unsaved.open.Get)
	b.run(.4)
	b.click("unsaved-leave")
	select {
	case may := <-restarted:
		b.want("it may quit when it is told to", may, true)
	case <-time.After(10 * time.Second):
		t.Fatal("it does not start again")
	}
	b.want("the new copy hears what it is", b.kept.Updating, "1.4.0")

	// The new copy, and the old one if it had to come back.
	for version, want := range map[string]string{"1.4.0": "PAIR Studio is now 1.4.0", "1.3.0": "PAIR Studio 1.4.0 could not be installed"} {
		beside := t.TempDir()
		staged := filepath.Join(beside, "wails-update-1", "PAIR Studio.app")
		if version == "1.3.0" { // it was put in place, or is still there
			if err := os.MkdirAll(staged, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		n := newBenchOf(t, settings{Updating: "1.4.0", Staged: staged, ByHand: true})
		n.updates.version, n.updates.from = version, fake{}
		n.updates.start()
		n.run(.2)
		n.want("it says how that went", n.noted.text.Get(), want)
		n.want("once", n.kept.Updating+n.kept.Staged, "")
		if left, _ := os.ReadDir(beside); len(left) > 0 {
			t.Errorf("%s leaves %v", version, left)
		}
		n.updates.stop()
	}

	// Where it does not work, there is the page to get it from.
	b = newBench(t)
	b.updates.version, b.updates.browse = "1.3.0", func(a string) { page = a }
	b.updates.replaceable = func() bool { return true }
	b.updates.from = fake{next: &updater.Release{Version: "1.4.0"}}
	b.picked("update")
	says("PAIR Studio 1.4.0 is out", "Update")
	b.updates.from = fake{err: errors.New("no room")}
	b.click("notice-do")
	says("PAIR Studio 1.4.0 could not be installed", "Open the Page")
	b.want("the item", item(), "Update to 1.4.0")
	b.click("notice-do")
	b.want("the page", page, releasesPage)
	b.updates.from = fake{}
	b.picked("update")
	says("PAIR Studio 1.4.0 is ready", "Restart")
	mayQuit.Store(false)
	b.updates.from = fake{err: errors.New("no helper")}
	b.click("notice-do")
	says("PAIR Studio 1.4.0 could not be installed", "Open the Page")
	b.want("it asks before it quits again", mayQuit.Load() || b.kept.Updating != "" || b.updates.handed.Load(), false)
	b.want("the item", item(), "Restart to Update")

	page = ""
	b = newBench(t)
	b.updates.version, b.updates.browse = "1.3.0", func(a string) { page = a }
	b.updates.replaceable = func() bool { return false }
	b.updates.from = fake{next: &updater.Release{Version: "1.4.0"}}
	b.picked("update")
	says("PAIR Studio 1.4.0 is out", "Open the Page")
	b.want("the item", item(), "Get 1.4.0…")
	b.click("notice-do")
	b.want("the page", page, releasesPage)
}

// A download that is going on when the app ends stops, and is not waited for long.
func TestUpdateStops(t *testing.T) {
	b := newBench(t)
	b.updates.replaceable = func() bool { return true }
	b.updates.from = fake{next: &updater.Release{Version: "1.4.0"}, hold: make(chan struct{})}
	b.picked("update")
	b.until("it is found", func() bool { return b.updates.at == found })
	b.picked("update")
	b.want("it comes", b.updates.at, fetching)
	from := time.Now()
	b.updates.stop()
	if took := time.Since(from); took > time.Second {
		t.Errorf("it took %v to stop", took)
	}
}
