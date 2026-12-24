# Privacy Blur Schedule — Design

**Date:** 2026-12-02
**Status:** Draft, awaiting user approval.
**Scope:** `internal/config` (new schedule section + normalization), `internal/app` (scheduler loop + reconcile), `frontend/src/components/settings-page.js` + `app.css` (schedule controls in a standalone "Automatic schedule" Settings panel), tests in config/app, user-facing docs (`docs/privacy-blur-engine.md`).

> **Update 2026-12-24:** multiple time windows per day (approach C, a non-goal
> below) shipped at the user's request: ranges sort automatically and may not
> overlap. `On`/`Off` became `Windows`; see `docs/privacy-blur-engine.md` §7.5
> for the current behavior. The rest of this document describes v1.

## 1. Intent & Why

The user wants Privacy Blur to switch itself on and off on a clock: "on jam 09:00, off jam 17:00". They chose a **per-day-of-week** schedule with presets: **Weekday**, **Weekend**, and **Custom** days, with the same ON/OFF time pair. Example: blur on Mon–Fri 09:00–17:00, off again at 17:00 and all weekend.

The feature serves the existing privacy use case (screen visible to others in an office) without asking the user to remember to toggle the shield every morning and evening.

## 2. Goals / Non-goals / Anti-goals

**Goals**

- A standalone "Automatic schedule" section in Settings (its own nav item): master "Automatic schedule" toggle, preset **Weekday / Weekend / Custom**, ON and OFF time inputs, and 7 day chips for Custom.
- At each ON boundary the app turns `enabled` on; at each OFF boundary it turns it off — across all open sessions, with the sidebar shield and Settings rows staying in sync through the existing `privacy-blur:changed` event.
- Schedule applied immediately on app startup if the current time falls inside a window.
- Manual toggles (sidebar shield / `Alt+/`) remain useful and are not instantly reverted by a 30-second poll.
- Settings persist in `config.json` with atomic writes and validation; no new dependencies.

**Non-goals**

- Multiple windows per day (e.g. 09–12 and 13–17).
- Per-account schedules, timezone selection, or notifications/toasts when the schedule fires.
- Editing the schedule from inside the WhatsApp page; controls stay native.
- Changing the blur engine, selector library, or injection lifecycle.

**Anti-goals**

- The scheduler must never read or transmit chat content; it only writes the `enabled` boolean.
- It must not fight the user: a manual toggle holds until the next boundary.
- It must not broadcast on every tick — only on actual state transitions.

## 3. Constraints

- Existing architecture: `PrivacyBlurConfig` in `internal/config/config.go` is the single source of truth; `App.SetPrivacyBlurSettings` / `broadcastPrivacyBlur()` in `internal/app/app.go` already persist + broadcast + emit `privacy-blur:changed`. The scheduler must reuse this path, not invent a second one.
- Startup hooks already exist (`OnStartup` in `internal/app/app.go` starts background loops via `go …`), so a ticker loop fits the codebase.
- Frontend is vanilla JS with sub-nav Settings panels. The schedule ships as its own panel (2026-12-02 decision) rather than a block under the Privacy Blur master row, so it is not affected by the "disabled when master off" CSS rule and stays editable even when blur is off.
- `config.json` writes go through `JSONStore.update()` with atomic rename; new fields must round-trip when absent (older configs).
- `go test ./...`, `go build ./...`, frontend `npm run build` must stay green. No new modules.

## 4. Approaches (decided with the user)

| # | Approach | Trade-off | Verdict |
|---|----------|-----------|---------|
| A | One daily ON/OFF window every day (overnight supported) | Exactly the user's example; two time inputs, no day UI | Rejected — user asked for day selection |
| B | **Weekly schedule with Weekday / Weekend / Custom presets** and one ON/OFF pair | Small config (`days []int` + two strings), simple UI (3 preset buttons + 7 chips); covers "work hours only" without multiple windows | **Chosen** (user picked it and explicitly asked for the three presets) |
| C | Multiple windows per day | Most flexible; needs a list editor, reordering, overlap rules; much larger UI/config surface | Rejected for v1 |

## 5. Design decisions

### 5.1 Config

`internal/config/config.go` gains a nested struct on `PrivacyBlurConfig`:

