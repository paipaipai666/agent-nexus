//go:build windows

package app

import (
	"golang.org/x/sys/windows"
)

func diskUsage(path string) (float64, float64, float64) {
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, 0
	}
	var freeAvailable, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(pointer, &freeAvailable, &total, &free); err != nil {
		return 0, 0, 0
	}
	if total == 0 {
		return 0, 0, 0
	}
	const gigabyte = 1024 * 1024 * 1024
	used := total - free
	return round1(float64(free) / gigabyte), round1(float64(total) / gigabyte),
		round1(float64(used) * 100 / float64(total))
}
