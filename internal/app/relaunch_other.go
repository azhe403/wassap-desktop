//go:build !windows

package app

import (
	"fmt"
	"os"
	"time"
)

// WaitForPID blocks until the parent process pid exits, or fails after 60
// seconds. The relaunch helper is started by the app it waits for, so losing
// that parent means the app is gone, along with its single-instance lock.
// Unlike probing the pid, this also holds while the app is still a zombie.
func WaitForPID(pid int) error {
	for deadline := time.Now().Add(time.Minute); os.Getppid() == pid; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for pid %d to exit", pid)
		}
	}
	return nil
}
