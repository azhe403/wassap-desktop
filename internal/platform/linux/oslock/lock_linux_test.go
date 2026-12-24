package oslock

import (
	"errors"
	"path/filepath"
	"testing"

	"wassap-desktop/internal/browser"
)

func TestLockIsExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p", "profile.lock")
	first, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(path); !errors.Is(err, browser.ErrProfileBusy) {
		t.Fatalf("second Lock = %v, want ErrProfileBusy", err)
	}
	if err := first.Unlock(); err != nil {
		t.Fatal(err)
	}
	again, err := Lock(path)
	if err != nil {
		t.Fatalf("Lock after Unlock: %v", err)
	}
	_ = again.Unlock()
}
