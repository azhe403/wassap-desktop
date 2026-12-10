//go:build !windows

package diskguard

// DiskUsage is unavailable off Windows; a zero total disables the guard.
func DiskUsage(string) (used, total uint64, err error) {
	return 0, 0, nil
}
