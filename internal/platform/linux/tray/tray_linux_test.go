package tray

import (
	"bytes"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
)

func TestScaleIcon(t *testing.T) {
	data, err := os.ReadFile("../../../../build/appicon.png")
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(scaleIcon(data)))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds(); got.Dx() != iconSize || got.Dy() != iconSize {
		t.Fatalf("icon is %v, want %d square", got, iconSize)
	}
	if string(scaleIcon([]byte("not a png"))) != "not a png" {
		t.Fatal("unreadable input must be returned unchanged")
	}
}

type fakeWatcher struct{ registered chan string }

func (w fakeWatcher) RegisterStatusNotifierItem(service string) *dbus.Error {
	w.registered <- service
	return nil
}

// Needs a bus without a desktop on it: run under dbus-run-session.
func TestControllerFollowsTheTrayHost(t *testing.T) {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Skip("no session bus")
	}
	host, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Skip(err)
	}
	defer host.Close()
	var taken bool
	if err := host.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, watcherName).Store(&taken); err != nil || taken {
		t.Skip("a tray host is already running on this bus")
	}

	c := NewController(Hooks{Open: func(string) {}, Settings: func(string) {}, Quit: func() {}})
	if c.Ready() {
		t.Fatal("ready before Setup")
	}
	c.Setup(0)
	defer c.Remove()
	if c.Ready() {
		t.Fatal("ready without a tray host")
	}

	watcher := fakeWatcher{registered: make(chan string, 4)}
	if err := host.Export(watcher, watcherPath, watcherName); err != nil {
		t.Fatal(err)
	}
	if _, err := prop.Export(host, watcherPath, prop.Map{watcherName: {
		"IsStatusNotifierHostRegistered": {Value: true},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := host.RequestName(watcherName, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}

	select {
	case <-watcher.registered:
	case <-time.After(5 * time.Second):
		t.Fatal("the icon never registered with a host that started later")
	}
	if !c.Ready() {
		t.Fatal("not ready with a tray host")
	}
	c.Remove()
	if c.Ready() {
		t.Fatal("ready after Remove")
	}
}
