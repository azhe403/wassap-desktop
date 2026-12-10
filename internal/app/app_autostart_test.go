package app

import (
	"errors"
	"path/filepath"
	"testing"

	"wassap-desktop/internal/appdirs"
	"wassap-desktop/internal/config"
)

func newAutoStartTestApp(t *testing.T) (*App, config.Store) {
	t.Helper()
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	return &App{configStore: store, build: VersionInfo{Version: "1.0.0"}}, store
}

// TestNewReconcilesAutoStartOnlyForReleaseBuilds pins the startup guard: an
// unstamped or dev build must never touch the login entry, and a release
// build reconciles it against the stored preference.
func TestNewReconcilesAutoStartOnlyForReleaseBuilds(t *testing.T) {
	var calls []bool
	restore := applyAutoStart
	applyAutoStart = func(enabled bool) error { calls = append(calls, enabled); return nil }
	t.Cleanup(func() { applyAutoStart = restore })

	dirs := appdirs.Under(t.TempDir())
	New(dirs, false, VersionInfo{})
	New(dirs, false, VersionInfo{Version: "dev"})
	if len(calls) != 0 {
		t.Fatalf("login entry touched for unstamped/dev builds: %v", calls)
	}

	New(dirs, false, VersionInfo{Version: "1.2.3"})
	if len(calls) != 1 || calls[0] != false {
		t.Fatalf("release build reconcile calls = %v, want [false]", calls)
	}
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
	// A store whose path is a directory makes every read/save fail.
	app := &App{configStore: config.NewStore(t.TempDir()), build: VersionInfo{Version: "1.0.0"}}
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
