package app

import (
	"os"
	"path/filepath"
	"testing"

	"wassap-desktop/internal/appdirs"
)

func seedCacheFile(t *testing.T, dirs appdirs.Dirs) string {
	t.Helper()
	file := filepath.Join(dirs.Cache, "updates", "app.exe")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, make([]byte, 1024), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestRunDiskGuardClearsCacheAboveThreshold(t *testing.T) {
	dirs := appdirs.Under(t.TempDir())
	app := &App{dirs: dirs}
	file := seedCacheFile(t, dirs)

	res, cleared := app.runDiskGuard(func(string) (uint64, uint64, error) { return 95, 100, nil })
	if !cleared {
		t.Fatal("expected cleanup above threshold")
	}
	if res.BeforePercent != 95 {
		t.Fatalf("before = %d, want 95", res.BeforePercent)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("cache file still exists after cleanup")
	}
}

func TestRunDiskGuardBelowThresholdKeepsCache(t *testing.T) {
	dirs := appdirs.Under(t.TempDir())
	app := &App{dirs: dirs}
	file := seedCacheFile(t, dirs)

	if _, cleared := app.runDiskGuard(func(string) (uint64, uint64, error) { return 50, 100, nil }); cleared {
		t.Fatal("must not clear below threshold")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("cache file removed below threshold")
	}
}
