//go:build !windows

package app

import (
	"wassap-desktop/internal/config"
)

// startGeometryPolling is a no-op off Windows. Linux reports size changes
// through GTK signals instead (app_linux.go); macOS keeps no geometry yet.
// done is closed immediately so callers can wait on it.
func startGeometryPolling(stop <-chan struct{}, done chan struct{}, onSample func(x, y, w, h int, maximised bool), restore *config.WindowState) {
	close(done)
}
