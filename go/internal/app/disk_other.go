//go:build !windows

package app

import "syscall"

func diskUsage(path string) (float64, float64, float64) {
	var stats syscall.Statfs_t
	if err := syscall.Statfs(path, &stats); err != nil || stats.Blocks == 0 {
		return 0, 0, 0
	}
	total := float64(stats.Blocks) * float64(stats.Bsize)
	free := float64(stats.Bavail) * float64(stats.Bsize)
	const gigabyte = 1024 * 1024 * 1024
	return round1(free / gigabyte), round1(total / gigabyte), round1((total - free) * 100 / total)
}
