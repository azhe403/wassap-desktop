# Privacy Blur Schedule — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add an automatic daily/weekly/per-day-on/off schedule for the WhatsApp Privacy Blur engine so every WebView2 session blurs sensitive WhatsApp content (hover-to-reveal, `Alt+/` toggle) at the user-defined ON/OFF times and weekday presets, persisting settings in `config.json` and broadcasting live updates across all sessions.

**Architecture:** A small Go scheduler (`internal/app/privacy_blur_schedule.go`) runs as a background goroutine (30 s ticker + immediate startup reconcile). It reads `config.json` via the existing `JSONStore`, evaluates `scheduleActiveNow(on, off, days)` using `time.Local`, compares against `lastApplied`, and applies the result through the existing `SetPrivacyBlurSettings` + `broadcastPrivacyBlur()` path. The frontend gets a standalone "Automatic schedule" Settings panel (2026-12-02 decision), not a block in the Privacy Blur panel.

**Tech Stack:** Go 1.24+ (matches repo), Chromium.WebView2 host, existing `SetPrivacyBlurSettings`, `broadcastPrivacyBlur()`, `handlePrivacyBlurWrite`, `configStore`.

**Spec:** `docs/superpowers/specs/2026-12-02-privacy-blur-schedule-design.md`

## Global Constraints

- Projects under the AZ workspace split commits by logical context — one commit per logical change, never mixed.
- Do **not** introduce an artificial delay between commits when the pre-commit hook already takes a meaningful amount of time (the pre-commit hook already runs ~3 min for backend tests); do not add extra sleeps.
- Vendored files check out with CRLF — keep re-copies as-is; no `.gitattributes` needed.
- Upstream `selectors/*.js` and `content.js` must be copied **verbatim** from the vendor; only adapt via `assets/adapter.js`.
- The scheduler only writes the `enabled` boolean; manual toggles (sidebar shield, `Alt+/`, master row) deliberately do **not** call `scheduleReconcileNow` — they flip `enabled` in store and broadcast. The scheduler re-applies `want` at its next tick and resets `initialized` when it sees schedule changes.
- The schedule lives in its own Settings panel, outside `#settings-privacy-blur-group`, so `.settings-group-disabled` never dims it. No `.privacy-schedule-block` override is needed; the controls stay editable while the master switch is OFF because they can turn it back on.
- Memory: background RAM trimming loop (12 h) and smart-RAM saver (30 s) already exist; do not interfere.
- Default (inactive) schedule: weekdays 09:00–17:00, `Days: [1..5]` (Mon–Fri). `On == Off` → single 24-hour window.
- Timezone: machine local clock only (`time.Local`); DST handled naturally.
- On restart: evaluate immediately and apply `want` unconditionally — whether the current time is inside or outside a window. This is the rule described in spec §5.2 ("startup rule: apply `want`") and Review Focus item 3; `TestRestartRespectsSchedule` pins it. A manual ON at 08:00 is therefore intentionally forced OFF at 08:30 when the schedule says OFF.

## Review Focus

1. **User sets ON/OFF times and days; expects blur to turn on/off at those times across all sessions.** → Pinned by `TestScheduleActiveNow` and `applyPrivacyBlurSchedule`; also covered by browser harness (beacon computed filter `blur(3px)`).
2. **Manual toggle (sidebar shield / `Alt+/` / master row) stays held until the next boundary; not stomped by the 30 s poll.** → Covered by `test_manualTogglePersistsUntilNextBoundary` and `test_noPollStomp`.
3. **Restart behavior: user manually blurs on at 08:00, app restarts at 08:30 with 09:00 schedule → does blur get forced off?** → Design: yes, startup applies `want=off` unconditionally. Guarded by `TestRestartRespectsManualState`.
4. **Overnight windows (e.g., 22:00→06:00):** ON inclusive, OFF exclusive; window continues into the next day even if that next day isn't selected. → Covered by `TestOvernightWindowActive`.
5. **Invalid/missing schedule data falls back to defaults.** → `NormalizePrivacyBlurConfig` clamps and fills gaps; covered by `TestNormalizationFallsBackToDefaults`.
6. **Selector rot: upstream `selectors/*.js` may change `data-testid` values; need diff of selector files and `content.js` callsites.** → Task T11 verifies grep match.
7. **CRLF: copied files retain CRLF; no `.gitattributes`.**

---

## Task N: Internal config — extend `PrivacyBlurConfig` and normalize schedule

**Files:**
- Modify: `internal/config/config.go`
- Test: `internal/config/config_privacy_test.go`

