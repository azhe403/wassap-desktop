//go:build windows

package webview2

import (
	"testing"
	"time"
)

// TestRecoverLimiter pins the bounded reload policy: exponential backoff
// between attempts, a hard cap, and a reset once the page is healthy.
func TestRecoverLimiter(t *testing.T) {
	var l recoverLimiter
	now := time.Unix(1000, 0)

	if attempt, ok := l.allow(now); !ok || attempt != 1 {
		t.Fatalf("first allow = (%d,%v), want (1,true)", attempt, ok)
	}
	if attempt, ok := l.allow(now.Add(29 * time.Second)); ok {
		t.Fatalf("allow inside the first backoff = (%d,true), want blocked", attempt)
	}
	if attempt, ok := l.allow(now.Add(30 * time.Second)); !ok || attempt != 2 {
		t.Fatalf("second allow = (%d,%v), want (2,true)", attempt, ok)
	}
	// After the second attempt the wait doubles to 60s (t=90s), so 89s is
	// still blocked.
	if _, ok := l.allow(now.Add(89 * time.Second)); ok {
		t.Fatal("allow inside the doubled backoff must be blocked")
	}
	if attempt, ok := l.allow(now.Add(90 * time.Second)); !ok || attempt != 3 {
		t.Fatalf("third allow = (%d,%v), want (3,true)", attempt, ok)
	}
	if attempt, ok := l.allow(now.Add(24 * time.Hour)); ok {
		t.Fatalf("allow past the cap = (%d,true), want blocked", attempt)
	}

	l.succeeded()
	if attempt, ok := l.allow(now.Add(24 * time.Hour)); !ok || attempt != 1 {
		t.Fatalf("allow after a healthy page = (%d,%v), want (1,true)", attempt, ok)
	}
}
