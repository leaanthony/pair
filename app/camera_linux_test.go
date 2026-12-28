package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/leaanthony/pair/app/internal/document"
)

// desktop stands in for the one that takes pictures under Wayland.
type desktop struct {
	bus    *dbus.Conn
	answer func(d *desktop, asked dbus.ObjectPath)
}

func (d *desktop) Screenshot(_ string, options map[string]dbus.Variant, from dbus.Sender) (dbus.ObjectPath, *dbus.Error) {
	if on, _ := options["interactive"].Value().(bool); !on {
		return "", dbus.MakeFailedError(errors.New("the person has to choose"))
	}
	asked := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + strings.NewReplacer(":", "", ".", "_").Replace(string(from)) + "/1")
	go d.answer(d, asked)
	return asked, nil
}

// gnome is the version that a desktop says it has, as GNOME does.
type gnome string

func (g gnome) Get(_, _ string) (dbus.Variant, *dbus.Error) { return dbus.MakeVariant(string(g)), nil }

func (d *desktop) says(asked dbus.ObjectPath, code uint32, results map[string]dbus.Variant) {
	_ = d.bus.Emit(asked, "org.freedesktop.portal.Request.Response", code, results)
}

func TestPortalShot(t *testing.T) {
	daemon := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address")
	out, err := daemon.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := daemon.Start(); err != nil {
		t.Skip("there is no D-Bus here: ", err)
	}
	defer func() { _ = daemon.Process.Kill(); _ = daemon.Wait() }()
	address, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address))

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	folder := filepath.Join(home, "Bilder", "Bildschirmfotos")
	for _, dir := range []string{folder, filepath.Join(home, ".config")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "user-dirs.dirs"), []byte("# made by a program\nXDG_MUSIC_DIR=\"$HOME/Musik\"\nXDG_PICTURES_DIR=\"$HOME/Bilder\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	made := func(w, h int, by string) []byte { // GNOME says in a picture that it took it
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
			t.Fatal(err)
		}
		const start = 8 + 25 // the signature, and the size
		text := append([]byte("tEXt"), "Software\x00"+by...)
		chunk := append(binary.BigEndian.AppendUint32(nil, uint32(len(text)-4)), text...)
		return slices.Insert(b.Bytes(), start, binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(text))...)
	}
	file, other := filepath.Join(folder, "a picture.png"), filepath.Join(home, "Bilder", "Kamera", "a.png")
	write := func(to string, raw []byte) {
		if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), os.WriteFile(to, raw, 0o644)); err != nil {
			t.Error(err)
		}
	}
	save := func() { write(file, made(40, 30, "gnome-screenshot")) }
	is := func(d *desktop, asked dbus.ObjectPath) {
		save()
		d.says(asked, 0, map[string]dbus.Variant{"uri": dbus.MakeVariant("file://" + strings.ReplaceAll(file, " ", "%20"))})
	}
	saved := func(d *desktop, asked dbus.ObjectPath) { // when nobody waits for it any more
		d.says(asked, 2, nil)
		time.Sleep(150 * time.Millisecond)
		save()
	}
	for _, tc := range []struct {
		name   string
		answer func(d *desktop, asked dbus.ObjectPath)
		gnome  gnome
		stays  bool   // the file does
		want   string // the error
	}{
		{name: "a picture", answer: func(d *desktop, asked dbus.ObjectPath) {
			d.says("/org/freedesktop/portal/desktop/request/another/1", 1, nil) // of another app
			is(d, asked)
		}},
		{name: "cancelled", answer: func(d *desktop, asked dbus.ObjectPath) { d.says(asked, 1, nil) }, want: errNever.Error()},
		{name: "ended with its dialog open", answer: func(d *desktop, _ dbus.ObjectPath) { time.Sleep(50 * time.Millisecond); d.bus.Close() }, want: "the desktop gave no answer"},
		{name: "started for it", answer: func(d *desktop, asked dbus.ObjectPath) {
			_ = d.bus.Emit("/org/freedesktop/DBus", "org.freedesktop.DBus.NameOwnerChanged", "org.freedesktop.portal.Desktop", "", ":1.9")
			is(d, asked)
		}},
		{name: "replaced with its dialog open", answer: func(d *desktop, asked dbus.ObjectPath) {
			_ = d.bus.Emit("/org/freedesktop/DBus", "org.freedesktop.DBus.NameOwnerChanged", "org.freedesktop.portal.Desktop", ":1.5", ":1.9")
		}, want: "the desktop gave no answer"},
		{name: "a picture that GNOME keeps", answer: is, gnome: "49.1", stays: true},
		{name: "one that GNOME saves late", answer: saved, gnome: "46.2", stays: true},
		{name: "cancelled in GNOME", answer: func(d *desktop, asked dbus.ObjectPath) { d.says(asked, 2, nil) }, gnome: "46.2", want: errNever.Error()},
		{name: "cancelled in GNOME while other pictures come", answer: func(d *desktop, asked dbus.ObjectPath) {
			write(other, made(20, 20, "a camera"))
			d.says(asked, 2, nil)
			write(filepath.Join(folder, "b.png"), made(20, 20, "a painter"))
		}, gnome: "46.2", want: errNever.Error()},
		{name: "one before it in the same folder", answer: func(d *desktop, asked dbus.ObjectPath) {
			before, was := filepath.Join(folder, "0.png"), time.Now().Add(-5*time.Second)
			write(before, made(20, 20, "gnome-screenshot"))
			_ = os.Chtimes(before, was, was)
			saved(d, asked)
		}, gnome: "46.2", stays: true},
		{name: "cancelled in one that waits", answer: saved, gnome: "49.1", stays: true, want: errNever.Error()},
	} {
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		bus, err := dbus.ConnectSessionBus()
		if err != nil {
			t.Fatal(err)
		}
		if tc.gnome != "" {
			if err := bus.Export(tc.gnome, "/org/gnome/Shell", "org.freedesktop.DBus.Properties"); err != nil {
				t.Fatal(err)
			}
			if _, err := bus.RequestName("org.gnome.Shell", dbus.NameFlagDoNotQueue); err != nil {
				t.Fatal(err)
			}
		}
		if err := bus.Export(&desktop{bus: bus, answer: tc.answer}, "/org/freedesktop/portal/desktop", "org.freedesktop.portal.Screenshot"); err != nil {
			t.Fatal(err)
		}
		if _, err := bus.RequestName("org.freedesktop.portal.Desktop", dbus.NameFlagDoNotQueue); err != nil {
			t.Fatal(err)
		}
		type result struct {
			w, h int
			err  error
		}
		done := make(chan result, 1)
		go func() {
			p, err := portalShot()
			if err != nil {
				done <- result{err: err}
				return
			}
			done <- result{w: p.W, h: p.H}
		}()
		select {
		case r := <-done:
			switch {
			case tc.want == "" && (r.err != nil || r.w != 40 || r.h != 30):
				t.Errorf("%s: %d × %d, %v", tc.name, r.w, r.h, r.err)
			case tc.want != "" && (r.err == nil || r.err.Error() != tc.want):
				t.Errorf("%s: the error is %v, want %s", tc.name, r.err, tc.want)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: no answer", tc.name)
		}
		time.Sleep(200 * time.Millisecond) // for one that comes late
		if _, err := os.Stat(file); (err == nil) != tc.stays {
			t.Errorf("%s: that the desktop's file is still there is %v", tc.name, err == nil)
		}
		bus.Close()
	}
}

