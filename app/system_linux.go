package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// hasTray asks whether the desktop shows icons for apps. Most do. GNOME does with an
// extension, which Ubuntu has. A desktop that starts the app at login may not be ready yet.
func hasTray(wait time.Duration) bool {
	bus, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	for start := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		var there bool
		err := bus.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&there)
		if err != nil || there || time.Since(start) >= wait {
			return there
		}
	}
}

// onWayland is how Wails tells, too.
func onWayland() bool {
	switch strings.ToLower(os.Getenv("XDG_SESSION_TYPE")) {
	case "wayland":
		return true
	case "x11":
		return false
	}
	return os.Getenv("WAYLAND_DISPLAY") != ""
}

// hasHotkeys says whether apps can have keys everywhere. Under Wayland that is up to the
// desktop, and Wails doesn't say so when it has none.
func hasHotkeys() bool {
	if !onWayland() {
		return true
	}
	bus, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err = bus.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop").
		CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, "org.freedesktop.portal.GlobalShortcuts", "version").Err
	return err == nil || errors.Is(err, context.DeadlineExceeded) // one that is slow to start may have them
}

// canLogin is not for an AppImage. Wails would have the system start the program in it, which
// is there only while it runs.
var canLogin = os.Getenv("APPIMAGE") == ""

const toastStyle = 0

func lift(*application.WebviewWindow) {}
