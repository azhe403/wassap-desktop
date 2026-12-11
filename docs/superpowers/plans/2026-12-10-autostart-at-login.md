# Auto Start at Login Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add an opt-in Settings toggle that starts the app at Windows login through the HKCU Run key, with a startup reconcile so an externally deleted entry is restored.

**Architecture:** `config.json` holds the preference; a new `internal/autostart` package owns the registry entry on Windows behind a no-op stub elsewhere; `App` exposes two Wails bindings; the vanilla-JS settings page renders the toggle.

**Tech Stack:** Go 1.26, Wails v2, `golang.org/x/sys/windows/registry`, vanilla JS frontend.

**Spec:** `docs/superpowers/specs/2026-12-10-autostart-at-login-design.md`

## Global Constraints

- Default off: the preference is opt-in.
- HKCU only, never HKLM; no elevation.
- The Run value data is the quoted absolute exe path: `"C:\path with spaces\wassap-desktop.exe"`.
- Startup reconcile never acts on an unknown state: a config read error skips it.
- Dev/unstamped builds (`isDevBuild(version)`: `""` or `"dev"`) skip startup reconcile and refuse the toggle, so a dev binary never replaces an installed app's login entry.
- Follow the existing store pattern: `s.update(func(cfg *AppConfig) {...})` for writes, `s.Load()` for reads.
- Do not commit. The user reviews and verifies every change before any commit (standing rule). Each task ends by reporting, not committing.

## Review Focus

1. Run value quoting: a path with spaces must be stored quoted, or Windows logs in and silently fails to start the app. (Task 2 test)
2. External deletion of the Run value: with the preference on, the next startup restores it; deletion in Task Manager is also overridden by design. (Task 2 reconcile test, manual M2)
3. Toggle when the registry write fails (policy, permissions): the error reaches the frontend, the toggle reverts, and config stays at its old value. (Task 3 seam test)
4. Persist failure after a successful registry write: the previous registry state is restored, so registry and config never disagree. (Task 3 seam test)
5. Dev/unstamped build: no startup reconcile, the Settings checkbox is disabled, and the binding refuses to write. Corrupt config: no registry side effect at all. (Task 3 `TestNewReconcilesAutoStartOnlyForReleaseBuilds` + dev-refusal test, manual M4/M5)

---

### Task 1: Config preference

**Files:**
- Modify: `internal/config/config.go` (AppConfig, Store interface, method block after the Disk Guard methods)
- Test: `internal/config/config_test.go`

**Interfaces:**
- Consumes: existing `JSONStore.update` / `Load` helpers.
- Produces: `AppConfig.AutoStartAtLogin bool` (json `autoStartAtLogin`), `Store.SetAutoStartAtLogin(bool) error`, `Store.GetAutoStartAtLogin() (bool, error)`.

- [ ] **Step 1: Write the failing test** at the end of `internal/config/config_test.go`:

```go
func TestJSONStore_AutoStartAtLogin(t *testing.T) {
	tempDir := t.TempDir()
	store := config.NewStore(filepath.Join(tempDir, "config.json"))

	val, err := store.GetAutoStartAtLogin()
	if err != nil {
		t.Fatalf("GetAutoStartAtLogin() default failed: %v", err)
	}
	if val {
		t.Errorf("expected default false, got true")
	}

	if err := store.SetCloseToTray(true); err != nil {
		t.Fatalf("SetCloseToTray() failed: %v", err)
	}
	if err := store.SetAutoStartAtLogin(true); err != nil {
		t.Fatalf("SetAutoStartAtLogin(true) failed: %v", err)
	}
	val, err = store.GetAutoStartAtLogin()
	if err != nil || !val {
		t.Fatalf("expected true, got %v (err %v)", val, err)
	}
	if tray, _ := store.GetCloseToTray(); !tray {
		t.Errorf("expected CloseToTray preserved, got false")
	}

	if err := store.SetAutoStartAtLogin(false); err != nil {
		t.Fatalf("SetAutoStartAtLogin(false) failed: %v", err)
	}
	if val, _ = store.GetAutoStartAtLogin(); val {
		t.Errorf("expected false, got true")
	}
}
```

- [ ] **Step 2: Run it and watch it fail**

Run: `go test ./internal/config -run TestJSONStore_AutoStartAtLogin -v`
Expected: FAIL to compile, `undefined: store.GetAutoStartAtLogin`.

- [ ] **Step 3: Implement the preference** in `internal/config/config.go`

