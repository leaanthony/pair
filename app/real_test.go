package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	ui "github.com/wailsapp/wails/v3/pkg/fluidui"
)

// itself is set in the process of a test that is the whole app.
const itself = "PAIR_STUDIO_ITSELF"

// TestReal uses the whole app as people do, with the mouse and the keys of the computer. The app in
// front has to keep the keys all the time, or its picture shows it as one that nobody uses.
func TestReal(t *testing.T) {
	if os.Getenv("PAIR_STUDIO_CAMERA") != "1" {
		t.Skip("PAIR_STUDIO_CAMERA is not 1")
	}
	getReady()
	if why := cannotPress(); why != "" {
		t.Skip(why)
	}
	who := ""
	for i := 1; i <= 3; i++ {
		who = ""
		if t.Run(fmt.Sprint("use ", i), func(t *testing.T) { useAll(t, &who) }); who == "" {
			return
		}
	}
	t.Errorf("nobody knows whether the app works, as something came in between each time: %s", who)
}

// useAll skips the rest if a window comes to the front that has nothing to do with this, as GitHub's
// machines open one now and then. who hears which that is.
func useAll(t *testing.T, who *string) {
	front, says := starts(t, "keys")
	type word struct {
		says string
		at   time.Time
	}
	heard := make(chan word, 1000)
	go func() {
		defer close(heard)
		for lines := bufio.NewScanner(says); lines.Scan(); {
			heard <- word{lines.Text(), time.Now()}
		}
	}()
	room := lastRoom(front)
	at := placeOf(front)
	for range 5 {
		click(at.Min.Add(image.Pt(square/2, square*3)))
		if time.Sleep(300 * time.Millisecond); len(heard) > 0 {
			break
		}
	}
	last := "nothing"
	for len(heard) > 0 {
		last = (<-heard).says
	}
	if last != "keys" {
		t.Fatalf("the window in front says %q", last)
	}

	r := &real{t: t, room: room, kept: filepath.Join(t.TempDir(), "settings.json"), start: time.Now(), stranger: func() string { return "" }, who: who}
	forAgents := settings{path: r.kept, Agents: access{On: true, Port: freePort(t), Secret: "of-this-test"}}
	if raw, err := json.Marshal(forAgents); err != nil || os.WriteFile(r.kept, raw, 0o600) != nil {
		t.Fatal("there is no place for the settings")
	}
	keeps := func(when string) {
		t.Helper()
		for len(heard) > 0 {
			line := <-heard
			r.alone()
			t.Errorf("the window in front says %q %s, after %.2f s", line.says, when, line.at.Sub(r.start).Seconds())
		}
	}
	begin := func() (end func()) {
		app := exec.Command(os.Args[0], inTray)
		app.Env, app.Stderr = append(os.Environ(), itself+"=1", "PAIR_STUDIO_SETTINGS="+r.kept), os.Stderr
		if runtime.GOOS == "windows" { // or it would not be in the pictures here
			app.Env = append(app.Env, "PAIR_STUDIO_STILL_GLASS=1")
		}
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		r.pid = uint32(app.Process.Pid)
		r.log(fmt.Sprintf("the app is %d", r.pid))
		var stop func()
		r.stranger, stop = follow(front.id, r.pid, r.log)
		return func() { stop(); _ = app.Process.Kill(); _ = app.Wait() }
	}
	for range 4 { // whether it takes the keys at its start can be a matter of luck
		end := begin()
		time.Sleep(2500 * time.Millisecond)
		keeps("as the app starts")
		end()
	}
	t.Cleanup(begin())

	// Where things are in the bar is as in a test without a window.
	b := newBench(t)
	b.keyboard()
	b.screen(plain).app = "Pattern"
	bar := b.capturer()
	bar.opens()
	middle := func(id string) realPlace { m := bar.at(id); return realPlace{m.X + m.W/2, m.Y + m.H/2} }
	part := func(g *segments, i int, right, down float64) realPlace { // so much of it is left of the place, and over it
		m, s := bar.at(g.id), g.spans[i]
		return realPlace{m.X + s.X + s.W*right, m.Y + s.Y + s.H*down}
	}
	// Close to their corners, as the mouse may be heard a little beside where it is.
	light, both := part(b.picker.in, 0, .1, .1), part(b.picker.in, 2, .5, .5)
	how, clip, steps := part(b.picker.how, 0, .5, .5), part(b.picker.how, 1, .9, .9), part(b.picker.how, 2, .5, .5)
	area, screen := part(b.picker.what, slices.Index(b.picker.whats(), "area"), .9, .1), part(b.picker.what, slices.Index(b.picker.whats(), "screen"), .1, .9)
	take, left := middle("bar-take"), bar.at("bar-take").X
	b.picker.films(aim{app: "Pattern"}, "")
	bar.run(.3)
	end := middle("bar-end")
	b.picker.close()
	cross := realPlace{toastWide - 23, toastHigh / 2}

	for i := range 8 { // it may take a while to start
		r.log("the hotkey")
		press(theHotkey)
		if r.shows(3*time.Second, pickWide, pickHigh) {
			break
		}
		if i == 7 {
			r.picture("failed")
			troubles(r.pid, os.Getenv("PAIR_STUDIO_APPS"))()
			r.alone()
			t.Fatalf("the hotkey does not open the bar, but %v", windowsOf(r.pid))
		}
	}
	keeps("once the bar is there")
	if none := noGlass(); none { // as on GitHub's Macs, unless the setting is changed there
		t.Log("the system wants no glass")
	} else {
		r.until("the bar is glass", func() bool {
			return r.glassy(realPlace{left + 10, take.y}, b.family.Light.Popover, b.family.Dark.Popover)
		})
	}
	was := r.picture("1-bar")
	if m := screenAt(image.Rectangle{}); !mac && m != nil { // on a Mac the screen has other pixels than its points
		in := room
		if in.Empty() {
			in = m.Rect
		}
		if off := r.at.Min.X + r.at.Max.X - in.Min.X - in.Max.X; off < -2 || off > 2 || !r.at.In(in) {
			t.Errorf("the bar is at %v, %d pixels beside the middle of the screen, which is %v", r.at, off/2, in)
		}
	}
	hover(r.where(steps))
	time.Sleep(700 * time.Millisecond)
	if now := r.picture("2-pointed-at"); was != nil && bytes.Equal(was.Pix, now.Pix) {
		t.Error("the bar does not show where the pointer is")
	}
	r.click(light)
	r.until("light is chosen", func() bool { return loadSettings(r.kept).Capture == choice{Theme: "light"} })
	r.click(take)
	r.says("Taken in light")
	keeps("after a screenshot")
	r.picture("3-taken")
	r.click(cross)
	r.until("the message is away", func() bool { return !r.there(toastWide, 0) })
	keeps("after a click on the message")

	press(theHotkey)
	r.until("the bar is there again", func() bool { return r.shows(time.Second, pickWide, pickHigh) })
	press(theEscape)
	r.until("Escape closes the bar", func() bool { return !r.there(pickWide, pickHigh) })
	keeps("after Escape")

	press(theHotkey)
	r.until("the bar is there once more", func() bool { return r.shows(time.Second, pickWide, pickHigh) })
	r.click(clip)
	r.until("a clip is chosen", func() bool { return loadSettings(r.kept).Capture == choice{How: "clip", Theme: "light"} })
	r.click(take)
	r.until("it records", func() bool { return r.shows(time.Second, pickClip, pickSmall) })
	keeps("as a recording begins")
	for i := range 10 { // so that something moves
		hover(at.Min.Add(image.Pt(square*(i%5+1), square*3)))
		time.Sleep(150 * time.Millisecond)
	}
	r.picture("4-recording")
	r.click(end)
	r.says("Recorded ")
	r.picture("5-recorded")
	keeps("after a recording")
	r.click(cross)
	r.until("that message is away", func() bool { return !r.there(toastWide, 0) })

	// In both, the theme goes to the other one and back before that, and again after it.
	press(theHotkey)
	r.until("the bar is there for both", func() bool { return r.shows(time.Second, pickWide, pickHigh) })
	r.click(both)
	r.until("both are chosen", func() bool { return loadSettings(r.kept).Capture == choice{How: "clip"} })
	r.click(take)
	r.until("the control is there for both", func() bool { return r.shows(time.Second, pickClip, pickSmall) })
	r.picture("5-both-before")
	r.until("it records", func() bool { return r.there(pickClip, pickSmall) && r.red(end) })
	for i := range 6 {
		hover(at.Min.Add(image.Pt(square*(i%5+1), square*3)))
		time.Sleep(150 * time.Millisecond)
	}
	r.click(end)
	r.until("the other theme is worked out", func() bool { return r.there(toastWide, 0) })
	r.says("Recorded ")
	r.picture("5-both")
	keeps("after a recording in both")
	r.click(cross)
	r.until("the message of both is away", func() bool { return !r.there(toastWide, 0) })

	// Now an agent records, as one does that has no hands.
	robot, err := connect(forAgents.Agents.address())
	if err != nil {
		t.Fatal(err)
	}
	defer robot.Close()
	tells := func(tool string, with map[string]any, want string) string {
		t.Helper()
		start := time.Now()
		got := use(robot, tool, with)
		r.log(fmt.Sprintf("%s took %.2f s and says: %s", tool, time.Since(start).Seconds(), got))
		if !strings.HasPrefix(got, want) {
			r.picture("failed")
			r.alone()
			t.Fatalf("%s says %q, want %q", tool, got, want)
		}
		return got
	}
	tells("start", map[string]any{"app": "Nobody's"}, "✗ there is no window of “Nobody's” on the screen, but of ")
	_, its, _ := strings.Cut(tells("start", nil, "The clip is of “"), "“")
	its, _, _ = strings.Cut(its, "”")
	tells("finish", map[string]any{"discard": true}, "The clip is gone.")
	size := fmt.Sprintf("The clip is of “%s”, %d × %d on the screen.", its, at.Dx(), at.Dy())
	if runtime.GOOS == "linux" { // it has a frame around that
		size = "The clip is of “" + its + "”, "
	}
	tells("start", map[string]any{"app": its, "menus": true}, size)
	tells("step", nil, "Step 1 is taken.")
	tells("finish", map[string]any{"discard": true}, "The clip is gone.")
	tells("start", map[string]any{"app": its}, size)
	for i := range 4 {
		hover(at.Min.Add(image.Pt(square*(i+1), square*3)))
		tells("step", map[string]any{"seconds": .5}, fmt.Sprintf("Step %d is taken. The clip is %s long now.", i+1, brief(500*(i+1))))
	}
	r.until("the control is there for an agent", func() bool { return r.shows(time.Second, pickClip, pickSmall) })
	r.picture("6-agent")
	keeps("while an agent records")
	tells("finish", nil, "The clip is “")
	r.says("Recorded ")
	keeps("after an agent has recorded")
	r.click(cross)
	r.until("the message of that clip is away", func() bool { return !r.there(toastWide, 0) })

	press(theHotkey)
	r.until("the bar is there for an area", func() bool { return r.shows(time.Second, pickWide, pickHigh) })
	foot := r.at
	r.click(light)
	r.until("light is chosen again", func() bool { return loadSettings(r.kept).Capture.Theme == "light" })
	r.click(area)
	r.until("the screen is covered", r.covered)
	keeps("once the screen is covered")
	r.picture("6-covered")
	drawn := image.Rectangle{Min: at.Min.Add(image.Pt(square+3, square*2+5)), Max: at.Min.Add(image.Pt(square*5+1, square*4+2))}
	drag(drawn.Max, drawn.Min)
	r.until("the area is drawn", func() bool { return loadSettings(r.kept).Area == drawn })
	keeps("after an area is drawn")
	r.picture("7-drawn")
	r.at, r.wide = foot, pickWide // the bar is where it was
	r.click(how)
	r.until("a picture is chosen", func() bool { return loadSettings(r.kept).Capture == choice{What: "area", Theme: "light"} })
	r.click(take)
	r.says("Taken in light")
	r.until("the cover is away", func() bool { return !r.covers() })
	keeps("after an area is taken")
	r.picture("8-area")
	r.click(cross)
	r.until("the message of the area is away", func() bool { return !r.there(toastWide, 0) })
	within := screenAt(drawn)

	if room.Min != (image.Point{}) { // the pointer is on another screen
		hover(image.Pt(60, 60))
	}
	press(theHotkey)
	r.until("the screen is covered for a clip", r.covered)
	r.at, r.wide = foot, pickWide
	r.click(clip)
	r.until("a clip of the area is chosen", func() bool {
		return loadSettings(r.kept).Capture == choice{What: "area", How: "clip", Theme: "light"}
	})
	r.click(take)
	r.until("it records the area", func() bool { return r.shows(time.Second, pickClip, pickSmall) })
	r.until("the cover is away for that", func() bool { return !r.covers() })
	r.until("there is a line around the area", func() bool { return r.lined(drawn) })
	if now := screenAt(drawn); within != nil && now != nil && !bytes.Equal(now.Pix, within.Pix) {
		t.Error("the line around the area is also in it")
	}
	r.picture("9-area-recording")
	for i := range 6 {
		hover(at.Min.Add(image.Pt(square*(i%3+2), square*3)))
		time.Sleep(150 * time.Millisecond)
	}
	keeps("while an area is recorded")
	r.click(end)
	r.says("Recorded ")
	r.until("the line is away", func() bool { return !r.lined(drawn) })
	r.click(cross)
	r.until("the message of that is away", func() bool { return !r.there(toastWide, 0) })

	press(theHotkey)
	r.until("the screen is covered again", r.covered)
	r.at, r.wide = foot, pickWide
	r.click(screen)
	r.until("the bar is there for the screen", func() bool { return !r.covers() && r.shows(time.Second, pickWide, pickHigh) })
	r.until("the screen is chosen", func() bool {
		return loadSettings(r.kept).Capture == choice{What: "screen", How: "clip", Theme: "light"}
	})
	r.click(take)
	r.until("it records the screen", func() bool { return r.shows(time.Second, pickClip, pickSmall) })
	if runtime.GOOS == "linux" { // there it only says so, and goes
		r.until("the bar is away for that", func() bool { return !r.there(pickClip, pickSmall) })
		time.Sleep(time.Second)
	}
	for i := range 6 {
		hover(at.Min.Add(image.Pt(square*(i+1), square*2)))
		time.Sleep(150 * time.Millisecond)
	}
	keeps("while the screen is recorded")
	if runtime.GOOS == "linux" {
		press(theHotkey)
	} else {
		r.click(end)
	}
	r.says("Recorded ")
	was = screenAt(image.Rectangle{})
	r.click(realPlace{312, toastHigh / 2}) // Show
	r.until("the clip is shown", func() bool {
		all := windowsOf(r.pid)
		i := slices.IndexFunc(all, func(w realWindow) bool { return float64(w.at.Dx()) > 900*scale() })
		if i >= 0 {
			r.at = all[i].at
		}
		return i >= 0
	})
	if m := screenAt(image.Rectangle{}); !mac && m != nil {
		r.until("all of it is on the screen", func() bool {
			all := windowsOf(r.pid)
			i := slices.IndexFunc(all, func(w realWindow) bool {
				return float64(w.at.Dx()) > 900*scale() && w.at.In(m.Rect) && (w.at.In(room) || w.at.Intersect(room).Empty())
			})
			if i >= 0 {
				r.at = all[i].at
			}
			return i >= 0
		})
	}
	r.until("the window is painted", func() bool {
		now := screenAt(image.Rectangle{})
		if was == nil || now == nil {
			return true
		}
		others, all := 0, 0
		for i := 0; i+3 < min(len(was.Pix), len(now.Pix)); i += 4 * 97 {
			if p := image.Pt(i%now.Stride/4, i/now.Stride); !room.Empty() && !p.In(r.at) { // there can be more than one screen
				continue
			}
			if all++; !bytes.Equal(was.Pix[i:i+3], now.Pix[i:i+3]) {
				others++
			}
		}
		return others*2 > all
	})
	r.picture("10-shown")

	// What Claude Code needs comes from a dialog in that window. Things are there as in a test without
	// a window, if that is as large.
	r.wide = int(math.Round(float64(r.at.Dx()) / scale()))
	b.area = ui.Rect{W: float64(r.wide), H: float64(r.at.Dy()) / scale()}
	b.run(.1)
	in := func(at ui.Rect) realPlace { return realPlace{at.X + at.W/2, at.Y + at.H/2} }
	if mac { // the menu is the system's
		r.changes("11-agents", func() {
			does := fmt.Sprintf(`tell application "System Events" to click menu item "Agents…" of menu 1 of menu bar item "Capture" of menu bar 1 of (first process whose unix id is %d)`, r.pid)
			if says, err := exec.Command("osascript", "-e", does).CombinedOutput(); err != nil {
				r.picture("failed")
				t.Fatalf("the menu: %v, %s", err, says)
			}
		})
	} else {
		shows := []string{"11-menu", "11-capture", "11-agents"}
		b.inMenu(func(at ui.Rect) {
			r.changes(shows[0], func() { r.click(in(at)) }) // another menu opens before that, under the pointer
			shows = shows[1:]
		}, "Capture", "Agents…")
	}
	b.agents.open.Set(true)
	b.run(.5)
	r.click(in(b.bounds("agents-command")))
	r.until("the command for Claude Code is copied", func() bool {
		return copied() == "claude mcp add --scope user --transport http pair-studio "+forAgents.Agents.address()
	})
	r.picture("12-copied")

	// Other apps come to the front, one after the other, and Studio knows which one is there.
	defer othersLeave()
	for _, other := range othersInFront {
		if err := exec.Command(other.start[0], other.start[1:]...).Run(); err != nil {
			t.Fatal(err)
		}
		for start := time.Now(); ; time.Sleep(time.Second) { // it may take a while to come
			said := use(robot, "start", nil)
			use(robot, "finish", map[string]any{"discard": true})
			if r.log("with " + other.app + " in front: " + said); strings.HasPrefix(said, "The clip is of “"+other.app+"”") {
				break
			}
			if time.Since(start) > 40*time.Second {
				t.Errorf("%s is in front, but %s", other.app, said)
				break
			}
		}
		r.picture("13-" + other.name)
	}
}

