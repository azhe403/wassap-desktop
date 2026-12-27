// Package desktopentry adds the app to the desktop's application list. On
// Wayland this is also the only way to give its windows an icon: the desktop
// looks up a .desktop file named after the window's application id.
package desktopentry

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AppID is the application id of the app's windows. The launcher file must be
// named after it.
const AppID = "io.github.azhe403.WassapDesktop"

// Install writes the launcher for exe and its PNG icon below dataHome
// (normally ~/.local/share). A launcher that already starts exe is left alone,
// so the user's own edits to it survive.
func Install(dataHome, exe string, icon []byte) error {
	iconPath := filepath.Join(dataHome, "icons", "hicolor", "512x512", "apps", AppID+".png")
	if old, err := os.ReadFile(iconPath); err != nil || !bytes.Equal(old, icon) {
		if err := write(iconPath, icon); err != nil {
			return fmt.Errorf("desktopentry: %w", err)
		}
	}

	// TryExec hides the launcher once the executable is deleted.
	start := "TryExec=" + escape(exe) + "\nExec=" + escape(quote(exe)) + "\n"
	path := filepath.Join(dataHome, "applications", AppID+".desktop")
	if old, err := os.ReadFile(path); err == nil && strings.Contains(string(old), start) {
		return nil
	}
	entry := `[Desktop Entry]
Type=Application
Name=Wassap Desktop
Comment=WhatsApp with multiple accounts
` + start + `Icon=` + escape(iconPath) + `
StartupWMClass=` + AppID + `
Categories=Network;InstantMessaging;
`
	if err := write(path, []byte(entry)); err != nil {
		return fmt.Errorf("desktopentry: %w", err)
	}
	return nil
}

// quote makes path a single argument of an Exec line.
func quote(path string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`, `%`, `%%`).Replace(path) + `"`
}

// escape encodes a string value of a .desktop file.
func escape(value string) string {
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`).Replace(value)
}

// write replaces path in one step: the desktop watches these folders and must
// not read a half-written file.
func write(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
