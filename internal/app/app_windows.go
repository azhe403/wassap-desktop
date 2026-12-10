//go:build windows

package app

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"wassap-desktop/internal/appdirs"
	"wassap-desktop/internal/browser"
	"wassap-desktop/internal/config"
	"wassap-desktop/internal/platform/windows/oslock"
	webview2 "wassap-desktop/internal/platform/windows/webview2"
	"wassap-desktop/internal/platform/windows/webview2/inspector"
	"wassap-desktop/internal/storage"
)

// sidebarWidthPx must match the frontend's --sidebar-width CSS value.
const sidebarWidthPx = 68

// titleBarHeightPx must match the frontend's --titlebar-height CSS value.
const titleBarHeightPx = 36

// titleBarHeightPhysical converts the CSS-pixel title bar height to the
// physical pixels Win32 child-window geometry uses. Unknown DPI falls back to
// 96 (100%).
func titleBarHeightPhysical(dpi uint32) int {
	if dpi == 0 {
		dpi = 96
	}
	return (titleBarHeightPx*int(dpi) + 48) / 96
}

var (
	u32                 = syscall.NewLazyDLL("user32.dll")
	procEnumWindows     = u32.NewProc("EnumWindows")
	procGetWindowPID    = u32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible = u32.NewProc("IsWindowVisible")
	procGetClientRect   = u32.NewProc("GetClientRect")
)

// findMainWindowHWND returns the visible top-level window of this process with
// the largest client area. Picking by size avoids matching WebView2's helper
// windows, which are visible but have no client area.
func findMainWindowHWND(timeout time.Duration) uintptr {
	currentPid := uint32(os.Getpid())
	deadline := time.Now().Add(timeout)
	for {
		var best uintptr
		bestArea := 0
		cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
			var pid uint32
			procGetWindowPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			if pid != currentPid {
				return 1
			}
			if vis, _, _ := procIsWindowVisible.Call(hwnd); vis == 0 {
				return 1
			}
			var clientRect struct {
				Left, Top, Right, Bottom int32
			}
			procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&clientRect)))
			area := int(clientRect.Right) * int(clientRect.Bottom)
			if area > bestArea {
				bestArea = area
				best = hwnd
			}
			return 1
		})
		procEnumWindows.Call(cb, 0)
		if best != 0 && bestArea > 0 {
			return best
		}
		if time.Now().After(deadline) {
			return 0
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// wirePlatformNotifications connects the session host's notification click
// hook to the app's onNotificationActivate, so clicking a desktop notification
// from any account restores the window and switches to it.
func (a *App) wirePlatformNotifications() {
	if h, ok := a.host.(*webview2.Host); ok {
		h.OnNotificationClick = func(id browser.ProfileID) {
			a.onNotificationActivate(string(id))
		}
	}
}

// attachMainWindow runs at startup and attaches the host to the main window once it is visible.
func (a *App) attachMainWindow() {
	if a.host == nil {
		return
	}
	go func() {
		hwnd := findMainWindowHWND(15 * time.Second)
		if hwnd == 0 {
			log.Printf("webview2: main window not found within 15s; sessions will open as top-level windows")
			return
		}
		a.attachParent(hwnd)

		a.tray.Setup(hwnd)
	}()
}

// attachParent hands the main window to the host, deriving the title-bar
// height from the window's current DPI.
func (a *App) attachParent(hwnd uintptr) {
	h, ok := a.host.(*webview2.Host)
	if !ok {
		return
	}
	dpi, _, _ := pmGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		dpi = 96
	}
	h.SetParentWindow(hwnd, sidebarWidthPx, titleBarHeightPhysical(uint32(dpi)))
	log.Printf("webview2: attached main window handle %d", hwnd)
}

// syncChromeMetrics re-samples the DPI after a resize. WM_DPICHANGED never
// reaches our subclass (it is not installed), so a move to another-DPI monitor
// is caught here and the child layout is re-attached with the new title-bar
// height.
func (a *App) syncChromeMetrics() {
	h, ok := a.host.(*webview2.Host)
	if !ok {
		return
	}
	hwnd, _, contentTop := h.ParentLayout()
	if hwnd == 0 {
		return
	}
	dpi, _, _ := pmGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		dpi = 96
	}
	if titleBarHeightPhysical(uint32(dpi)) != contentTop {
		a.attachParent(hwnd)
	}
}

