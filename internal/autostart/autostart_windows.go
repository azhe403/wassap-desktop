//go:build windows

// Package autostart keeps the app's Windows login entry in sync with the
// stored preference. Off Windows it is a no-op.
package autostart

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	runKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	valueName = "Wassap Desktop"
)

// commandLine returns the Run value data for exe: the path quoted, so a path
// containing spaces still launches the right binary.
func commandLine(exe string) string {
	return `"` + exe + `"`
}

// entry addresses one registry value.
type entry struct {
	root   registry.Key
	subKey string
	name   string
}

// read returns the value and whether a string value exists. A missing key or
// value is ("", false, nil); a non-string value is ("", true, nil) so the
// caller rewrites it; any other error is returned.
func (e entry) read() (string, bool, error) {
	k, err := registry.OpenKey(e.root, e.subKey, windows.KEY_QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer k.Close()

	v, _, err := k.GetStringValue(e.name)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if errors.Is(err, registry.ErrUnexpectedType) {
		return "", true, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// write creates the key if needed and stores cmd as a REG_SZ value.
func (e entry) write(cmd string) error {
	k, _, err := registry.CreateKey(e.root, e.subKey, windows.KEY_SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(e.name, cmd)
}

// remove deletes the value, treating a missing key or value as success.
func (e entry) remove() error {
	k, err := registry.OpenKey(e.root, e.subKey, windows.KEY_SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(e.name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// reconcile makes the stored value match enabled: present and equal to cmd
// when enabled, absent when disabled. It is idempotent.
func (e entry) reconcile(enabled bool, cmd string) error {
	cur, present, err := e.read()
	if err != nil {
		return err
	}
	if !enabled {
		if !present {
			return nil
		}
		return e.remove()
	}
	if present && cur == cmd {
		return nil
	}
	return e.write(cmd)
}

// Apply reconciles the HKCU Run entry with enabled for the running executable.
func Apply(enabled bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	e := entry{root: registry.CURRENT_USER, subKey: runKey, name: valueName}
	return e.reconcile(enabled, commandLine(exe))
}
