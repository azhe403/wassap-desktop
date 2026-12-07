//go:build windows

package webview2

import (
	"testing"

	"wassap-desktop/internal/browser"
)

func TestHostEvalOneMissingSession(t *testing.T) {
	h := NewHost("test", "https://web.whatsapp.com")
	if err := h.EvalOne(browser.ProfileID("missing"), "1"); err == nil {
		t.Fatal("want error for missing session")
	}
}

func TestHostSessionByID(t *testing.T) {
	h := NewHost("test", "https://web.whatsapp.com")
	s := &Session{host: h, profile: browser.ProfileID("acc1")}
	h.sessions[s] = struct{}{}
	if got := h.sessionByID(browser.ProfileID("acc1")); got != s {
		t.Fatalf("want session acc1, got %v", got)
	}
	if got := h.sessionByID(browser.ProfileID("nope")); got != nil {
		t.Fatalf("want nil, got %v", got)
	}
	// A session that exists but is not alive cannot deliver the script;
	// EvalOne must say so instead of pretending it was queued (which would
	// turn a dead session into a 10s wait and a 504 at the HTTP layer).
	if err := h.EvalOne(browser.ProfileID("acc1"), "void 0"); err == nil {
		t.Fatal("want error for a not-alive session")
	}
}

func TestHostSendResultDelegate(t *testing.T) {
	h := NewHost("test", "https://web.whatsapp.com")
	if h.sendResultHook() != nil {
		t.Fatal("want nil hook before SetSendResultDelegate")
	}
	called := false
	h.SetSendResultDelegate(func(browser.ProfileID, string, bool, string, string) { called = true })
	hook := h.sendResultHook()
	if hook == nil {
		t.Fatal("want hook after SetSendResultDelegate")
	}
	hook(browser.ProfileID("acc1"), "req1", true, "", "Chat")
	if !called {
		t.Fatal("hook was not called")
	}
}
