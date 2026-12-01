package main

import "github.com/godbus/dbus/v5"

// hasTrayHost reports whether the desktop shows tray icons. GNOME without
// the AppIndicator extension has no StatusNotifierItem host.
func hasTrayHost() bool {
	conn, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	var owned bool
	err = conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&owned)
	return err == nil && owned
}