// ensureMainWindow blocks until the parent is attached; called before opening a session.
func (a *App) ensureMainWindow() {
	if h, ok := a.host.(*webview2.Host); ok {
		if hwnd, _, _ := h.ParentLayout(); hwnd != 0 {
			// The window is attached but the tray may never have been registered
			// (attachMainWindow's probe times out silently); give it a retry.
			a.retryTraySetup(hwnd)
			return
		}
	}
	hwnd := findMainWindowHWND(5 * time.Second)
	if hwnd == 0 {
		log.Printf("webview2: main window not found; opening session as top-level fallback")
		return
	}
	a.attachParent(hwnd)
	a.retryTraySetup(hwnd)
}

func initPlatform(dirs appdirs.Dirs) (*browser.Manager, HostController, browser.Inspector) {
	layout := browser.NewLayout(dirs.Data)
	host := webview2.NewHost("Wassap Desktop", whatsappURL)
	// Map profile ids to account display names (accounts.json) so sessions
	// can tag notifications with the originating account. Best effort: a
	// missing file or read error just means raw ids are used.
	if repo, err := storage.NewJSONAccountRepository(filepath.Join(dirs.Data, "accounts.json")); err == nil {
		if accounts, err := repo.List(); err == nil {
			names := make(map[browser.ProfileID]string, len(accounts))
			for _, acct := range accounts {
				names[browser.ProfileID(acct.ID)] = acct.Name
			}
			host.SetDisplayNames(names)
			log.Printf("webview2: notification labels loaded for %d accounts", len(names))
		} else {
			log.Printf("webview2: cannot read accounts for notification labels: %v", err)
		}
	}
	insp := inspector.New(layout)

	deps := browser.ManagerDeps{
		Layout:    layout,
		Applier:   browser.NewDiskApplier(),
		Opener:    host,
		Inspector: insp,
		Lock:      oslock.Lock,
	}
	manager := browser.NewManager(deps)
	return manager, host, insp
}

// consoleProfileID names the WebView2 profile behind the REST API console
// window. It is a standalone top-level window, separate from the WhatsApp
// account sessions.
const consoleProfileID = browser.ProfileID("rest-api-console")

var (
	consoleMu      sync.Mutex
	consoleHost    *webview2.Host
	consoleOpening bool
)

// OpenConsoleWindow shows the REST API console in its own app window - a
// separate top-level WebView2 window, not the system browser. Calling it again
// while that window is open does nothing.
func (a *App) OpenConsoleWindow() error {
	port := config.DefaultHTTPPort
	if a.configStore != nil {
		if p, err := a.configStore.GetHTTPPort(); err == nil {
			port = p
		}
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)

	consoleMu.Lock()
	if consoleOpening {
		consoleMu.Unlock()
		return nil
	}
	if consoleHost != nil && consoleHost.SessionCount() > 0 {
		consoleMu.Unlock()
		return nil
	}
	// A fresh host per window: the previous one is fully torn down by the time
	// its session count drops to zero, and a new host avoids mutating the
	// closing host's start URL.
	host := webview2.NewHost("Wassap REST API Console", url)
	host.Bounds = webview2.Rect{X: 160, Y: 120, Width: 1000, Height: 780}
	consoleHost = host
	consoleOpening = true
	consoleMu.Unlock()

	go func() {
		defer func() {
			consoleMu.Lock()
			consoleOpening = false
			consoleMu.Unlock()
		}()
		if _, err := host.OpenProfile(consoleProfileID, browser.Probe{
			Path:   filepath.Join(a.dirs.Data, "console-webview"),
			Exited: true,
		}); err != nil {
			log.Printf("console: cannot open window: %v", err)
		}
	}()
	return nil
}

// closeConsoleWindow tears the console window down on app shutdown.
func (a *App) closeConsoleWindow() {
	consoleMu.Lock()
	host := consoleHost
	consoleHost = nil
	consoleMu.Unlock()
	if host != nil {
		_ = host.CloseAll()
	}
}
