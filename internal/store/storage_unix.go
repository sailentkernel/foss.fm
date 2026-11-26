//go:build linux || darwin || freebsd

package store

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

func availableHistorySpace(path string) (uint64, error) {
	var stats unix.Statfs_t
	if err := unix.Statfs(filepath.Dir(path), &stats); err != nil {
		return 0, err
	}
	if stats.Bavail <= 0 {
		return 0, nil
	}
	return uint64(stats.Bavail) * uint64(stats.Bsize), nil
}
