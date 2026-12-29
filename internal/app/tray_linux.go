package app

import (
	"log"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"wassap-desktop/internal/platform/linux/tray"
)

// newTrayBackend builds the Linux tray backend with hooks into the app.
func newTrayBackend(a *App) trayBackend {
	open := func(token string) {
		a.showFromBackground()
		a.raiseWindow(token)
	}
	return tray.NewController(tray.Hooks{
		Open: open,
		Settings: func(token string) {
			// The settings page owns the content area: hide the session first.
			if err := a.SetWebViewVisible(false); err != nil {
				log.Printf("tray: cannot hide the session: %v", err)
			}
			open(token)
			a.mu.Lock()
			ctx := a.ctx
			a.mu.Unlock()
			if ctx != nil {
				wailsRuntime.EventsEmit(ctx, "open-settings")
			}
		},
		Quit: a.quitApp,
	})
}

// StartTray puts the app's icon in the system tray.
func StartTray(a *App, icon []byte) {
	if t, ok := a.tray.(*tray.Controller); ok {
		t.SetIcon(icon)
		t.Setup(0)
	}
}
