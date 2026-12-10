//go:build windows

package autostart

import (
	"fmt"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func TestCommandLine(t *testing.T) {
	exe := `C:\path\to\Wassap Desktop\wassap-desktop.exe`
	want := `"C:\path\to\Wassap Desktop\wassap-desktop.exe"`
	if got := commandLine(exe); got != want {
		t.Errorf("commandLine() = %q, want %q", got, want)
	}
}

// newTestEntry returns an entry backed by a throwaway key under HKCU so the
// real Run key is never touched by tests.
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
	cmd := `"C:\path\to\wassap-desktop.exe"`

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

	// matching + on: stays correct
	if err := e.reconcile(true, cmd); err != nil {
		t.Fatalf("matching+on: %v", err)
	}
	if got, _, _ := e.read(); got != cmd {
		t.Errorf("matching+on: got %q, want %q", got, cmd)
	}

	// stale + on: rewritten
	stale := `"C:\path\to\old-wassap-desktop.exe"`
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

	// wrong type + on: rewritten as a string
	k, _, err := registry.CreateKey(e.root, e.subKey, windows.KEY_SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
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
