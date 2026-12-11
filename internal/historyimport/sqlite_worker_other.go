//go:build !linux

package historyimport

import "errors"

func limitSQLiteWorker() error {
	return errors.New("Maloja SQLite backup imports require a Linux server. Use a Maloja JSON export on this server.")
}
