//go:build !linux && !darwin && !freebsd && !windows

package store

import "math"

func availableHistorySpace(string) (uint64, error) { return math.MaxUint64, nil }
