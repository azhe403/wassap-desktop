//go:build !windows

package app

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// TestWaitForPID starts this test binary again from a shell that lives for a
// second, and checks that the wait ends after the shell does.
func TestWaitForPID(t *testing.T) {
	if parent := os.Getenv("WAIT_FOR_PID"); parent != "" {
		pid, err := strconv.Atoi(parent)
		if err != nil || os.Getppid() != pid {
			t.Fatalf("parent = %d, want %s", os.Getppid(), parent)
		}
		if err := WaitForPID(pid); err != nil {
			t.Fatal(err)
		}
		os.Stdout.WriteString("parent gone\n")
		return
	}
	script := `WAIT_FOR_PID=$$ "$0" -test.run='^TestWaitForPID$' & sleep 1; echo exiting`
	out, err := exec.Command("sh", "-c", script, os.Args[0]).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !strings.Contains(string(out), "exiting\nparent gone") {
		t.Errorf("the wait did not end after the parent: %s", out)
	}
}
