# Disk Guard Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Automatically clear regenerable caches when the volume holding the app data is at or above 90% used.

**Architecture:** A new `internal/diskguard` package measures the app volume, discovers WebView2 cache folders, and empties them best-effort. `internal/app` runs it once at startup and then every 10 minutes from the existing startup loop pattern.

**Tech Stack:** Go standard library; Windows `GetDiskFreeSpaceExW` through `syscall`; no new dependencies.

**Spec:** short design approved in session on 2026-12-09 (cache application plus WebView2 cache per profil, ambang 90%).

**Update 2026-12-09:** the disk guard is behind a Settings toggle (`Disk Guard`), default **off** (user request). It is no longer always-on; the loop only runs when the toggle is enabled, and it runs **hourly** (`time.Hour` ticker) instead of every 10 minutes (user request).

## Global Constraints

- Never delete outside the allowlisted cache directories: `Cache`, `Code Cache`, `GPUCache`, `DawnGraphiteCache`, `DawnWebGPUCache`, `GrShaderCache`, `ShaderCache`, plus the contents of the app cache dir.
- Never touch `accounts.json`, `profiles.json`, `config.json`, avatars, cookies, local storage, session storage, IndexedDB, Service Worker or Network state.
- Best-effort: locked files are skipped, failures are logged, never fatal, never block startup or UI.
- No settings toggle; no new Go dependencies.
- Code comments stay at most 2 lines.

---

### Task 1: `internal/diskguard` package

**Files:**
- Create: `internal/diskguard/guard.go`, `internal/diskguard/guard_test.go`, `internal/diskguard/disk_windows.go`, `internal/diskguard/disk_other.go`

**Interfaces:**
- Consumes: `appdirs.Dirs` semantics only (`profiles/<id>/EBWebView` layout).
- Produces:
  - `diskguard.ThresholdPercent = 90`
  - `diskguard.UsageFunc func(path string) (used, total uint64, err error)`
  - `diskguard.Result{BeforePercent, AfterPercent int; Freed int64}`
  - `diskguard.DiskUsage(path string) (used, total uint64, err error)`
  - `diskguard.CacheDirs(dataDir, cacheDir string, accountIDs []string) []string`
  - `diskguard.MaybeClear(dataDir, cacheDir string, accountIDs []string, usage UsageFunc) (Result, bool)`

- [ ] **Step 1: Write failing tests in `internal/diskguard/guard_test.go`**

```
TestMaybeClearBelowThresholdDoesNothing:
  seed cacheDir/updates/app.exe (1 KB); usage reports 89/100 -> cleared false, file still exists
TestMaybeClearAboveThresholdEmptiesCachesAndReports:
  seed cacheDir/updates/app.exe (1 KB) and dataDir/profiles/a01/EBWebView/Default/Cache/data_0 (2 KB)
  and dataDir/profiles/a01/EBWebView/Default/Network/Cookies
  usage returns 95/100 then 90/100 -> cleared true, BeforePercent 95, AfterPercent 90,
  Freed >= 3072, app.exe and Cache/data_0 gone, Cookies kept
TestCacheDirsOnlyReturnsAllowlistedNames:
  CacheDirs(dataDir, cacheDir, []string{"a01"}) contains cacheDir and the Default/Cache path,
  never Network or the profile root
TestDiskUsageReportsVolumeOnWindows:
  DiskUsage(t.TempDir()) -> on Windows total > 0 and used <= total; elsewhere total == 0 with nil error
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/diskguard/ -v`
Expected: FAIL because the package does not exist.

- [ ] **Step 3: Implement the package**

Implement exactly the interfaces above in `guard.go`; put `DiskUsage` in `disk_windows.go` (`//go:build windows`, `GetDiskFreeSpaceExW` via `kernel32.dll`) and a `//go:build !windows` no-op returning `0, 0, nil`. Walk only `<dataDir>/profiles/<id>/EBWebView`, stop at allowlisted directories, and skip everything else. `MaybeClear` returns false when `total == 0` or below the threshold; measure freed bytes as total size before minus after.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/diskguard/ -v`
Expected: all PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/diskguard
git commit -m "feat(diskguard): clear regenerable caches when disk is nearly full"
```

### Task 2: Startup loop wiring

**Files:**
- Modify: `internal/app/app.go` (imports, `startup`, new `diskGuardLoop`/`runDiskGuard`), Create: `internal/app/app_diskguard_test.go`

**Interfaces:**
- Consumes: `diskguard.DiskUsage`, `diskguard.MaybeClear`, `diskguard.Result`, `diskguard.UsageFunc` (Task 1); `a.dirs` and `a.accountSvc` already exist.
- Produces: `func (a *App) runDiskGuard(usage diskguard.UsageFunc) (diskguard.Result, bool)` and `func (a *App) diskGuardLoop(ctx context.Context)`.

- [ ] **Step 1: Write the failing test in `internal/app/app_diskguard_test.go`**

```
TestRunDiskGuardClearsCacheAboveThreshold:
  app := &App{dirs: appdirs.Under(t.TempDir())}
  seed app.dirs.Cache/updates/app.exe
  usage := func(string) (uint64, uint64, error) { return 95, 100, nil }
  _, cleared := app.runDiskGuard(usage); assert cleared and app.exe gone
TestRunDiskGuardBelowThresholdKeepsCache:
  same seed with usage 50/100; assert not cleared and app.exe still exists
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/app/ -run TestRunDiskGuard -v`
Expected: FAIL because `runDiskGuard` is undefined.

- [ ] **Step 3: Implement in `internal/app/app.go`**

Add `go a.diskGuardLoop(ctx)` in `startup` beside the other loops. `diskGuardLoop` calls `runDiskGuard(diskguard.DiskUsage)` immediately, then on a 10 minute ticker until `ctx.Done()`. `runDiskGuard` collects account ids from `a.accountSvc` (ignore a nil service or list error), calls `diskguard.MaybeClear(a.dirs.Data, a.dirs.Cache, ids, usage)`, and logs one line when cleared: `disk-guard: disk %d%% -> %d%%, freed %.1f MB`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/app/ -run TestRunDiskGuard -v`
Expected: PASS.

- [ ] **Step 5: Run the whole suite and commit**

Run: `go test -p 1 ./... -count=1`
Expected: all PASS.

```bash
git add internal/app/app.go internal/app/app_diskguard_test.go
git commit -m "feat(app): run disk guard at startup and every 10 minutes"
```
