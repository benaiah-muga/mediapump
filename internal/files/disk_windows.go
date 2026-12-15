//go:build windows

package files

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// DiskUsage returns available and total bytes for the volume containing path.
func DiskUsage(path string) (free, total uint64, err error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var freeAvailable, totalBytes, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &freeAvailable, &totalBytes, &totalFree); err != nil {
		return 0, 0, err
	}
	return freeAvailable, totalBytes, nil
}
