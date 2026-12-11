# Auto Start at Login — Design

Date: 2026-12-10
Status: Approved by user (chat) — "yg recomended aja"

## Intent

Give the user a Settings toggle to start Wassap Desktop automatically when they
log in to Windows, persisted like every other preference. When the Windows Run
entry is removed behind the app's back, the app must recover instead of silently
lying about its state.

## Goals

- New **Start at Login** toggle in Settings → General, backed by
  `autoStartAtLogin` in `config.json`. Default: **off** (opt-in, like every other
  preference in this app).
- While on: an entry under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
  starts the app at login.
- While off: no entry.
- On every app start, reconcile the registry with the stored preference:
  - on + entry missing or pointing at a stale exe path → rewrite it;
  - off + entry present → delete it.
- Registry failures never block app startup (log only). A failure from the
  Settings toggle is returned to the frontend so the toggle reverts and a toast
  shows.

## Non-goals / anti-goals

- No admin rights, no machine-wide (`HKLM`) install, no Windows service or
  scheduled task.
- No delayed start, no "start minimized" option (the tray/close-to-tray settings
  already cover the window behavior).
- No Linux/macOS implementation: the toggle persists but does nothing off
  Windows, matching the existing tray/close-to-tray precedent.
- No background watcher for registry changes made while the app runs; the
  reconcile happens at startup and on every toggle.

## Approaches considered

- **A. HKCU Run registry key (picked).** No elevation, trivially reversible,
  visible in Task Manager → Startup, path quoting is explicit. Reconcile is a
  couple of registry calls.
- **B. Scheduled task.** Supports delay-on-logon and "run whether logged on or
  not", but needs COM/task XML, more failure modes, and the user asked for a
  plain start-at-login toggle. Rejected as over-engineered.
- **C. Startup folder shortcut.** Needs a `.lnk` writer (COM shell link) or a
  fragile shortcut file, and is harder to test. Rejected.

## Design

### Config (`internal/config/config.go`)

```go
// AutoStartAtLogin starts the app when the user logs in. Default false.
AutoStartAtLogin bool `json:"autoStartAtLogin"`
```

`Store` gains `SetAutoStartAtLogin(bool) error` and `GetAutoStartAtLogin() (bool, error)`,
mirroring `SetCloseToTray/GetCloseToTray`.

### Registry (`internal/autostart`, new package)

Windows (`autostart_windows.go`, using `golang.org/x/sys/windows/registry`, already
a dependency):

- `runKey = Software\Microsoft\Windows\CurrentVersion\Run`,
  `valueName = "Wassap Desktop"`.
- `commandLine(exe string) string` → `"<exe>"` (quoted; pure, unit-tested).
- A small `entry` type (`root registry.Key`, `subKey`, `name`) with
  `read`, `write`, `remove`, and `reconcile(enabled bool, cmd string) error`.
  `reconcile` is idempotent: it only writes when the stored value differs from
  the desired command line, and only deletes when the value exists.
- `Apply(enabled bool) error` resolves `os.Executable()`, builds the production
  `entry` for HKCU, and reconciles.

Non-Windows (`autostart_other.go`): `Apply(enabled bool) error` is a no-op.

Tests build an `entry` against a throwaway key under HKCU
(`Software\WassapDesktopTest\<random>`), verify write/rewrite/delete/idempotency,
and delete the key afterwards. `commandLine` is table-tested.

### App wiring (`internal/app/app.go`)

- `App` gains `autoStartAtLogin bool`, loaded in `New()` from the config store.
- `New()` calls `autostart.Apply(autoStartAtLogin)` once and logs any error;
  a registry problem never prevents startup. A config read error skips it
  (unknown state must not delete the entry), and dev or unstamped builds skip
  it too: a dev binary must never replace an installed app's login entry.
- Disabling the entry in Task Manager writes `StartupApproved`, not the Run
  value, so reconcile leaves it disabled: the app respects that user choice.
- Bound methods:
  - `GetAutoStartAtLogin() bool`.
  - `SetAutoStartAtLogin(enabled bool) error`: refuses in dev builds (the
    Settings checkbox is disabled there as well); otherwise apply the
    registry change first, then persist; if persistence fails, re-apply the
    previous value and return the error (registry and config stay
    consistent). Update the in-memory field only after both succeed.

### Frontend

- `frontend/src/components/settings-page.js`: new toggle row
  `#setting-autostart-page` in General below Smart RAM Saver, loaded via
  `api.GetAutoStartAtLogin`, change handler calls
  `handlers.onAutoStartChange(enabled)` and reverts on `false`. When
  `GetVersion().version === "dev"` the checkbox is disabled and its
  description reads "Not available in development builds."
- `frontend/src/main.js`: `handleAutoStartChange` calls
  `api.SetAutoStartAtLogin`, toasts, returns true/false; passed into
  `renderSettingsPage`.

### Tests

- `internal/config`: default false; set true → load true; set false → false;
  other fields preserved.
- `internal/autostart`: `commandLine` quoting; registry reconcile matrix
  (missing+on → write, stale+on → rewrite, present+off → delete,
  missing+off → no-op, matching+on → no write).
