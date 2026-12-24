package app

import (
	"testing"
	"time"

	"wassap-desktop/internal/config"
)

func TestScheduleActiveNow(t *testing.T) {
	// 2026-12-02 is a Wednesday.
	wed := time.Date(2026, 12, 2, 0, 0, 0, 0, time.Local)
	loc := time.Local

	cases := []struct {
		name string
		now  time.Time
		on   string
		off  string
		days []int
		want bool
	}{
		{"normal inside window", time.Date(2026, 12, 2, 10, 0, 0, 0, loc), "09:00", "17:00", []int{3}, true},
		{"before on", time.Date(2026, 12, 2, 8, 59, 59, 0, loc), "09:00", "17:00", []int{3}, false},
		{"on inclusive", time.Date(2026, 12, 2, 9, 0, 0, 0, loc), "09:00", "17:00", []int{3}, true},
		{"off exclusive", time.Date(2026, 12, 2, 17, 0, 0, 0, loc), "09:00", "17:00", []int{3}, false},
		{"unselected day", time.Date(2026, 12, 2, 10, 0, 0, 0, loc), "09:00", "17:00", []int{1, 2, 4}, false},
		{"weekend preset", time.Date(2026, 12, 6, 10, 0, 0, 0, loc), "09:00", "17:00", []int{0, 6}, true},
		{"overnight same day", time.Date(2026, 12, 2, 23, 0, 0, 0, loc), "22:00", "06:00", []int{3}, true},
		{"overnight next day", time.Date(2026, 12, 3, 3, 0, 0, 0, loc), "22:00", "06:00", []int{3}, true},
		{"overnight ends", time.Date(2026, 12, 3, 6, 0, 0, 0, loc), "22:00", "06:00", []int{3}, false},
		{"overnight selected-on-day unselected-next", time.Date(2026, 12, 3, 3, 0, 0, 0, loc), "22:00", "06:00", []int{3}, true},
		{"24h On==Off", time.Date(2026, 12, 2, 10, 0, 0, 0, loc), "09:00", "09:00", []int{3}, true},
		{"24h On==Off at boundary", time.Date(2026, 12, 2, 9, 0, 0, 0, loc), "09:00", "09:00", []int{3}, true},
		{"invalid on", time.Date(2026, 12, 2, 10, 0, 0, 0, loc), "9am", "17:00", []int{3}, false},
		{"invalid off", time.Date(2026, 12, 2, 10, 0, 0, 0, loc), "09:00", "25:00", []int{3}, false},
		{"empty days", time.Date(2026, 12, 2, 10, 0, 0, 0, loc), "09:00", "17:00", nil, false},
		{"empty times", time.Date(2026, 12, 2, 10, 0, 0, 0, loc), "", "", []int{3}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := scheduleActiveNow(tc.now, tc.on, tc.off, tc.days); got != tc.want {
				t.Fatalf("scheduleActiveNow(%v, %q,%q,%v)=%v want %v", tc.now, tc.on, tc.off, tc.days, got, tc.want)
			}
		})
	}
	_ = wed
}

func schedCfg(on, off string, days []int) config.PrivacyBlurConfig {
	c := config.DefaultPrivacyBlurConfig()
	c.Schedule = config.PrivacyBlurSchedule{Enabled: true, Windows: []config.PrivacyBlurWindow{{On: on, Off: off}}, Days: days}
	return c
}

func TestReconcileAppliesOnStartup(t *testing.T) {
	app, host, store := newPrivacyTestApp(t)
	if err := store.SetPrivacyBlurSettings(schedCfg("09:00", "17:00", []int{3})); err != nil {
		t.Fatal(err)
	}
	// Wednesday 10:00 inside window.
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local)
	app.schedMu.Lock()
	app.reconcileScheduleLocked(now, app.effectivePrivacyBlur())
	app.schedMu.Unlock()

	got, _ := store.GetPrivacyBlurSettings()
	if !got.Enabled {
		t.Fatalf("schedule should enable blur inside window; got %+v", got)
	}
	if host.count() == 0 {
		t.Fatal("expected a broadcast on startup reconcile")
	}
}

func TestReconcileMultipleWindows(t *testing.T) {
	app, _, store := newPrivacyTestApp(t)
	c := schedCfg("08:00", "11:00", []int{3})
	c.Schedule.Windows = append(c.Schedule.Windows, config.PrivacyBlurWindow{On: "13:00", Off: "16:00"})
	if err := store.SetPrivacyBlurSettings(c); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		hour int
		want bool
	}{{7, false}, {8, true}, {11, false}, {12, false}, {13, true}, {16, false}} {
		now := time.Date(2026, 12, 2, step.hour, 0, 0, 0, time.Local)
		app.schedMu.Lock()
		app.reconcileScheduleLocked(now, app.effectivePrivacyBlur())
		app.schedMu.Unlock()
		if got, _ := store.GetPrivacyBlurSettings(); got.Enabled != step.want {
			t.Fatalf("%02d:00: enabled=%v want %v", step.hour, got.Enabled, step.want)
		}
	}
}

