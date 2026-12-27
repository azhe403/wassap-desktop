//go:build !linux

package app

// WindowAppID is only used on Linux.
const WindowAppID = ""

// InstallLauncher is a no-op: other systems read the icon from the app itself.
func InstallLauncher(icon []byte) {}
