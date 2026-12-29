//go:build linux

package app

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"wassap-desktop/internal/appdirs"
	"wassap-desktop/internal/browser"
	"wassap-desktop/internal/config"
	"wassap-desktop/internal/platform/linux/oslock"
	"wassap-desktop/internal/platform/linux/webkitgtk"
	"wassap-desktop/internal/storage"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// sidebarWidthPx must match the frontend's --sidebar-width CSS value. GTK uses
// the same scaled pixels as CSS, so no DPI conversion applies.
const sidebarWidthPx = 68

// stubInspector reports no evidence: the inspector reads Chromium's layout.
type stubInspector struct{}

func (stubInspector) Inspect(browser.ProfileID) ([]browser.Evidence, error) { return nil, nil }

func initPlatform(dirs appdirs.Dirs) (*browser.Manager, HostController, browser.Inspector) {
	host := webkitgtk.NewHost("Wassap Desktop", whatsappURL)
	host.Label = func(id browser.ProfileID) string {
		repo, err := storage.NewJSONAccountRepository(filepath.Join(dirs.Data, "accounts.json"))
		if err != nil {
			return ""
		}
		accounts, err := repo.List()
		if err != nil {
			return ""
		}
		for _, acct := range accounts {
			if acct.ID == string(id) {
				return acct.Name
			}
		}
		return ""
	}
	insp := stubInspector{}
	manager := browser.NewManager(browser.ManagerDeps{
		Layout:    browser.NewLayout(dirs.Data),
		Applier:   browser.NewDiskApplier(),
		Opener:    host,
		Inspector: insp,
		Lock:      oslock.Lock,
	})
	return manager, host, insp
}

// attachMainWindow prepares the Wails window for sessions in the background.
func (a *App) attachMainWindow() { go a.ensureMainWindow() }

// ensureMainWindow blocks until sessions can be placed in the Wails window.
func (a *App) ensureMainWindow() {
	h, ok := a.host.(*webkitgtk.Host)
	if !ok || a.ctx == nil {
		return // no Wails window, as in tests
	}
	// Wayland does not tell a window where it is, so only the size is kept.
	h.OnWindowChange = func(width, height int, maximised bool) {
		a.noteWindowGeometry(0, 0, width, height, maximised)
	}
	var err error
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if err = h.Attach(sidebarWidthPx); err == nil {
			return
		}
	}
	log.Printf("webkitgtk: %v; sessions will open in their own windows", err)
}

// wirePlatformNotifications switches to the account whose notification was clicked.
func (a *App) wirePlatformNotifications() {
	if h, ok := a.host.(*webkitgtk.Host); ok {
		h.OnNotificationClick = func(id browser.ProfileID) { a.onNotificationActivate(string(id)) }
	}
}

func (a *App) platformBringToFront() { a.raiseWindow("") }

// raiseWindow brings the window to the front, using the activation token of the
// click that asked for it when there is one.
func (a *App) raiseWindow(token string) {
	if h, ok := a.host.(*webkitgtk.Host); ok {
		h.Present(token)
	}
}

// OpenConsoleWindow shows the REST API console in the default browser.
func (a *App) OpenConsoleWindow() error {
	if a.ctx == nil {
		return errors.New("the app is not running")
	}
	port := config.DefaultHTTPPort
	if a.configStore != nil {
		if p, err := a.configStore.GetHTTPPort(); err == nil {
			port = p
		}
	}
	wailsRuntime.BrowserOpenURL(a.ctx, fmt.Sprintf("http://127.0.0.1:%d/", port))
	return nil
}

func (a *App) closeConsoleWindow() {}
