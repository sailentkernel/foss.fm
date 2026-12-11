package historyimport

import "golang.org/x/sys/unix"

func limitSQLiteWorker() error {
	// Bound CPU time and writable data, and allow space for Go's virtual
	// address reservations. The parent enforces an independent wall deadline.
	for resource, limit := range map[int]uint64{
		unix.RLIMIT_CPU:  30,
		unix.RLIMIT_DATA: 512 << 20,
		unix.RLIMIT_AS:   2 << 30,
		unix.RLIMIT_CORE: 0,
	} {
		if err := unix.Setrlimit(resource, &unix.Rlimit{Cur: limit, Max: limit}); err != nil {
			return errSQLiteWorker
		}
	}
	return nil
}
