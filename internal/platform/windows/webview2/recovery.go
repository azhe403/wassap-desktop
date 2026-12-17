//go:build windows

package webview2

import (
	"fmt"
	"log"
	"time"
)

// Automatic page recovery.
//
// A WhatsApp session can end up blank without any process dying: the page's
// connection drops and the view stays empty, which the user used to fix by
// right-clicking the webview and choosing Refresh. The app's watchdog probes
// each session's page; this file reloads an unhealthy one with bounded retries
// so a page that cannot load never becomes a reload loop.
const (
	// maxRecoverAttempts caps consecutive automatic reloads per session; a
	// healthy page resets the count.
	maxRecoverAttempts = 3
	// recoverBackoffMin is the wait after the first reload; it doubles per
	// attempt up to recoverBackoffMax.
	recoverBackoffMin = 30 * time.Second
	recoverBackoffMax = 4 * time.Minute
)

// healthProbeScript asks the page whether it still has content and reports
// back through the WebView2 message channel (handled with the other page
// messages in wireNotificationClickMessage). A page that is still loading
// counts as healthy: the watchdog must never reload a navigation in flight.
// textContent (not innerText) keeps the probe cheap on WhatsApp's large DOM.
const healthProbeScript = `(function () {
    try {
        var rs = document.readyState;
        var body = document.body;
        var text = body ? (body.textContent || '').trim() : '';
        var hasContent = !!body && (body.childElementCount > 0 || text.length > 0);
        var ok = rs !== 'complete' || hasContent;
        if (window.chrome && window.chrome.webview) {
            window.chrome.webview.postMessage(JSON.stringify({ kind: 'health', values: { ok: ok, readyState: rs } }));
        }
    } catch (e) {
        try {
            window.chrome.webview.postMessage(JSON.stringify({ kind: 'health', values: { ok: false, readyState: 'error', error: String(e) } }));
        } catch (_) {}
    }
})();`

// ProbeHealth asks every open session's page for a health report.
func (h *Host) ProbeHealth() {
	for s := range h.sessionsSnapshot() {
		_ = s.evalScript(healthProbeScript)
	}
}

// recoverLimiter decides when a session may be reloaded again. It is guarded
// by Session.recoverMu; not safe for concurrent use by itself.
type recoverLimiter struct {
	attempts  int
	notBefore time.Time
}

// allow reports whether a reload may run now; if so it reserves the attempt
// and its backoff window.
func (l *recoverLimiter) allow(now time.Time) (attempt int, ok bool) {
	if l.attempts >= maxRecoverAttempts || now.Before(l.notBefore) {
		return l.attempts, false
	}
	l.attempts++
	backoff := recoverBackoffMin << (l.attempts - 1)
	if backoff <= 0 || backoff > recoverBackoffMax {
		backoff = recoverBackoffMax
	}
	l.notBefore = now.Add(backoff)
	return l.attempts, true
}

// succeeded resets the limiter after a healthy page.
func (l *recoverLimiter) succeeded() {
	l.attempts = 0
	l.notBefore = time.Time{}
}

// autoRecover reloads the session's start page after a blank view or a dead
// render process. Rate-limited and capped by recoverLimiter.
func (s *Session) autoRecover(reason string) {
	if !s.Alive() {
		return
	}
	s.recoverMu.Lock()
	attempt, ok := s.recoverLimiter.allow(time.Now())
	s.recoverMu.Unlock()
	if !ok {
		log.Printf("webview2: not auto-recovering %s (%s): %d attempt(s) used", s.profile, reason, attempt)
		return
	}
	log.Printf("webview2: auto-recovering %s (%s): attempt %d/%d", s.profile, reason, attempt, maxRecoverAttempts)
	if err := s.call(func() error {
		if s.chromium == nil {
			return fmt.Errorf("webview2: session %s has no browser", s.profile)
		}
		s.chromium.Navigate(s.host.StartURL)
		return nil
	}); err != nil {
		log.Printf("webview2: auto-recover reload failed for %s: %v", s.profile, err)
	}
}

// noteHealthyPage resets the recovery limiter: the page proved it renders.
func (s *Session) noteHealthyPage() {
	s.recoverMu.Lock()
	s.recoverLimiter.succeeded()
	s.recoverMu.Unlock()
}
