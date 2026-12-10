//go:build windows

package diskguard

import (
	"fmt"
	"path/filepath"
	"syscall"
	"unsafe"
)

var procGetDiskFreeSpaceEx = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

// DiskUsage asks Windows for the space of the volume holding path.
func DiskUsage(path string) (used, total uint64, err error) {
	vol := filepath.VolumeName(path)
	if vol == "" {
		return 0, 0, fmt.Errorf("diskguard: no volume in %q", path)
	}
	root, err := syscall.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return 0, 0, err
	}
	var freeToCaller, totalBytes, freeBytes uint64
	r1, _, callErr := procGetDiskFreeSpaceEx.Call(
		uintptr(unsafe.Pointer(root)),
		uintptr(unsafe.Pointer(&freeToCaller)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&freeBytes)),
	)
	if r1 == 0 {
		return 0, 0, callErr
	}
	return totalBytes - freeBytes, totalBytes, nil
}