// othersInFront are apps to have in front after that. Only a Mac has some, where the system tells an app
// which one that is, instead of being asked. Their windows are not to be there for the next test.
var othersInFront, othersLeave = []realApp(nil), func() {}

// copied is the text on the clipboard of the system.
func copied() string {
	read := map[string][]string{"darwin": {"pbpaste"}, "windows": {"powershell", "-NoProfile", "-Command", "Get-Clipboard"}, "linux": {"xclip", "-o", "-selection", "clipboard"}}[runtime.GOOS]
	text, _ := exec.Command(read[0], read[1:]...).Output()
	return strings.TrimSpace(string(text))
}

// freePort is one that nobody has now.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

type realPlace struct{ x, y float64 } // in a small window

type realWindow struct {
	at    image.Rectangle
	title string
}

// real is the app in a process of its own.
type real struct {
	t      *testing.T
	pid    uint32
	room   image.Rectangle // the screen that it is used on, empty if there is only one
	kept   string
	start  time.Time
	at     image.Rectangle // the small window that was seen last
	wide   int             // how wide that is for the app
	said   string          // and its title
	screen image.Rectangle // of a picture of all of it
	seen   bool            // whether any small window was

	stranger func() string // the last window in front that is neither the app's nor the one it is used on
	who      *string
}

