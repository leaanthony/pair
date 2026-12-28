package main

import (
	"github.com/godbus/dbus/v5"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// hasTray asks whether the desktop shows icons for apps. Most do. GNOME does with an
// extension, which Ubuntu has.
func hasTray() bool {
	bus, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	var there bool
	err = bus.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&there)
	return err == nil && there
}

const (
	canLogin   = false // a window has nothing in it before it was shown once, and the app would do nothing
	toastStyle = 0
)

func lift(*application.WebviewWindow) {}
