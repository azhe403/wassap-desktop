package tray

import (
	"log"

	"github.com/godbus/dbus/v5"
)

// itemPath is where fyne.io/systray exports the icon.
const itemPath = "/StatusNotifierItem"

// keepRegistered announces the icon again whenever a tray host appears, for
// example when the GNOME extension restarts after the screen was locked. The
// library tries this too, but its loop ends at the first unrelated signal on
// the shared bus. The returned function stops watching.
func keepRegistered(shared *dbus.Conn) (func(), error) {
	// A connection of its own receives only the signals asked for here.
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	if err := conn.AddMatchSignal(
		dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, watcherName),
	); err != nil {
		conn.Close()
		return nil, err
	}
	signals := make(chan *dbus.Signal, 8)
	conn.Signal(signals)
	go func() {
		for sig := range signals {
			if sig.Name != "org.freedesktop.DBus.NameOwnerChanged" || len(sig.Body) != 3 {
				continue
			}
			if owner, _ := sig.Body[2].(string); owner == "" {
				continue
			}
			// The host identifies the icon by the sender, so use its connection.
			if err := shared.Object(watcherName, watcherPath).Call(watcherName+".RegisterStatusNotifierItem", 0, itemPath).Err; err != nil {
				log.Printf("tray: cannot register the icon again: %v", err)
			}
		}
	}()
	return func() { conn.Close() }, nil
}
