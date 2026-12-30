package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leaanthony/pair/app/internal/document"
)

// realApp is an app to take pictures of, and what starts it.
type realApp struct {
	name  string
	app   string // as the system calls it
	start []string
}

// TestApps takes windows of real apps in light and in dark, as the hotkey for both does, and records
// them. It says where the two differ, and leaves them in the folder PAIR_STUDIO_APPS to be looked at.
// It opens these apps and swaps the system's theme, so it is for a computer that nobody works at.
func TestApps(t *testing.T) {
	out := os.Getenv("PAIR_STUDIO_APPS")
	if out == "" {
		t.Skip("PAIR_STUDIO_APPS is not set")
	}
	getReady()
	own, err := os.MkdirTemp("", "apps") // a browser can hold on to its files for longer than the test takes
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(own)
	page, note := filepath.Join(own, "page.html"), filepath.Join(own, "note.txt")
	for path, text := range map[string]string{page: appPage, note: strings.Repeat("One small, lossless file for all your screenshots.\r\n", 5)} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, a := range realApps(own, page, note) {
		t.Run(a.name, func(t *testing.T) { tryApp(t, a, filepath.Join(out, a.name)) })
	}
}

func tryApp(t *testing.T, a realApp, out string) {
	s := newStudio(nil, settings{})
	s.camera = newCamera(systemIsDark, nil)
	if !s.camera.allowed() || s.camera.setDark == nil {
		t.Skip("this program may not see the windows of others here, or not swap the theme")
	}
	was, _ := s.camera.front("")
	c := exec.Command(a.start[0], a.start[1:]...)
	if err := c.Start(); err != nil {
		t.Skip(err)
	}
	go func() { _ = c.Wait() }()
	// Its window has to be in front twice in a row. It loads in between, and the system can come
	// up with a question of its own.
	var w aim
	for start := time.Now(); ; time.Sleep(time.Second) {
		now, _ := s.camera.front("")
		its := now.id != was.id && now.app == a.app
		if its && now.id == w.id {
			break
		}
		if time.Since(start) > 30*time.Second {
			if m := screenAt(image.Rectangle{}); m != nil {
				keepPicture(t, out+"-screen.png", m)
			}
			t.Skipf("its window did not stay in front, where there is %q", now.app)
		}
		if w = now; its {
			time.Sleep(4 * time.Second)
		} else {
			raise(a.app, was)
		}
	}
	defer shut(w)

	start := time.Now()
	first, err := s.snap(aim{})
	if err != nil {
		t.Fatal(err)
	}
	rested := time.Since(start)
	// What the screen shows is looked at before the theme goes back again.
	on := map[bool]*image.NRGBA{first.dark: screenAt(placeOf(first.of))}
	swap := s.camera.setDark
	s.camera.setDark = func(dark bool) error {
		if dark == first.dark {
			on[!dark] = screenAt(placeOf(first.of))
		}
		return swap(dark)
	}
	start = time.Now()
	second, err := s.swapped(first)
	if err != nil {
		t.Fatal(err)
	}
	away := time.Since(start)
	s.returned(first)
	t.Logf("a step of a clip takes %v", (rested + time.Since(start)).Round(time.Millisecond))
	p, q := first.pic, second.pic
	l := document.Alike(p, q)
	t.Logf("%s: %d × %d and %d × %d, with the other theme for %v; of %d squares %d are unlike, %d turned and %d moved, in %v", first.of.app,
		p.W, p.H, q.W, q.H, away.Round(time.Millisecond), l.Drawn, l.Unlike, l.Turned, l.Moved, l.Places)
	for _, c := range []shot{first, second} {
		name := out + map[bool]string{false: "-light", true: "-dark"}[c.dark]
		keepPicture(t, name+".png", c.pic.Show())
		if m := on[c.dark]; m != nil {
			t.Logf("%s: %.2f %% is not as on the screen", filepath.Base(name), 100*otherThan(c.pic, m, 3))
			keepPicture(t, name+"-screen.png", m)
		}
		if len(l.Places) > 0 {
			keepPicture(t, name+"-marked.png", markedAt(c.pic.Show(), l.Places))
		}
	}
	s.camera.setDark = swap
	for range 4 {
		swapAgain(t, s, first)
	}
	if why := cannotPress(); why != "" {
		t.Skip(why)
	}
	filmApp(t, first.of, !document.Steady(p, q), out)
}

