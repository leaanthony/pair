package main

import (
	"bufio"
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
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

	file := filepath.Join(t.TempDir(), "a picture.png")
	for _, tc := range []struct {
		name   string
		answer func(d *desktop, asked dbus.ObjectPath)
		want   string // the error
	}{
		{"a picture", func(d *desktop, asked dbus.ObjectPath) {
			d.says("/org/freedesktop/portal/desktop/request/another/1", 1, nil) // of another app
			d.says(asked, 0, map[string]dbus.Variant{"uri": dbus.MakeVariant("file://" + strings.ReplaceAll(file, " ", "%20"))})
		}, ""},
		{"cancelled", func(d *desktop, asked dbus.ObjectPath) { d.says(asked, 1, nil) }, errNever.Error()},
		{"ended with its dialog open", func(d *desktop, _ dbus.ObjectPath) { time.Sleep(50 * time.Millisecond); d.bus.Close() }, "the desktop gave no answer"},
	} {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 40, 30))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		bus, err := dbus.ConnectSessionBus()
		if err != nil {
			t.Fatal(err)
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
		if _, err := os.Stat(file); tc.want == "" && err == nil {
			t.Errorf("%s: the desktop's file is still there", tc.name)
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