func TestManualToggleHoldsUntilNextBoundary(t *testing.T) {
	app, _, store := newPrivacyTestApp(t)
	if err := store.SetPrivacyBlurSettings(schedCfg("09:00", "17:00", []int{3})); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local)

	// Scheduler applies ON inside window.
	app.schedMu.Lock()
	app.reconcileScheduleLocked(now, app.effectivePrivacyBlur())
	app.schedMu.Unlock()
	if got, _ := store.GetPrivacyBlurSettings(); !got.Enabled {
		t.Fatalf("scheduler should turn ON; got %+v", got)
	}

	// User manually turns OFF mid-window.
	if _, err := store.MergePrivacyBlurSettings(map[string]any{"enabled": false}); err != nil {
		t.Fatal(err)
	}

	// Next tick 5 minutes later, still inside window: scheduler must NOT revert.
	app.schedMu.Lock()
	app.reconcileScheduleLocked(now.Add(5*time.Minute), app.effectivePrivacyBlur())
	app.schedMu.Unlock()
	if got, _ := store.GetPrivacyBlurSettings(); got.Enabled {
		t.Fatalf("manual toggle should hold until next boundary; got %+v", got)
	}

	// Crossing OFF boundary at 17:00 applies OFF; crossing ON next day applies ON.
	off := time.Date(2026, 12, 2, 17, 0, 0, 0, time.Local)
	app.schedMu.Lock()
	app.reconcileScheduleLocked(off, app.effectivePrivacyBlur())
	app.schedMu.Unlock()
	// still off (manual off already); then next Wednesday ON re-applies ON.
	on := time.Date(2026, 12, 9, 9, 0, 0, 0, time.Local)
	app.schedMu.Lock()
	app.reconcileScheduleLocked(on, app.effectivePrivacyBlur())
	app.schedMu.Unlock()
	if got, _ := store.GetPrivacyBlurSettings(); !got.Enabled {
		t.Fatalf("next ON boundary should re-apply ON; got %+v", got)
	}
}

func TestRestartRespectsSchedule(t *testing.T) {
	app, _, store := newPrivacyTestApp(t)
	if err := store.SetPrivacyBlurSettings(schedCfg("09:00", "17:00", []int{3})); err != nil {
		t.Fatal(err)
	}
	// Simulate user manually ON at 08:00, then restart at 08:30 (before window).
	if _, err := store.MergePrivacyBlurSettings(map[string]any{"enabled": true}); err != nil {
		t.Fatal(err)
	}
	app.schedInitialized = false // fresh restart
	now := time.Date(2026, 12, 2, 8, 30, 0, 0, time.Local)
	app.schedMu.Lock()
	app.reconcileScheduleLocked(now, app.effectivePrivacyBlur())
	app.schedMu.Unlock()
	// schedule active=false outside window => forces OFF on startup.
	if got, _ := store.GetPrivacyBlurSettings(); got.Enabled {
		t.Fatalf("restart outside window should apply schedule OFF; got %+v", got)
	}
}

func TestScheduleDisabledIdle(t *testing.T) {
	app, host, store := newPrivacyTestApp(t)
	c := config.DefaultPrivacyBlurConfig()
	c.Enabled = true
	if err := store.SetPrivacyBlurSettings(c); err != nil {
		t.Fatal(err)
	}
	before := host.count()
	app.schedMu.Lock()
	app.reconcileScheduleLocked(time.Now(), app.effectivePrivacyBlur())
	app.schedMu.Unlock()
	if host.count() != before {
		t.Fatalf("disabled schedule should be idle; broadcasts %d->%d", before, host.count())
	}
}

func TestNormalizeScheduleFallback(t *testing.T) {
	c := config.DefaultPrivacyBlurConfig()
	c.Schedule = config.PrivacyBlurSchedule{Enabled: true, Windows: []config.PrivacyBlurWindow{{On: "bad", Off: "25:00"}}, Days: []int{9, -1, 3, 3}}
	got := config.NormalizePrivacyBlurConfig(c).Schedule
	if len(got.Windows) != 1 || got.Windows[0] != (config.PrivacyBlurWindow{On: "09:00", Off: "17:00"}) {
		t.Fatalf("invalid times should fall back; got %+v", got)
	}
	if len(got.Days) != 1 || got.Days[0] != 3 {
		t.Fatalf("days should dedup/drop out-of-range; got %v", got.Days)
	}
	c.Schedule.Days = nil
	c.Schedule.Enabled = true
	got = config.NormalizePrivacyBlurConfig(c).Schedule
	if len(got.Days) != 5 {
		t.Fatalf("active schedule with empty days should fall back to weekdays; got %v", got.Days)
	}
}