// alone skips the rest if someone else was in front.
func (r *real) alone() {
	r.t.Helper()
	if *r.who = r.stranger(); *r.who != "" {
		r.t.Skipf("%s came to the front, which has nothing to do with the app", *r.who)
	}
}

// log says something and when it was.
func (r *real) log(what string) { r.t.Logf("%.2f s: %s", time.Since(r.start).Seconds(), what) }

// there is whether a small window of that form is on the screen. A toast can be of any height.
func (r *real) there(wide, high int) bool {
	for _, w := range windowsOf(r.pid) {
		like := math.Abs(float64(w.at.Dx())/float64(w.at.Dy())*float64(high)-float64(wide)) < 4
		if high == 0 {
			like = float64(w.at.Dx()) == math.Round(float64(wide)*scale())
		}
		if like {
			r.at, r.wide, r.said = w.at, wide, w.title
			return true
		}
	}
	return false
}

// red is whether the button that ends a recording can be pressed. It is pale before that.
func (r *real) red(end realPlace) bool {
	m := r.picture("")
	if m == nil {
		return true
	}
	k := float64(m.Rect.Dx()) / float64(r.wide)
	c := m.NRGBAAt(int((end.x-13)*k), int(end.y*k)) // beside its sign
	return c.R > 190 && c.G < 90 && c.B < 90
}

