//go:build linux

package app

import (
	"flag"
	"fmt"
	"os"
	"testing"

	"wassap-desktop/internal/platform/linux/webkitgtk"
)

// TestMain runs the GTK main loop that Wails provides in the real app. Without
// a display, the tests that open sessions are skipped.
func TestMain(m *testing.M) {
	flag.Parse()
	if !webkitgtk.StartTestLoop() {
		fmt.Println("no display: skipping session tests; run under xvfb-run to include them")
		_ = flag.Set("test.skip", "^(TestApp_OpenAndCloseAccount|TestApp_AccountManagementLifecycle|TestApp_ActiveAccountPersistenceAndSwitching)$")
	}
	os.Exit(m.Run())
}