// swapAgain takes a window in the other theme once more, and says when that changed after the swap. It
// looks at it again before the theme goes back: a picture is not to be of a window that still fades.
func swapAgain(t *testing.T, s *studio, first shot) {
	was, start, changed := s.camera, time.Time{}, []int64{}
	defer func() { s.camera = was }()
	var last, late *document.Picture
	s.camera.take = func(of aim) (*document.Picture, error) {
		p, err := was.take(of)
		if err == nil && last != nil && !last.Equal(p) {
			changed = append(changed, time.Since(start).Milliseconds())
		}
		last = p
		return p, err
	}
	s.camera.setDark = func(dark bool) error {
		if dark == first.dark {
			took := time.Since(start).Milliseconds()
			time.Sleep(700 * time.Millisecond)
			late, _ = was.take(first.of)
			t.Logf("it changed %v ms after the swap, and was taken after %d ms", changed, took)
		}
		defer func() { start = time.Now() }()
		return was.setDark(dark)
	}
	c, err := s.swapped(first)
	if err != nil || late == nil {
		t.Errorf("the theme could not be swapped again: %v", err)
		return
	}
	if gone := 100 * otherThan(c.pic, late.Show(), 3); gone > 0 {
		t.Logf("%.2f %% changed after that", gone)
		if gone > 10 {
			t.Error("so it was taken too early")
		}
	}
	s.returned(first)
}

// filmApp records a window in both themes, if it has both, while the pointer goes over what is in it.
// Then it has the pointer there again, takes the window in both, and says how far off the theme is
// that was worked out.
func filmApp(t *testing.T, of aim, both bool, out string) {
	b, at := newBench(t), placeOf(of)
	b.camera = newCamera(systemIsDark, nil)
	over := func(down float64) {
		hover(image.Pt((at.Min.X+at.Max.X)/2, at.Min.Y+int(down*float64(at.Dy()))))
		time.Sleep(500 * time.Millisecond)
	}
	leave := func() { // to where nothing is under it, and then to the left of the window, or above it
		over(.95)
		beside := image.Pt(at.Min.X/2, at.Min.Y+at.Dy()/2)
		if at.Min.X < 10 {
			beside = image.Pt(at.Min.X+at.Dx()/2, at.Min.Y/2)
		}
		hover(beside)
		time.Sleep(300 * time.Millisecond)
	}
	leave()
	start := time.Now()
	b.record(plan{of: of, in: inBoth})
	b.until("it records", b.films)
	began := time.Since(start)
	for _, down := range []float64{.52, .58, .64} {
		over(down)
	}
	leave()
	start = time.Now()
	b.endRecording()
	said := b.told()
	ended, rec := time.Since(start), 0
	if len(b.now.Images) != 1 || (len(b.now.Modes) == 2) != both {
		t.Errorf("a clip in both, of a window that has both: %v. It says %q, and there are %d images in %v", both, said, len(b.now.Images), b.now.Modes)
		return
	}
	if !both {
		t.Logf("a clip in both: %s", said)
		return
	}
	over(.58)
	first, err := b.snap(of)
	if err != nil {
		t.Fatal(err)
	}
	second, err := b.swapped(first)
	if err != nil {
		t.Fatal(err)
	}
	if first.dark {
		rec = 1
	}
	frames := []document.Frame{{Pics: b.now.Images[0].Pics}}
	if c := b.lines.clip; c != nil {
		frames = c.Frames
	}
	best, near := frames[0].Pics, 2.
	for _, f := range frames { // the one with the pointer in the same place
		if d := otherThan(f.Pics[rec].Bare(), first.pic.Show(), 3); d < near {
			best, near = f.Pics, d
		}
	}
	other, real, guessed := best[1-rec].Bare(), second.pic.Show(), 0
	for _, g := range other.Tints() {
		guessed += g.Pixels
	}
	wrong := 100 * otherThan(other, real, 40)
	t.Logf("a clip in both: %s It began after %v, and was there %v after its end, with %d frames. With the pointer in it %.2f %% are not as they were recorded. "+
		"In the other theme %.2f %% are a guess, %.2f %% are a bit off, and %.2f %% plainly wrong", said, began.Round(time.Millisecond), ended.Round(time.Millisecond),
		len(frames), 100*near, 100*float64(guessed)/float64(other.W*other.H), 100*otherThan(other, real, 3), wrong)
	if wrong > 10 {
		t.Error("that is too much for a pointer")
	}
	keepPicture(t, out+"-clip.png", best[rec].Bare().Show())
	keepPicture(t, out+"-clip-worked-out.png", other.Show())
	keepPicture(t, out+"-clip-real.png", real)
}

