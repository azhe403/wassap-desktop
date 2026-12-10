package diskguard

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func writeFile(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fixedUsage(used, total uint64) UsageFunc {
	return func(string) (uint64, uint64, error) { return used, total, nil }
}

func TestMaybeClearBelowThresholdDoesNothing(t *testing.T) {
	data := t.TempDir()
	cache := filepath.Join(data, "cache")
	file := filepath.Join(cache, "updates", "app.exe")
	writeFile(t, file, 1024)

	res, cleared := MaybeClear(data, cache, nil, fixedUsage(89, 100))
	if cleared {
		t.Fatalf("cleared below threshold: %+v", res)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("cache file removed below threshold")
	}
}

func TestMaybeClearAboveThresholdEmptiesCachesAndReports(t *testing.T) {
	data := t.TempDir()
	cache := filepath.Join(data, "cache")
	appFile := filepath.Join(cache, "updates", "app.exe")
	writeFile(t, appFile, 1024)
	profile := filepath.Join(data, "profiles", "a01", "EBWebView", "Default")
	cacheFile := filepath.Join(profile, "Cache", "data_0")
	writeFile(t, cacheFile, 2048)
	cookies := filepath.Join(profile, "Network", "Cookies")
	writeFile(t, cookies, 4)

	calls := 0
	usage := func(string) (uint64, uint64, error) {
		calls++
		if calls == 1 {
			return 95, 100, nil
		}
		return 90, 100, nil
	}

	res, cleared := MaybeClear(data, cache, []string{"a01"}, usage)
	if !cleared {
		t.Fatal("expected cleanup above threshold")
	}
	if res.BeforePercent != 95 || res.AfterPercent != 90 {
		t.Fatalf("percent = %d -> %d, want 95 -> 90", res.BeforePercent, res.AfterPercent)
	}
	if res.Freed < 3072 {
		t.Fatalf("freed = %d, want at least 3072", res.Freed)
	}
	for _, gone := range []string{appFile, cacheFile} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("%s still exists", gone)
		}
	}
	if _, err := os.Stat(cookies); err != nil {
		t.Fatal("cookies must survive a cleanup")
	}
}

func TestCacheDirsOnlyReturnsAllowlistedNames(t *testing.T) {
	data := t.TempDir()
	cache := filepath.Join(data, "cache")
	profile := filepath.Join(data, "profiles", "a01", "EBWebView", "Default")
	writeFile(t, filepath.Join(profile, "Cache", "x"), 1)
	writeFile(t, filepath.Join(profile, "Network", "Cookies"), 1)

	dirs := CacheDirs(data, cache, []string{"a01"})
	got := map[string]bool{}
	for _, d := range dirs {
		got[filepath.Clean(d)] = true
	}
	if !got[filepath.Clean(cache)] {
		t.Fatal("cache root missing")
	}
	if !got[filepath.Clean(filepath.Join(profile, "Cache"))] {
		t.Fatal("profile cache missing")
	}
	if got[filepath.Clean(filepath.Join(data, "profiles", "a01"))] {
		t.Fatal("profile root must never be a cache dir")
	}
	if got[filepath.Clean(filepath.Join(profile, "Network"))] {
		t.Fatal("Network state must never be a cache dir")
	}
}

func TestDiskUsageReportsVolumeOnWindows(t *testing.T) {
	used, total, err := DiskUsage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if total == 0 {
		if runtime.GOOS == "windows" {
			t.Fatal("windows must report the volume size")
		}
		return
	}
	if used > total {
		t.Fatalf("used %d > total %d", used, total)
	}
}