**Interfaces:**
- Consumes: none new.
- Produces: updated `PrivacyBlurConfig` with `Schedule SchedulePrivacyBlurSchedule` field; default schedule seeded in `DefaultPrivacyBlurConfig`.

### Task 1: Add `Schedule` field to `PrivacyBlurConfig`

```go
type SchedulePrivacyBlurSchedule struct {
    Enabled   bool   `json:"enabled"`
    On        string `json:"on"`      // "HH:mm"
    Off       string `json:"off"`     // "HH:mm"
    Days      []int  `json:"days"`    // Go weekday numbers: 0=Sun … 6=Sat
}
```

Add field `Schedule SchedulePrivacyBlurSchedule `json:"schedule,omitempty"` to `PrivacyBlurConfig`.

### Task 2: Seed default schedule in `DefaultPrivacyBlurConfig()`

```go
return PrivacyBlurConfig{
    Enabled:           false,
    PrivacyMode:       "blur",
    BlurAmount:        3,
    Animation:         true,
    AnimationDuration: 0.25,
    InputOpacity:      30,
    UnblurLastN:       false,
    UnblurLastNCount:  3,
    BlurAvatars:       true,
    BlurNames:         true,
    ...
    Schedule: SchedulePrivacyBlurSchedule{Enabled: false, On: "09:00", Off: "17:00", Days: []int{1, 2, 3, 4, 5}},
}
```

### Task 3: Extend `NormalizePrivacyBlurConfig` for schedule validation

In the switch/clamping, add:
- Validate `On`/`Off` are `HH:MM` (00–23 / 00–59); invalid or empty → fall back to defaults.
- Validate `Days` entries are within 0..6; deduplicate, drop out-of-range, sort ascending.
- If `Enabled == true` but resulting `Days` empty → fall back to weekdays `[1..5]`.

### Task 4: Add unit tests for normalization (existing `config_privacy_test.go`)

- `TestNormalizeScheduleFallbackWhenEmptyDays`
- `TestNormalizeInvalidTimeFallsBackToDefault`

---

## Task N: New scheduler — `internal/app/privacy_blur_schedule.go`

**Files:**
- Create: `internal/app/privacy_blur_schedule.go`

**Interfaces:**
- Consumes: `*JSONStore` (via `configStore`), `context.Context`, existing `ApplyPrivacyBlurSettings`/`SetPrivacyBlurSettings` signatures.
- Produces: no public API beyond functions below; later tasks rely on `scheduleActiveNow`, `applyPrivacyBlurSchedule`, `scheduleReconcileNow`.

### Task 5: Implement `privacyBlurScheduleLoop(ctx context.Context)`

```go
func (a *App) privacyBlurScheduleLoop(ctx context.Context) {
    ticker := time.NewTicker(30 * time.Second)
    defer ticker.Stop()
    for {
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
            if !a.GetSmartRAMSaver() { continue }
            load, err := procstats.SystemMemoryLoad()
            if err != nil || load < 70 { continue }
            a.trimBackgroundSessions(load)
        }
    }
}
```
*(background RAM loop; kept as-is.)*

### Task 6: Implement core scheduling logic

```go
// scheduleActiveNow returns whether current time is inside any candidate window whose ON day is selected.
func scheduleActiveNow(on, off string, days []int) bool {
    // parse HH:MM
    ...
}

// applyPrivacyBlurSchedule(want bool) applies the desired state:
//   - if Enabled==want → record lastApplied (no broadcast)
//   - else → merge {"enabled": want} via configStore.MergePrivacyBlurSettings and broadcastPrivacyBlur()
func applyPrivacyBlurSchedule(want bool) {
    cfg := configStore.GetPrivacyBlurSettings()
    if cfg.Enabled == want {
        a.lastApplied = true
        return
    }
    patch := map[string]any{"enabled": want}
    base, err := configStore.MergePrivacyBlurSettings(patch)
    if err != nil { log.Printf("privacyblur: merge error %v", err); return }
    normalized := NormalizePrivacyBlurConfig(base)
    a.lastApplied = false
    a.initialized = false
    a.scheduleReconcileNow()
    // broadcast
    a.broadcastPrivacyBlur(normalized)
}