Add to `AppConfig` next to the other booleans:

```go
// AutoStartAtLogin starts the app when the user logs in. Default false.
AutoStartAtLogin bool `json:"autoStartAtLogin"`
```

Add to the `Store` interface:

```go
SetAutoStartAtLogin(enabled bool) error
GetAutoStartAtLogin() (bool, error)
```

Add the methods after the Disk Guard methods:

```go
// SetAutoStartAtLogin updates and persists the start-at-login preference.
func (s *JSONStore) SetAutoStartAtLogin(enabled bool) error {
	return s.update(func(cfg *AppConfig) { cfg.AutoStartAtLogin = enabled })
}

// GetAutoStartAtLogin loads and returns the start-at-login preference.
func (s *JSONStore) GetAutoStartAtLogin() (bool, error) {
	cfg, err := s.Load()
	if err != nil {
		return false, err
	}
	return cfg.AutoStartAtLogin, nil
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/config`
Expected: PASS.

---

### Task 2: `internal/autostart` registry package

**Files:**
- Create: `internal/autostart/autostart_windows.go`
- Create: `internal/autostart/autostart_other.go`
- Test: `internal/autostart/autostart_windows_test.go`

**Interfaces:**
- Consumes: `golang.org/x/sys/windows/registry` (already a dependency) and `golang.org/x/sys/windows` for access constants.
- Produces: `autostart.Apply(enabled bool) error` for Task 3.

- [ ] **Step 1: Write the failing tests** in `internal/autostart/autostart_windows_test.go` (`//go:build windows`)

```go
func TestCommandLine(t *testing.T) {
	exe := `C:\Program Files\Wassap Desktop\wassap-desktop.exe`
	want := `"C:\Program Files\Wassap Desktop\wassap-desktop.exe"`
	if got := commandLine(exe); got != want {
		t.Errorf("commandLine() = %q, want %q", got, want)
	}
}

func newTestEntry(t *testing.T) entry {
	t.Helper()
	sub := fmt.Sprintf(`Software\WassapDesktopTest\%d`, time.Now().UnixNano())
	k, _, err := registry.CreateKey(registry.CURRENT_USER, sub, windows.KEY_READ|windows.KEY_WRITE)
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}
	_ = k.Close()
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, sub) })
	return entry{root: registry.CURRENT_USER, subKey: sub, name: "TestValue"}
}

func TestEntryReconcile(t *testing.T) {
	e := newTestEntry(t)
	cmd := `"C:\app\wassap-desktop.exe"`

	// missing + off: no-op
	if err := e.reconcile(false, cmd); err != nil {
		t.Fatalf("missing+off: %v", err)
	}
	if _, present, _ := e.read(); present {
		t.Error("missing+off: value created")
	}

	// missing + on: written
	if err := e.reconcile(true, cmd); err != nil {
		t.Fatalf("missing+on: %v", err)
	}
	if got, present, _ := e.read(); !present || got != cmd {
		t.Errorf("missing+on: got %q present=%v", got, present)
	}

	// matching + on: unchanged
	if err := e.reconcile(true, cmd); err != nil || func() bool { v, _, _ := e.read(); return v != cmd }() {
		t.Errorf("matching+on: reconcile changed value (err %v)", err)
	}

	// stale + on: rewritten
	stale := `"C:\old\wassap-desktop.exe"`
	if err := e.write(stale); err != nil {
		t.Fatal(err)
	}
	if err := e.reconcile(true, cmd); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := e.read(); got != cmd {
		t.Errorf("stale+on: got %q, want %q", got, cmd)
	}

	// present + off: deleted
	if err := e.reconcile(false, cmd); err != nil {
		t.Fatalf("present+off: %v", err)
	}
	if _, present, _ := e.read(); present {
		t.Error("present+off: value still present")
	}

	// wrong type + on: rewritten as string
	k, _, _ := registry.CreateKey(e.root, e.subKey, windows.KEY_SET_VALUE)
	if err := k.SetDWordValue(e.name, 1); err != nil {
		t.Fatal(err)
	}
	_ = k.Close()
	if err := e.reconcile(true, cmd); err != nil {
		t.Fatalf("wrongtype+on: %v", err)
	}
	if got, _, _ := e.read(); got != cmd {
		t.Errorf("wrongtype+on: got %q, want %q", got, cmd)
	}
}
```

- [ ] **Step 2: Run them and watch them fail**

Run: `go test ./internal/autostart -v`
Expected: FAIL, no non-test Go files / undefined symbols.

