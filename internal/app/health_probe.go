package app

import (
	"context"
	"time"
)

// healthProbeInterval is how often every open session's page is asked whether
// it still renders content. One JS eval per session per interval is cheap; the
// reload it may trigger is bounded in the WebView2 host (recovery.go).
const healthProbeInterval = 30 * time.Second

// healthProbeLoop periodically asks the open sessions' pages for a health
// report, so a silently blanked WhatsApp view recovers by itself instead of
// waiting for the user to right-click and Refresh.
func (a *App) healthProbeLoop(ctx context.Context) {
	if a.host == nil {
		return
	}
	ticker := time.NewTicker(healthProbeInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.host.ProbeHealth()
		}
	}
}