func keepPicture(t *testing.T, path string, m image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, m); err != nil {
		t.Error(err)
	}
	if err := f.Close(); err != nil {
		t.Error(err)
	}
}

// otherThan is the share of a picture of a window that is not as the screen shows it, or as another
// picture has it: it is off by more than by. The screen has the desktop behind the corners, and where
// something shines through.
func otherThan(p *document.Picture, m *image.NRGBA, by int) float64 {
	if m.Rect.Dx() != p.W || m.Rect.Dy() != p.H {
		return 1
	}
	other, pix := 0, p.Pix()
	for i := 0; i < len(pix); i += 4 {
		for c, v := range pix[i : i+3] {
			if d := int(v) - int(m.Pix[i+c]); d < -by || d > by { // its colours are those of the screen
				other++
				break
			}
		}
	}
	return float64(other) / float64(p.W*p.H)
}

// markedAt is a picture with a line around some places.
func markedAt(m *image.NRGBA, places []image.Rectangle) *image.NRGBA {
	out := image.NewNRGBA(m.Rect)
	draw.Draw(out, m.Rect, m, m.Rect.Min, draw.Src)
	for _, r := range places {
		for _, line := range []image.Rectangle{
			image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+2), image.Rect(r.Min.X, r.Max.Y-2, r.Max.X, r.Max.Y),
			image.Rect(r.Min.X, r.Min.Y, r.Min.X+2, r.Max.Y), image.Rect(r.Max.X-2, r.Min.Y, r.Max.X, r.Max.Y),
		} {
			draw.Draw(out, line, image.NewUniform(color.NRGBA{255, 0, 140, 255}), image.Point{}, draw.Src)
		}
	}
	return out
}

const appPage = `<!doctype html><meta charset="utf-8"><title>Orders</title>
<meta name="color-scheme" content="light dark">
<style>
:root{--back:#f6f7fb;--card:#fff;--ink:#1f2733;--soft:#667085;--line:#e3e7ef;--hi:#3b6cf6;--over:#e4ecff}
@media(prefers-color-scheme:dark){:root{--back:#0f131a;--card:#181e28;--ink:#e8ecf4;--soft:#98a2b3;--line:#283040;--hi:#7aa2ff;--over:#24345c}}
body{margin:0;background:var(--back);color:var(--ink);font:15px sans-serif}
header{display:flex;gap:24px;padding:16px 24px;border-bottom:1px solid var(--line);background:var(--card)}
header b{color:var(--hi)}
main{padding:24px;display:grid;grid-template-columns:1fr 1fr 1fr;gap:16px}
div{background:var(--card);border:1px solid var(--line);border-radius:10px;padding:16px}
h3{margin:0 0 6px;font-size:14px;color:var(--soft)}p{margin:0;font-size:26px}
table{grid-column:1/4;width:100%;border-collapse:collapse;background:var(--card);border:1px solid var(--line)}
td,th{padding:9px 14px;text-align:left;border-top:1px solid var(--line)}
tr:hover{background:var(--over)}
input{grid-column:1/4;font:inherit;padding:10px;background:var(--card);color:var(--ink);border:1px solid var(--line);border-radius:8px}
</style>
<header><b>Cauldron</b><span>Orders</span><span>Customers</span><span>Reports</span></header>
<main><div><h3>Today</h3><p>128</p></div><div><h3>Open</h3><p>17</p></div><div><h3>Returns</h3><p>3</p></div>
<input placeholder="Search orders">
<table><tr><th>Order<th>Customer<th>State<tr><td>4711<td>Ada<td>Sent<tr><td>4712<td>Grace<td>Packed<tr><td>4713<td>Alan<td>Open</table></main>`