```go
type PrivacyBlurSchedule struct {
    Enabled bool   `json:"enabled"` // schedule active
    On      string `json:"on"`      // "09:00", 24-hour, local time
    Off     string `json:"off"`     // "17:00"
    Days    []int  `json:"days"`    // Go weekday numbers: 0=Sun … 6=Sat
}
```

- `PrivacyBlurConfig` gains `Schedule PrivacyBlurSchedule `json:"schedule,omitempty"`` (value type, so an absent section is harmless).
- `DefaultPrivacyBlurConfig()` seeds `Enabled:false, On:"09:00", Off:"17:00", Days:[]int{1,2,3,4,5}` (weekdays). My call: the most common "office hours" default, and inactive until the user turns it on.
- `NormalizePrivacyBlurConfig` validates the schedule: strict `HH:MM` (00–23 / 00–59); invalid or empty times fall back to the defaults; days are deduplicated, out-of-range values dropped, result sorted. If `Enabled` is true but `Days` ends up empty, fall back to weekdays so the schedule cannot silently never fire.

### 5.2 Scheduler (Go, new file `internal/app/privacy_blur_schedule.go`)

Started from `OnStartup` next to the RAM saver: `go a.privacyBlurScheduleLoop(ctx)`.

State kept only in memory: `lastApplied bool` and `initialized bool`. No new persisted field for "last applied" — the schedule is derived from the clock and config on every app start.

`privacyBlurScheduleLoop`:

- one `time.NewTicker(30 * time.Second)` plus an immediate reconcile at startup;
- on each tick: read `config.json` via `configStore.GetPrivacyBlurSettings()`; if nil or `Schedule.Enabled == false`, clear `initialized` and do nothing;
- compute `want := scheduleActiveNow(time.Now(), sched)`;
- if `!initialized`: apply `want`, set `initialized=true`, `lastApplied=want` (startup rule);
- else if `want != lastApplied`: apply `want`, update `lastApplied`;
- else: no work, no broadcast.

`applyPrivacyBlurSchedule(want bool)`:

- reads current effective settings; if `Enabled == want`, just records `lastApplied` (no broadcast);
- otherwise merges `{"enabled": want}` via the existing `configStore.MergePrivacyBlurSettings` (atomic under the store lock) and calls the existing `a.broadcastPrivacyBlur()` → every session + Wails event sync;
- logs the transition with the local time and the schedule that caused it.

`App.SetPrivacyBlurSettings` calls a small `a.scheduleReconcileNow()` after saving (when schedule settings changed): reset `initialized` and run the same reconcile immediately, so editing ON/OFF/days takes effect at once instead of waiting for the next boundary. Manual toggles (the in-page write path) deliberately do **not** call this — a manual toggle changes `enabled` but not `lastApplied`, so the schedule reasserts only at the next real boundary.

**Window evaluation (`scheduleActiveNow`)** — pure function, unit-testable:

