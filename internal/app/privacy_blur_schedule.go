package app

import (
	"context"
	"log"
	"time"

	"wassap-desktop/internal/config"
)

// privacyBlurScheduleTickInterval is how often the scheduler re-evaluates the
// weekly schedule. Boundary precision is therefore ±30s.
const privacyBlurScheduleTickInterval = 30 * time.Second

// privacyBlurScheduleLoop runs as a background goroutine. It immediately
// reconciles once at startup, then every privacyBlurScheduleTickInterval. It
// only ever writes the `enabled` boolean; manual toggles (sidebar shield,
// Alt+/, master row) flip `enabled` in the store and are not reverted at the
// next tick — only at the next real schedule boundary.
func (a *App) privacyBlurScheduleLoop(ctx context.Context) {
	// Immediate reconcile so a restart inside a window applies immediately.
	a.schedMu.Lock()
	a.reconcileScheduleLocked(time.Now(), a.effectivePrivacyBlur())
	a.schedMu.Unlock()

	ticker := time.NewTicker(privacyBlurScheduleTickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.schedMu.Lock()
			a.reconcileScheduleLocked(time.Now(), a.effectivePrivacyBlur())
			a.schedMu.Unlock()
		}
	}
}

// scheduleReconcileNow re-evaluates the schedule immediately. Called after
// SetPrivacyBlurSettings persists so schedule edits take effect without
// waiting for the next tick. Manual `enabled` toggles do not call this.
func (a *App) scheduleReconcileNow() {
	a.schedMu.Lock()
	defer a.schedMu.Unlock()
	a.reconcileScheduleLocked(time.Now(), a.effectivePrivacyBlur())
}

func (a *App) reconcileScheduleLocked(now time.Time, cfg config.PrivacyBlurConfig) {
	sched := cfg.Schedule
	if !sched.Enabled {
		a.schedInitialized = false
		return
	}
	want := false
	for _, w := range sched.Windows {
		if scheduleActiveNow(now, w.On, w.Off, sched.Days) {
			want = true
			break
		}
	}
	if !a.schedInitialized || want != a.schedLastApplied {
		// Only record the transition after the write succeeds. A failed merge
		// must leave lastApplied untouched so the next tick retries.
		if a.applySchedule(want) {
			a.schedInitialized = true
			a.schedLastApplied = want
		}
	}
}

// applySchedule persists enabled=want and broadcasts. It deliberately uses
// MergePrivacyBlurSettings + broadcastPrivacyBlur directly rather than
// SetPrivacyBlurSettings, so it never re-enters scheduleReconcileNow. If the
// stored value already matches, nothing is written or broadcast. It reports
// whether the state is now in effect (already matching counts as success).
func (a *App) applySchedule(want bool) bool {
	if a.effectivePrivacyBlur().Enabled == want {
		return true
	}
	if _, err := a.configStore.MergePrivacyBlurSettings(map[string]any{"enabled": want}); err != nil {
		log.Printf("privacyblur schedule: merge failed: %v", err)
		return false
	}
	a.broadcastPrivacyBlur()
	log.Printf("privacyblur schedule: enabled=%v at %s", want, time.Now().Format(time.RFC3339))
	return true
}

type hhmm struct {
	hh int
	mm int
}

func parseHHMM(s string) (hhmm, bool) {
	if len(s) != 5 || s[2] != ':' {
		return hhmm{}, false
	}
	if s[0] < '0' || s[0] > '9' || s[1] < '0' || s[1] > '9' || s[3] < '0' || s[3] > '9' || s[4] < '0' || s[4] > '9' {
		return hhmm{}, false
	}
	h := int(s[0]-'0')*10 + int(s[1]-'0')
	m := int(s[3]-'0')*10 + int(s[4]-'0')
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return hhmm{}, false
	}
	return hhmm{hh: h, mm: m}, true
}

// scheduleActiveNow evaluates a single time window: it reports whether `now`
// (local time) falls inside it for any selected ON day. ON inclusive, OFF exclusive. If
// Off <= On, the window spills into the next day (overnight); On == Off is a
// 24-hour window. A window keeps running into the next day even if that day
// isn't selected. Invalid times or empty days => false.
func scheduleActiveNow(now time.Time, on, off string, days []int) bool {
	onClock, okOn := parseHHMM(on)
	offClock, okOff := parseHHMM(off)
	if !okOn || !okOff {
		return false
	}
	selected := make(map[int]bool, len(days))
	for _, d := range days {
		if d >= 0 && d <= 6 {
			selected[d] = true
		}
	}
	if len(selected) == 0 {
		return false
	}
	loc := now.Location()
	base := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	for offset := -1; offset <= 1; offset++ {
		day := base.AddDate(0, 0, offset)
		if !selected[int(day.Weekday())] {
			continue
		}
		onDay := time.Date(day.Year(), day.Month(), day.Day(), onClock.hh, onClock.mm, 0, 0, loc)
		offDay := time.Date(day.Year(), day.Month(), day.Day(), offClock.hh, offClock.mm, 0, 0, loc)
		if !offDay.After(onDay) {
			// Overnight window: end at the OFF clock on the NEXT local day.
			// Adding a fixed 24h would drift by an hour across a DST change;
			// AddDate + time.Date keeps the local wall-clock boundary intact.
			next := day.AddDate(0, 0, 1)
			offDay = time.Date(next.Year(), next.Month(), next.Day(), offClock.hh, offClock.mm, 0, 0, loc)
		}
		if !now.Before(onDay) && now.Before(offDay) {
			return true
		}
	}
	return false
}
