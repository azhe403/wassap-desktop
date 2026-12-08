package updater

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// After an update is applied and the app restarts, the cache still describes
// the previous binary. The throttle must not suppress the first check of the
// new binary: the cached version and the running version disagree.

func TestVersionChangeBypassesThrottle(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	f := &fakeGitHub{stableJSON: stableRel, compareAheadByOf: map[string]int{"v0.2.0": 0}}
	c, cachePath, hits := newChecker(t, f, "0.2.0", "newcommit", now) // the freshly installed build

	cache := &Cache{Path: cachePath}
	if err := cache.Store(UpdateCheckCache{
		CheckedAt:       now.Add(-1 * time.Hour),
		LastAttempt:     now.Add(-1 * time.Hour),
		Channel:         "stable",
		CurrentVersion:  "0.1.0", // written by the previous build
		LatestVersion:   "v0.2.0",
		UpdateAvailable: true,
	}); err != nil {
		t.Fatal(err)
	}

	st, err := c.Check(context.Background(), Prefs{Channel: "stable"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt64(hits) == 0 {
		t.Fatal("after the binary changed, a fresh-looking cache must not suppress the check")
	}
	if st.State == StateAvailable {
		t.Errorf("state = %q: must not keep offering v0.2.0 after it is already running", st.State)
	}
}

func TestSnapshotAfterVersionChangeIsUnknown(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	f := &fakeGitHub{}
	c, cachePath, _ := newChecker(t, f, "0.2.0", "newcommit", now)

	cache := &Cache{Path: cachePath}
	if err := cache.Store(UpdateCheckCache{
		CheckedAt:       now.Add(-1 * time.Hour),
		LastAttempt:     now.Add(-1 * time.Hour),
		Channel:         "stable",
		CurrentVersion:  "0.1.0",
		LatestVersion:   "v0.2.0",
		UpdateAvailable: true,
	}); err != nil {
		t.Fatal(err)
	}

	if got := c.Snapshot(); got.State != StateUnknown {
		t.Errorf("snapshot state = %q, want unknown: stale cache from the previous binary must not paint", got.State)
	}
}

func TestSameVersionCacheStillThrottles(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	f := &fakeGitHub{stableJSON: stableRel, compareAheadByOf: map[string]int{"v0.2.0": 0}}
	c, cachePath, hits := newChecker(t, f, "0.1.0", "oldcommit", now)

	cache := &Cache{Path: cachePath}
	if err := cache.Store(UpdateCheckCache{
		CheckedAt:      now.Add(-1 * time.Hour),
		LastAttempt:    now.Add(-1 * time.Hour),
		Channel:        "stable",
		CurrentVersion: "0.1.0", // same binary: throttle applies as before
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := c.Check(context.Background(), Prefs{Channel: "stable"}, false); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt64(hits); got != 0 {
		t.Errorf("same-version fresh cache must skip the network, made %d requests", got)
	}
}

func TestEmptyCachedVersionDoesNotInvalidate(t *testing.T) {
	// Old cache files (before CurrentVersion existed) stay throttled.
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	f := &fakeGitHub{stableJSON: stableRel, compareAheadByOf: map[string]int{"v0.2.0": 0}}
	c, cachePath, hits := newChecker(t, f, "0.2.0", "newcommit", now)

	cache := &Cache{Path: cachePath}
	if err := cache.Store(UpdateCheckCache{CheckedAt: now.Add(-time.Hour), LastAttempt: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}

	if _, err := c.Check(context.Background(), Prefs{Channel: "stable"}, false); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt64(hits); got != 0 {
		t.Errorf("a cache without a recorded version must stay throttled, made %d requests", got)
	}
}