- [ ] **Step 3: Implement `autostart_windows.go`** (`//go:build windows`)

```go
const (
	runKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	valueName = "Wassap Desktop"
)

// commandLine returns the Run value data for exe: the path quoted, so a
// path containing spaces still launches.
func commandLine(exe string) string

// entry addresses one registry value.
type entry struct {
	root   registry.Key
	subKey string
	name   string
}

// read returns the value and whether a string value exists. A missing key or
// value is ("", false, nil); a non-string value is ("", true, nil) so
// reconcile rewrites it; other errors are returned.
func (e entry) read() (string, bool, error)

// write creates the key if needed and stores cmd as a REG_SZ value.
func (e entry) write(cmd string) error

// remove deletes the value, treating a missing key or value as success.
func (e entry) remove() error

// reconcile makes the stored value match enabled: present and equal to cmd
// when enabled, absent when disabled. Idempotent.
func (e entry) reconcile(enabled bool, cmd string) error

// Apply reconciles the HKCU Run entry with enabled for the current exe.
func Apply(enabled bool) error
```

Implementation notes: `read` opens with `windows.KEY_QUERY_VALUE`; `write` uses `registry.CreateKey(e.root, e.subKey, windows.KEY_SET_VALUE)` then `SetStringValue`; `remove` opens with `windows.KEY_SET_VALUE` and treats `registry.ErrNotExist` from `OpenKey`/`DeleteValue` as success; `Apply` resolves `os.Executable()` and returns `entry{registry.CURRENT_USER, runKey, valueName}.reconcile(enabled, commandLine(exe))`.

- [ ] **Step 4: Implement `autostart_other.go`** (`//go:build !windows`)

```go
// Apply is a no-op off Windows; the preference is still persisted.
func Apply(enabled bool) error { return nil }
```

- [ ] **Step 5: Run the tests to verify they pass**

Run: `go test ./internal/autostart -v`
Expected: PASS.

- [ ] **Step 6: Verify the non-Windows stub still compiles**

Run: `$env:GOOS='linux'; go build ./internal/autostart; Remove-Item Env:\GOOS`
Expected: no output, exit 0.

---

### Task 3: App wiring and bindings

**Files:**
- Modify: `internal/app/app.go` (imports; `App` struct field block; `New` after the Disk Guard load; bindings after the Smart RAM Saver methods)
- Test: `internal/app/app_autostart_test.go` (new)

**Interfaces:**
- Consumes: `config.Store.SetAutoStartAtLogin` / `GetAutoStartAtLogin` (Task 1), `autostart.Apply` (Task 2).
- Produces: `App.GetAutoStartAtLogin() bool`, `App.SetAutoStartAtLogin(enabled bool) error` (frontend bindings).

- [ ] **Step 1: Write the failing tests** in `internal/app/app_autostart_test.go`:

```go
package app

import (
	"errors"
	"path/filepath"
	"testing"

	"wassap-desktop/internal/config"
)

func newAutoStartTestApp(t *testing.T) (*App, config.Store) {
	t.Helper()
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	return &App{configStore: store}, store
}

func TestSetAutoStartAtLoginPersistsAndUpdatesState(t *testing.T) {
	app, store := newAutoStartTestApp(t)
	var calls []bool
	restore := applyAutoStart
	applyAutoStart = func(enabled bool) error { calls = append(calls, enabled); return nil }
	t.Cleanup(func() { applyAutoStart = restore })

	if err := app.SetAutoStartAtLogin(true); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || !calls[0] {
		t.Errorf("registry calls = %v, want [true]", calls)
	}
	if !app.GetAutoStartAtLogin() {
		t.Error("in-memory state not updated")
	}
	if got, _ := store.GetAutoStartAtLogin(); !got {
		t.Error("preference not persisted")
	}
}

func TestSetAutoStartAtLoginRegistryFailureKeepsOldState(t *testing.T) {
	app, store := newAutoStartTestApp(t)
	restore := applyAutoStart
	applyAutoStart = func(bool) error { return errors.New("access denied") }
	t.Cleanup(func() { applyAutoStart = restore })

	if err := app.SetAutoStartAtLogin(true); err == nil {
		t.Fatal("expected error")
	}
	if app.GetAutoStartAtLogin() {
		t.Error("in-memory state changed on failure")
	}
	if got, _ := store.GetAutoStartAtLogin(); got {
		t.Error("preference persisted on failure")
	}
}

func TestSetAutoStartAtLoginRefusedInDevBuild(t *testing.T) {
	app, store := newAutoStartTestApp(t)
	app.build = VersionInfo{Version: "dev"}
	called := false
	restore := applyAutoStart
	applyAutoStart = func(bool) error { called = true; return nil }
	t.Cleanup(func() { applyAutoStart = restore })

	if err := app.SetAutoStartAtLogin(true); err == nil {
		t.Fatal("expected error in dev build")
	}
	if called {
		t.Error("registry touched in dev build")
	}
	if got, _ := store.GetAutoStartAtLogin(); got {
		t.Error("preference persisted in dev build")
	}
}

func TestSetAutoStartAtLoginPersistFailureRollsBack(t *testing.T) {
	// A store whose path is a directory makes every save fail.
	badStore := config.NewStore(t.TempDir())
	app := &App{configStore: badStore}
	var calls []bool
	restore := applyAutoStart
	applyAutoStart = func(enabled bool) error { calls = append(calls, enabled); return nil }
	t.Cleanup(func() { applyAutoStart = restore })

	if err := app.SetAutoStartAtLogin(true); err == nil {
		t.Fatal("expected persist error")
	}
	if len(calls) != 2 || !calls[0] || calls[1] {
		t.Errorf("registry calls = %v, want [true false] (apply then rollback)", calls)
	}
	if app.GetAutoStartAtLogin() {
		t.Error("in-memory state changed despite persist failure")
	}
}
```

