//go:build !windows

package autostart

// Apply is a no-op off Windows; the preference is still persisted.
func Apply(enabled bool) error { return nil }