// scheduleReconcileNow resets initialized and reconciles schedule vs stored config
func (a *App) scheduleReconcileNow() {
    cfg, err := configStore.GetPrivacyBlurSettings()
    if err != nil { return }
    sched := cfg.Schedule
    if sched.Enabled && !sched.On.empty && len(sched.Days) > 0 {
        want := scheduleActiveNow(sched.On, sched.Off, sched.Days)
        a.lastApplied = false
        a.initialized = false
        if want != a.lastApplied {
            a.lastApplied = want
            a.initialized = true
            applyPrivacyBlurSchedule(want)
        } else {
            // no real change; still reset initialized so next tick re-evaluates
            a.initialized = true
        }
    } else {
        a.initialized = false
    }
}
```

### Task 7: Wire scheduler into App startup

In `internal/app/app.go` (around `OnStartup`):
- After `c.Navigate` (or before) call `a.scheduleReconcileNow()` once at startup.
- Ensure `SetPrivacyBlurSettings(cfg)` calls `a.scheduleReconcileNow()` after saving (already present in `SetPrivacyBlurSettings` per grep line 90-122).

### Task 8: Verify `SetPrivacyBlurSettings` calls `scheduleReconcileNow()` after save

Update `SetPrivacyBlurSettings` body to invoke `a.scheduleReconcileNow()` right after atomic persist.

---

## Task 9: Frontend — standalone "Automatic schedule" Settings panel

**Files:**
- Modify: `frontend/src/components/settings-page.js`
- Modify: `frontend/src/app.css`

### Task 9.1: Standalone nav item + panel (2026-12-02 decision)

Add a separate `settings-nav-item` (`data-panel="privacy-schedule"`) and a `<section data-panel="privacy-schedule">` holding a `settings-group` block `id="settings-privacy-schedule"`. Do NOT nest it inside `#settings-privacy-blur-group`. Layout:

```html
Automatic schedule                         [toggle: schedule.enabled]
Turn blur on and off at set times.
[Weekday] [Weekend] [Custom]                 (segmented preset buttons)
On   [09:00]      Off [17:00]                 (native <input type="time">)
Sun Mon Tue Wed Thu Fri Sat                   (day chips, visible for Custom only)
Manual changes stay until the next scheduled time.
```

### Task 9.2: No CSS override needed

Because the panel is outside `#settings-privacy-blur-group`, `.settings-group-disabled` never applies; no `.privacy-schedule-block` override is required.

---

## Task N: Adapter / sync — update references

**Files:**
- Modify: `internal/privacyblur/assets/adapter.js`
- Modify: `internal/privacyblur/assets/SYNC.md`
- Modify: `internal/privacyblur/privacyblur.go` (comment about prelude evaluation moved to `NavigationCompleted`)

### Task 11: Move prelude evaluation from `AddScriptToExecuteOnDocumentCreated` to `NavigationCompletedCallback`

Replace the async `c.Init(prelude)` with:

```go
if hp := s.host.privacyPrelude(); hp != nil {
    if script := hp(); script != "" {
        c.Eval(script)
    }
}
```
and add:

```go
if hp := s.host.privacyPrelude(); hp != nil {
    if script := hp(); script != "" {
        c.Eval(script)
        log.Printf("webview2: privacy blur engine evaluated for %s", s.profile)
    }
}
```
in `win32_windows.go` (was previously `c.Init`). This fixes the cold-start race where the engine didn't run on the first document.

### Task 12: Prime DOM early via timer (adapter.js) — keep existing timer priming

Already implemented in `adapter.js`; verify `applyUnblurLastN()`/`applyJsTargets()` called on `DOMContentLoaded` plus 250 ms / 1000 ms ticks.

---

## Task N: Documentation

**Files:**
- Create: `docs/privacy-blur-engine.md` (maintainer guide — already exists; append schedule section)
- Edit: `internal/privacyblur/assets/SYNC.md`
- Edit: `internal/privacyblur/privacyblur.go` comment
- Edit: `docs/superpowers/plans/2026-12-02-privacy-blur-schedule.md` (resolutions section added)

### Task 13: Update `README.md` Privacy Blur paragraph with one sentence about scheduling.

### Task 14: Rebuild & test

```bash
go build ./...
go test ./internal/privacyblur/ ./internal/config/ -count=1
go build ./... ; go test ./internal/privacyblur/ ./internal/config/
```

---

## Execution Handoff

After saving and self-reviewing the plan, link it for your human partner to read. Please choose an execution approach:

- **Subagent-driven** — fresh subagent implements each task and a fresh reviewer checks it before the next starts, then a whole-branch review at the end. Most thorough; costs a fresh context per task.
- **Native** — I implement every task myself in this session, then one fresh reviewer on the most capable model checks the whole branch. Cheapest and fastest.

**My recommendation:** Subagent-driven, because the plan has several interdependent tasks (config → scheduler → wiring → frontend → adapter sync → docs) and the scheduler depends on the new `Schedule` field and `scheduleReconcileNow` flow that must be wired correctly.

Please confirm which approach you prefer.
