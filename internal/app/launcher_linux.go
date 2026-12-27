package app

import (
	"log"
	"os"
	"path/filepath"

	"wassap-desktop/internal/platform/linux/desktopentry"
)

// WindowAppID names the app's windows to the desktop.
const WindowAppID = desktopentry.AppID

// InstallLauncher adds the running executable to the application list.
func InstallLauncher(icon []byte) {
	exe, err := os.Executable()
	if err != nil {
		log.Printf("launcher: %v", err)
		return
	}
	dataHome := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(dataHome) {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Printf("launcher: %v", err)
			return
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	if err := desktopentry.Install(dataHome, exe, icon); err != nil {
		log.Printf("launcher: %v", err)
	}
}