// A swap and the next one leave GNOME's settings as they were, whatever they were.
func TestGnomeDark(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	script := "#!/bin/sh\n[ $1 = set ] && printf %s \"$4\" > " + dir + "/$3 || echo \"'$(cat " + dir + "/$3)'\"\n"
	if err := os.WriteFile(filepath.Join(dir, "gsettings"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	was := gnomeThemes
	t.Cleanup(func() { gnomeThemes = was })
	gnomeThemes = filepath.Join(dir, "themes")
	for _, name := range []string{"Yaru", "Yaru-dark", "Lone"} {
		if err := os.MkdirAll(filepath.Join(gnomeThemes, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	set := func(is gnomeTheme) { _ = gnomeSet("color-scheme", is.scheme); _ = gnomeSet("gtk-theme", is.theme) }
	now := func() gnomeTheme { return gnomeTheme{gnomeSetting("color-scheme"), gnomeSetting("gtk-theme")} }
	for _, c := range []struct{ is, other gnomeTheme }{
		{gnomeTheme{"default", "Yaru"}, gnomeTheme{"prefer-dark", "Yaru-dark"}},
		{gnomeTheme{"prefer-light", "Yaru"}, gnomeTheme{"prefer-dark", "Yaru-dark"}},
		{gnomeTheme{"prefer-dark", "Yaru-dark"}, gnomeTheme{"default", "Yaru"}},
		{gnomeTheme{"prefer-dark", "Yaru"}, gnomeTheme{"default", "Yaru"}},
		{gnomeTheme{"default", "Lone"}, gnomeTheme{"prefer-dark", "Lone"}},
	} {
		set(c.is)
		dark := gnomeIsDark()
		for range 2 {
			if err := gnomeDark(!dark); err != nil || now() != c.other {
				t.Fatalf("%v became %v (%v), want %v", c.is, now(), err, c.other)
			}
			if err := gnomeDark(dark); err != nil || now() != c.is {
				t.Fatalf("%v came back as %v (%v)", c.is, now(), err)
			}
		}
	}
	// Someone else changed it in between.
	set(gnomeTheme{"default", "Yaru"})
	_ = gnomeDark(true)
	set(gnomeTheme{"prefer-dark", "Lone"})
	if err := gnomeDark(false); err != nil || now() != (gnomeTheme{"default", "Lone"}) {
		t.Fatalf("it is %v (%v)", now(), err)
	}
}

// GNOME has the shadow of a window in its picture, and Studio has not.
func TestFramed(t *testing.T) {
	window := func(change func(m *image.NRGBA)) *document.Picture {
		m := image.NewNRGBA(image.Rect(0, 0, 200, 160))
		for y := range 160 {
			for x := range 200 {
				off := max(30-x, x-169, 20-y, y-129, 0) // from the window
				m.SetNRGBA(x, y, color.NRGBA{A: uint8(max(0, 70-off*4))})
				corner := x+y < 53 || 199-x+y < 53
				if off == 0 && !corner {
					m.SetNRGBA(x, y, color.NRGBA{240, 240, uint8(x), 255})
				}
			}
		}
		if change != nil {
			change(m)
		}
		return document.NewPicture(200, 160, m.Pix)
	}
	fill := func(r image.Rectangle, c color.Color) func(*image.NRGBA) {
		return func(m *image.NRGBA) { draw.Draw(m, r, image.NewUniform(c), image.Point{}, draw.Src) }
	}
	for _, tc := range []struct {
		name string
		p    *document.Picture
		w, h int
	}{
		{"a window with its shadow", window(nil), 140, 110},
		{"a part of the screen", window(fill(image.Rect(0, 0, 200, 160), color.NRGBA{9, 9, 9, 255})), 200, 160},
		{"one that is seen through below its bar", window(fill(image.Rect(30, 40, 170, 130), color.NRGBA{9, 9, 9, 100})), 200, 160},
		{"one with such a side", window(fill(image.Rect(30, 20, 80, 130), color.NRGBA{9, 9, 9, 200})), 200, 160},
		{"one with a faint side", window(fill(image.Rect(30, 20, 80, 130), color.NRGBA{9, 9, 9, 100})), 200, 160},
		{"a window with nothing around it", window(func(m *image.NRGBA) {
			for i := 3; i < len(m.Pix); i += 4 {
				if m.Pix[i] < 255 {
					m.Pix[i] = 0
				}
			}
		}), 140, 110},
		{"nothing", window(fill(image.Rect(0, 0, 200, 160), color.NRGBA{})), 200, 160},
	} {
		q := framed(tc.p)
		if q.W != tc.w || q.H != tc.h {
			t.Errorf("%s is %d × %d, want %d × %d", tc.name, q.W, q.H, tc.w, tc.h)
		}
	}
	if q := framed(window(nil)); q.W == 140 && !bytes.Equal(q.Pix()[50*140*4+7*4:][:4], []byte{240, 240, 37, 255}) {
		t.Errorf("the pixel in it is %v", q.Pix()[50*140*4+7*4:][:4])
	}
}
