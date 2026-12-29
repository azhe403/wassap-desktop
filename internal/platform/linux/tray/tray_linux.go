// Package tray shows the Linux tray icon as a StatusNotifierItem over D-Bus.
//
// It is the counterpart of internal/platform/windows/tray. Desktops without a
// StatusNotifier host (plain GNOME without the AppIndicator extension) show no
// icon; Ready reports false there, so the window is never hidden with no way
// back.
package tray

import (
	"context"
	"log"
	"sync"
	"time"

	"fyne.io/systray"
	"github.com/godbus/dbus/v5"
)

const (
	watcherName = "org.kde.StatusNotifierWatcher"
	watcherPath = "/StatusNotifierWatcher"
	// probeTimeout bounds how long closing the window waits for the desktop.
	probeTimeout = time.Second
)

// Hooks are the app actions behind the tray icon and its menu.
type Hooks struct {
	// Open and Settings get the activation token of the click, or "".
	Open     func(token string)
	Settings func(token string)
	Quit     func()
}

// Controller owns the tray icon. The underlying library keeps global state, so
// only one Controller per process may be set up.
type Controller struct {
	hooks Hooks

	mu      sync.Mutex
	icon    []byte
	token   string
	started bool
	stop    func()
}

// NewController returns a Controller that has no icon on screen yet.
func NewController(hooks Hooks) *Controller { return &Controller{hooks: hooks} }

// SetIcon sets the PNG shown in the tray. Call it before Setup.
func (c *Controller) SetIcon(png []byte) {
	c.mu.Lock()
	c.icon = scaleIcon(png)
	c.mu.Unlock()
}

// Setup creates the tray icon. The argument is the Windows owner window and is
// unused. Calling it again does nothing.
func (c *Controller) Setup(uintptr) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started {
		return
	}
	// Without a session bus the library only logs, so check here.
	conn, err := dbus.SessionBus()
	if err != nil {
		log.Printf("tray: no session bus: %v", err)
		return
	}
	icon := c.icon
	start, stop := systray.RunWithExternalLoop(func() { c.build(icon) }, nil)
	start()
	if err := (item{c}).export(conn); err != nil {
		log.Printf("tray: the window cannot be raised from the tray: %v", err)
	}
	unwatch, err := keepRegistered(conn)
	if err != nil {
		log.Printf("tray: the icon will not return if the tray restarts: %v", err)
		unwatch = func() {}
	}
	c.started, c.stop = true, func() {
		unwatch()
		stop()
	}
}

// build fills in the icon and menu once the library is ready.
func (c *Controller) build(icon []byte) {
	if len(icon) > 0 {
		systray.SetIcon(icon)
	}
	systray.SetTitle("Wassap Desktop")
	systray.SetTooltip("Wassap Desktop")

	open := systray.AddMenuItem("Open Wassap", "")
	settings := systray.AddMenuItem("Settings", "")
	systray.AddSeparator()
	quit := systray.AddMenuItem("Quit", "")
	go func() {
		for {
			select {
			case <-open.ClickedCh:
				c.hooks.Open(c.takeToken())
			case <-settings.ClickedCh:
				c.hooks.Settings(c.takeToken())
			case <-quit.ClickedCh:
				c.hooks.Quit()
			}
		}
	}()
}

// Remove takes the icon off the tray.
func (c *Controller) Remove() {
	c.mu.Lock()
	stop := c.stop
	c.stop = nil
	c.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// Ready reports whether the desktop is showing tray icons right now. It is
// asked every time, because the extension that shows them can be turned off.
func (c *Controller) Ready() bool {
	c.mu.Lock()
	running := c.stop != nil
	c.mu.Unlock()
	if !running {
		return false
	}
	conn, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	var registered dbus.Variant
	err = conn.Object(watcherName, watcherPath).CallWithContext(ctx,
		"org.freedesktop.DBus.Properties.Get", 0, watcherName, "IsStatusNotifierHostRegistered").Store(&registered)
	if err != nil {
		return false
	}
	shown, _ := registered.Value().(bool)
	return shown
}
