// Package oslock provides the Linux cross-process lock used to guarantee that
// a browser profile is opened by one process at a time.
//
// The lock is a flock on the file, which the kernel releases when the process
// dies, so a crash never leaves a profile blocked.
package oslock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"wassap-desktop/internal/browser"
)

// File is one held lock.
type File struct {
	file *os.File
}

// Lock opens path, creating it when needed, and takes an exclusive lock. It
// returns an error wrapping browser.ErrProfileBusy when the lock is held.
func Lock(path string) (browser.Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("oslock: cannot prepare %s: %w", path, err)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("oslock: cannot open %s: %w", path, err)
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w: %s", browser.ErrProfileBusy, path)
		}
		return nil, fmt.Errorf("oslock: cannot lock %s: %w", path, err)
	}
	return &File{file: f}, nil
}

// TryLock implements browser.Lock: Lock already took the lock.
func (l *File) TryLock(string) error { return nil }

// Unlock releases the lock by closing the only descriptor that holds it.
func (l *File) Unlock() error { return l.file.Close() }