// covered is whether the bar is in a window that covers a screen, and nowhere else any more. The one
// that it has for itself comes later than that where all is slow.
func (r *real) covered() bool { return r.covers() && len(windowsOf(r.pid)) == 1 }

// covers is whether the app covers a whole screen, to its edges.
func (r *real) covers() bool {
	if r.screen.Empty() {
		if m := screenAt(image.Rectangle{}); m != nil {
			r.screen = m.Rect
		}
	}
	for _, w := range windowsOf(r.pid) { // on a Mac the picture has other pixels than the screen has points
		all := w.at.Min == (image.Point{}) && w.at.Dx()*r.screen.Dy() == w.at.Dy()*r.screen.Dx()
		if !r.room.Empty() {
			all = w.at == r.room
		}
		if all && w.at.Dx() > int(pickWide*scale()) {
			r.at, r.wide, r.said = w.at, int(float64(w.at.Dx())/scale()), w.title
			return true
		}
	}
	return false
}

// lined is whether there is a line around a place, close to it. Windows has it in no picture, and for
// X11 it is no window of the app.
func (r *real) lined(at image.Rectangle) bool {
	near := at.Inset(-6)
	if runtime.GOOS != "linux" && !slices.ContainsFunc(windowsOf(r.pid), func(w realWindow) bool { return at.In(w.at) && w.at.In(near) }) {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	m := screenAt(near)
	if m == nil {
		return false
	}
	k, x, y := float64(m.Rect.Dx())/float64(near.Dx()), near.Dx()/2, near.Dy()/2
	for _, p := range []image.Point{{3, y}, {x, 3}, {near.Dx() - 4, y}, {x, near.Dy() - 4}} {
		if c := m.NRGBAAt(int((float64(p.X)+.5)*k), int((float64(p.Y)+.5)*k)); c.R < 170 || c.G > 120 || c.B > 120 {
			return false
		}
	}
	return true
}

// says waits for a message, which has to begin with something.
func (r *real) says(what string) {
	r.t.Helper()
	if !r.shows(3*time.Second, toastWide, 0) {
		defer troubles(r.pid, os.Getenv("PAIR_STUDIO_APPS"))() // while it still tries
	}
	r.until("it says "+what, func() bool { return r.there(toastWide, 0) })
	if !strings.HasPrefix(r.said, what) {
		r.picture("failed")
		r.alone()
		r.t.Fatalf("it says %q, want %q", r.said, what)
	}
}

// shows is like there, and waits for it, and until something is drawn in it.
func (r *real) shows(within time.Duration, wide, high int) bool {
	for start := time.Now(); time.Since(start) < within; time.Sleep(20 * time.Millisecond) {
		if r.there(wide, high) {
			r.drawn()
			r.there(wide, high) // it may have moved
			return true
		}
	}
	return false
}

// drawn waits until there is something in the window that was seen last. Without a graphics card that
// takes a while.
func (r *real) drawn() {
	is, first := false, "0-first" // the only picture of a window that may not be drawn yet
	for start := time.Now(); !is && time.Since(start) < 4*time.Second; time.Sleep(50 * time.Millisecond) {
		if r.seen {
			first = ""
		}
		m := r.picture(first)
		r.seen = true
		if m == nil {
			break
		}
		in := m.Rect.Inset(16) // it can have a line around it from the start
		for y := in.Min.Y; y < in.Max.Y && !is; y++ {
			for x := in.Min.X; x < in.Max.X && !is; x++ {
				is = m.NRGBAAt(x, y) != m.NRGBAAt(in.Min.X, in.Min.Y)
			}
		}
	}
	time.Sleep(400 * time.Millisecond)
}

func (r *real) until(what string, ok func() bool) {
	r.t.Helper()
	for start := time.Now(); !ok(); time.Sleep(20 * time.Millisecond) {
		r.alone()
		if time.Since(start) > 15*time.Second {
			r.picture("failed")
			r.t.Fatalf("not in time: %s. There are %v", what, windowsOf(r.pid))
		}
	}
	r.log(what)
	time.Sleep(400 * time.Millisecond)
}

// changes does something, and waits until the window shows what comes of that, and stays so. It keeps
// a picture of it. Without a graphics card a window can be slow.
func (r *real) changes(name string, do func()) {
	r.t.Helper()
	unlike := func(a, b *image.NRGBA) (share float64) { // clearly, as there is a sky that drifts
		all := 0
		for i := 0; i+3 < min(len(a.Pix), len(b.Pix)); i += 4 * 97 {
			all++
			for c := range 3 {
				if v, w := a.Pix[i+c], b.Pix[i+c]; max(v, w)-min(v, w) > 24 {
					share++
					break
				}
			}
		}
		return share / float64(max(1, all))
	}
	was := r.picture("")
	last, since := was, time.Now()
	do()
	r.until("it shows "+name, func() bool {
		now := r.picture("")
		if was == nil || now == nil {
			return true
		}
		if unlike(last, now) > .002 {
			last, since = now, time.Now()
		}
		return unlike(was, now) > .02 && time.Since(since) > 500*time.Millisecond
	})
	r.picture(name)
}

// where a place is on the screen.
func (r *real) where(p realPlace) image.Point {
	k := float64(r.at.Dx()) / float64(r.wide)
	return r.at.Min.Add(image.Pt(int(p.x*k), int(p.y*k)))
}

func (r *real) click(p realPlace) { click(r.where(p)) }

func click(at image.Point) {
	hover(at)
	time.Sleep(100 * time.Millisecond)
	button(at, true)
	time.Sleep(50 * time.Millisecond)
	button(at, false)
}

// drag goes from one place to another with the button down, as a hand does.
func drag(from, to image.Point) {
	hover(from)
	time.Sleep(200 * time.Millisecond)
	button(from, true)
	for i := 1; i <= 10; i++ {
		time.Sleep(30 * time.Millisecond)
		dragged(from.Add(to.Sub(from).Mul(i).Div(10)))
	}
	time.Sleep(100 * time.Millisecond)
	button(to, false)
}

// picture is what the screen shows of the small window. With a name, one of the whole screen is kept.
func (r *real) picture(name string) *image.NRGBA {
	r.t.Helper()
	if dir := os.Getenv("PAIR_STUDIO_APPS"); dir != "" && name != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			r.t.Error(err)
		} else if m := screenAt(image.Rectangle{}); m != nil {
			keepPicture(r.t, filepath.Join(dir, "real-"+name+".png"), m)
		}
	}
	if r.at.Empty() {
		return nil
	}
	return screenAt(r.at)
}

// glassy says whether the bar is there with its button, and is glass: where nothing is on it, it is
// not as plain as paper.
func (r *real) glassy(button realPlace, papers ...color.NRGBA) bool {
	if !r.there(pickWide, pickHigh) {
		return false
	}
	m := screenAt(r.at)
	if m == nil {
		return false
	}
	k := float64(m.Rect.Dx()) / pickWide
	if c := m.NRGBAAt(m.Rect.Min.X+int(button.x*k), m.Rect.Min.Y+int(button.y*k)); int(c.R) < int(c.B)+120 { // orange or gold
		return false
	}
	c := m.NRGBAAt(m.Rect.Min.X+m.Rect.Dx()/2, m.Rect.Max.Y-m.Rect.Dy()*5/pickHigh)
	like := func(a, b uint8) bool { return max(a, b)-min(a, b) < 4 }
	for _, p := range papers {
		if like(c.R, p.R) && like(c.G, p.G) && like(c.B, p.B) {
			return false
		}
	}
	r.log(fmt.Sprintf("the glass is %02x%02x%02x, at %v", c.R, c.G, c.B, r.at))
	return true
}