- `time.Local` only (the machine's clock; no timezone setting in v1).
- For ON time `HOn:MOn` on any selected weekday D, build that weekday's timestamp for yesterday, today and tomorrow (using `time.Date` + `AddDate`). OFF is the same clock time; if `Off <= On`, add 24h, so 22:00→06:00 is a single overnight window and `On == Off` means a 24-hour window for that day.
- `active` if `now >= on && now < off` for any candidate window whose ON day is selected. A window keeps running into the next day even if that next day is not selected — its own OFF time ends it. This prevents an overnight Friday window from getting stuck on through an unselected Saturday.
- Boundaries: ON inclusive, OFF exclusive (09:00:00 blur on; 17:00:00 blur off).

### 5.3 Frontend

**2026-12-02 implementation decision:** the schedule UI ships as a **standalone Settings panel** ("Automatic schedule" nav item, `<section data-panel="privacy-schedule">`, block `id="settings-privacy-schedule"`) rather than as a block inside the Privacy Blur panel under the master row. Rationale: the schedule can turn blur back on, so it must stay editable when the master blur switch is off; a separate panel avoids the disabled-sub-rows rule entirely. The controls and their full-object round-trip are otherwise exactly as specified below. Consequently the `.privacy-schedule-block` CSS override described at the end of this section is **not needed** — there is no dimmed parent to escape.

The intended layout (now in its own panel):

```
Automatic schedule                         [toggle: schedule.enabled]
Turn blur on and off at set times.
[Weekday] [Weekend] [Custom]                 (segmented preset buttons)
On   [09:00]      Off [17:00]                 (native <input type="time">)
Sun Mon Tue Wed Thu Fri Sat                   (day chips, visible for Custom only)
Manual changes stay until the next scheduled time.
```

- Presets set `days` to `[1..5]`, `[0,6]`, or keep the user's selection; clicking a day chip switches the active preset to `Custom`.
- Every control commits a **full-object round-trip** through the existing `handlers.onPrivacyBlurChange({...privacy, schedule:{...}})` path — no new binding.
- `updatePrivacyBlurControls(settings)` re-seeds the new controls from the event payload; a preset is derived from `days` (weekday/weekend/custom) rather than stored separately.
- CSS exception is unnecessary in the shipped layout: the standalone panel is not inside `#settings-privacy-blur-group`, so `.settings-group-disabled` never dims it. The schedule controls remain editable while the master blur switch is OFF, which is required because the schedule can re-enable it.

### 5.4 Docs & tests

- Update `docs/privacy-blur-engine.md` with the schedule section and the config keys; update `README.md` Privacy Blur paragraph with one sentence.
- Go tests: config round-trip/normalization for schedule; pure table tests for `scheduleActiveNow` (normal day, unselected day, weekend preset, overnight, `On==Off`, boundaries); app-level tests with the existing `fakeHost` for startup application and "manual toggle not reverted at next tick".
- Frontend: no test runner — verify with the production-bundle browser preview (mock bridge) that presets/chips/time inputs round-trip, then manual QA in the real app.

## 5.5 Resolutions to builder-check questions

1. **Schedule owns `enabled`.** On every tick compute `want := scheduleActiveNow(on, off, day)`. If `Schedule.Enabled == false` or nil → clear `initialized` and do nothing (idle). Otherwise: if `!initialized` → apply `want` unconditionally and set `initialized=true`; else if `want != lastApplied` → apply `want` and update `lastApplied`; else no work.
2. **Manual toggle vs schedule at boundaries.** Manual paths (`handlePrivacyBlurWrite`, sidebar shield, `Alt+/` → `SetPrivacyBlurSettings`) deliberately do **not** call `scheduleReconcileNow`. They only flip `enabled` in the store and broadcast. The scheduler re-applies `want` at its next tick (30 s) and also resets `initialized` when it sees schedule changes via `scheduleReconcileNow`.
3. **`scheduleReconcileNow`** is new: called by `SetPrivacyBlurSettings` after saving (when schedule settings changed). It diffs the current `schedule` sub-object against the pre-save value; if different → reset `initialized` and run reconcile immediately.
4. **In-page `Alt+/` path** — goes through `handlePrivacyBlurWrite`/`SetPrivacyBlurSettings`, which invokes `scheduleReconcileNow()`. So it triggers reconciliation, but only because it's a full config write; toggling just `enabled` does not. Distinguish by diffing the whole `PrivacyBlurConfig`, not by touching only `enabled`.
5. **30-second tick when `Schedule.Enabled == false`** — idle loop stops; clears `initialized` so the next real boundary (or restart) re-evaluates. No polling writes.
6. **Preset derivation** — preset buttons derive from `Days []int` stored per session; clicking a chip sets a local `custom` flag. On re-seed from the event payload, re-derive only if `days` differs from what was last applied. Component-local state in the standalone schedule panel; not persisted separately.
7. **Missing schedule block in UI** — guard with `if (block)` like the existing rows; absent → no-op (no crash).

## 6. Calls made (my call, correct me)

- Master switch stays the final persisted `enabled`; the schedule only writes that one boolean.
- Manual toggle holds until the next boundary; the scheduler does not re-read `enabled` to decide (it uses its own `lastApplied`).
- Startup evaluates the schedule immediately and applies it if different.
- Schedule edits re-evaluate immediately.
- 30-second poll, local time, no timezone UI, overnight and 24-hour windows supported.
- Default (inactive) schedule: weekdays 09:00–17:00; presets are UI-only, only `days` is stored.
- Schedule controls stay editable when the master blur switch is off.

## 7. Risks / follow-ups

- Clock changes (DST / manual time change) are handled naturally by evaluating against `time.Now()` each tick; no timer drift beyond 30 s.
- If the user manually toggles at exactly a boundary, the final state depends on which write lands last — acceptable, one-second race.
- Follow-ups out of scope: multiple windows, per-account schedules, schedule-change notifications.