- [ ] **Step 2: Run them and watch them fail**

Run: `go test ./internal/app -run AutoStart -v`
Expected: FAIL to compile, `undefined: applyAutoStart`.

- [ ] **Step 3: Implement the wiring** in `internal/app/app.go`

Import `"wassap-desktop/internal/autostart"`, and add the package-level seam near the top:

```go
// applyAutoStart writes or removes the OS login entry. It is a variable so
// tests can substitute the registry.
var applyAutoStart = autostart.Apply
```

Add `autoStartAtLogin bool` to the `App` field block next to `diskGuard`.

In `New`, after the Disk Guard load:

```go
autoStartAtLogin, err := cfgStore.GetAutoStartAtLogin()
if err != nil {
	log.Printf("app: cannot load auto-start preference, defaulting to off: %v", err)
} else if build.Version != "dev" {
	// Dev builds must not repoint the login entry at the dev binary, and a
	// read error means the stored state is unknown, so neither reconciles.
	if applyErr := applyAutoStart(autoStartAtLogin); applyErr != nil {
		log.Printf("app: cannot reconcile auto-start at login: %v", applyErr)
	}
}
```

and `autoStartAtLogin: autoStartAtLogin,` in the `&App{...}` literal.

Add the bindings after the Smart RAM Saver methods:

```go
// GetAutoStartAtLogin returns whether the app starts when the user logs in.
func (a *App) GetAutoStartAtLogin() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.autoStartAtLogin
}

// SetAutoStartAtLogin updates the OS login entry and persists the preference.
// The registry change happens first; when persisting fails the previous entry
// is restored so the registry and config.json never disagree.
func (a *App) SetAutoStartAtLogin(enabled bool) error {
	if a.build.Version == "dev" {
		return fmt.Errorf("start at login is unavailable in development builds")
	}

	a.mu.Lock()
	previous := a.autoStartAtLogin
	a.mu.Unlock()

	if err := applyAutoStart(enabled); err != nil {
		return err
	}
	if a.configStore != nil {
		if err := a.configStore.SetAutoStartAtLogin(enabled); err != nil {
			if rbErr := applyAutoStart(previous); rbErr != nil {
				log.Printf("app: cannot roll back auto-start entry: %v", rbErr)
			}
			return err
		}
	}

	a.mu.Lock()
	a.autoStartAtLogin = enabled
	a.mu.Unlock()
	return nil
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/app -run AutoStart -v`
Expected: PASS.

- [ ] **Step 5: Verify the whole backend still builds and vets**

Run: `go build ./... ; go vet ./...`
Expected: no output, exit 0.

---

### Task 4: Settings toggle

**Files:**
- Modify: `frontend/src/components/settings-page.js` (General group markup; wiring block after the Disk Guard checkbox; handler JSDoc line 7)
- Modify: `frontend/src/main.js` (`renderSettingsPage` handlers; new handler after `handleDiskGuardChange`)

**Interfaces:**
- Consumes: `window.go.app.App.GetAutoStartAtLogin` / `SetAutoStartAtLogin` (Task 3).
- Produces: `handlers.onAutoStartChange(enabled) => Promise<boolean>`.

- [ ] **Step 1: Add the toggle row** in the General group, after the Disk Guard label:

```html
<label class="settings-toggle-row" for="setting-autostart-page">
    <div class="settings-toggle-text">
        <span class="settings-toggle-title">Start at Login</span>
        <span class="settings-toggle-desc">
            Launch Wassap Desktop automatically when you sign in to Windows.
        </span>
    </div>
    <input
        id="setting-autostart-page"
        class="settings-checkbox"
        type="checkbox"
    />
</label>
```

- [ ] **Step 2: Wire the checkbox** after the Disk Guard block:

```js
const autoStartCheckbox = container.querySelector('#setting-autostart-page');
if (api && api.GetAutoStartAtLogin) {
    api.GetAutoStartAtLogin().then((val) => {
        if (autoStartCheckbox) autoStartCheckbox.checked = !!val;
    }).catch((err) => {
        console.error('Failed to load start-at-login setting:', err);
    });
}

if (autoStartCheckbox) {
    autoStartCheckbox.addEventListener('change', async (e) => {
        const enabled = e.target.checked;
        if (handlers.onAutoStartChange) {
            const ok = await handlers.onAutoStartChange(enabled);
            if (ok === false) {
                e.target.checked = !enabled;
            }
        }
    });
}

// A dev build must never register itself at login: disable the control and
// say so (the backend refuses the write too).
if (api && api.GetVersion && autoStartCheckbox) {
    api.GetVersion().then((v) => {
        if (v && v.version === 'dev') {
            autoStartCheckbox.disabled = true;
            const desc = autoStartCheckbox.closest('.settings-toggle-row')?.querySelector('.settings-toggle-desc');
            if (desc) desc.textContent = 'Not available in development builds.';
        }
    }).catch((err) => {
        console.error('Failed to load version:', err);
    });
}
```

- [ ] **Step 3: Add the handler** in `frontend/src/main.js` after `handleDiskGuardChange`:

```js
async function handleAutoStartChange(enabled) {
    const api = getApp();
    if (api && api.SetAutoStartAtLogin) {
        try {
            await api.SetAutoStartAtLogin(enabled);
            showToast(enabled ? 'Start at login enabled' : 'Start at login disabled', 'success');
            return true;
        } catch (err) {
            console.error('Failed to save settings:', err);
            showToast('Failed to save settings: ' + err, 'error');
            return false;
        }
    }
    return false;
}
```

and pass `onAutoStartChange: handleAutoStartChange,` in the `renderSettingsPage` call.

- [ ] **Step 4: Update the handler JSDoc** on line 7 of `settings-page.js` to include `onAutoStartChange`.

- [ ] **Step 5: Verify the frontend builds**

Run: `npm run build` (in `frontend/`)
Expected: Vite build succeeds.

---

### Task 5: Changelog and end-to-end verification

**Files:**
- Modify: `CHANGELOG.md` (Unreleased → Added)

- [ ] **Step 1: Add the changelog bullet**

```markdown
- **Start at Login**: opt-in Settings toggle (`autoStartAtLogin` in `config.json`) that registers the app in the HKCU Run key, with a startup reconcile that restores a deleted entry and a dev-build guard.
```

- [ ] **Step 2: Run the full backend suite**

Run: `go test ./...`
Expected: PASS.

- [ ] **Step 3: Manual checks** with the app running (`wails dev`, or the project's dev action):

- M1: enable Start at Login, then
  `reg query HKCU\Software\Microsoft\Windows\CurrentVersion\Run /v "Wassap Desktop"`
  shows the quoted exe path; disable and the value is gone.
- M2: with it enabled, `reg delete HKCU\Software\Microsoft\Windows\CurrentVersion\Run /v "Wassap Desktop" /f`,
  restart the app, and the value is back.
- M3: Task Manager → Startup shows the entry. Disabling it there writes `StartupApproved`, not the Run value, so the app leaves it disabled and respects the user's Task Manager choice.
- M4: in a dev build (`wails dev`) the entry is not rewritten at startup even with the preference on, and the Settings checkbox is disabled reading "Not available in development builds."
- M5: with a corrupt `config.json`, the app still starts and the Run value is untouched.

- [ ] **Step 4: Report for review**

Summarize the changed files, test results and manual check outcomes. Do not commit; the user reviews first.
