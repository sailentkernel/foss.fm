package historyimport

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const sqliteWorkerCommand = "--internal-maloja-sqlite-worker"

var errSQLiteWorker = errors.New("The Maloja SQLite backup could not be processed within the server's import limits.")

type sqliteWorkerResult struct {
	Error    string
	TooLarge bool
}

func (b *Batch) malojaSQLite(ctx context.Context, input io.Reader) error {
	file, err := os.CreateTemp("", "viewer-maloja-*.sqlite")
	if err != nil {
		return errors.New("The server could not stage the Maloja SQLite backup.")
	}
	defer os.Remove(file.Name())
	size, copyErr := io.Copy(file, io.LimitReader(input, MaxBytes+1))
	closeErr := file.Close()
	if copyErr != nil {
		return fmt.Errorf("The Maloja SQLite backup could not be read: %w", copyErr)
	}
	if size > MaxBytes {
		return errors.New("Choose a file no larger than 48 MiB.")
	}
	if closeErr != nil {
		return errors.New("The server could not stage the Maloja SQLite backup.")
	}
	path, err := filepath.Abs(file.Name())
	if err != nil {
		return errSQLiteWorker
	}
	executable, err := os.Executable()
	if err != nil {
		return errSQLiteWorker
	}

	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, sqliteWorkerCommand, path)
	// The importer needs neither the web server's credentials nor its settings.
	cmd.Env = []string{"GOMAXPROCS=1", "GOMEMLIMIT=192MiB"}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return errSQLiteWorker
	}
	if err := cmd.Start(); err != nil {
		return errSQLiteWorker
	}
	stop := context.AfterFunc(ctx, func() { stdout.Close() })
	defer stop()
	listens, readErr := readSQLiteWorker(stdout)
	if errors.Is(readErr, errSQLiteWorker) {
		cancel()
	}
	if err := cmd.Wait(); err != nil {
		return errSQLiteWorker
	}
	if readErr != nil {
		return readErr
	}
	b.count = len(listens)
	b.Files = append(b.Files, listens)
	return nil
}

func readSQLiteWorker(output io.Reader) ([]store.ListenInput, error) {
	scanner := bufio.NewScanner(output)
	// A single record can contain 64 track credits and 64 album credits,
	// each up to 4096 bytes and up to six JSON bytes per source byte.
	scanner.Buffer(make([]byte, 4096), 4<<20)
	var result sqliteWorkerResult
	if !scanner.Scan() || json.Unmarshal(scanner.Bytes(), &result) != nil {
		return nil, errSQLiteWorker
	}
	if result.TooLarge {
		return nil, ErrSQLiteImportSize
	}
	if result.Error != "" {
		return nil, errors.New(result.Error)
	}
	budget := maxSQLiteDecodedBytes
	var listens []store.ListenInput
	for scanner.Scan() {
		var listen store.ListenInput
		if len(listens) == maxRows || json.Unmarshal(scanner.Bytes(), &listen) != nil {
			return nil, errSQLiteWorker
		}
		budget -= 192 + len(listen.Title)
		if listen.Album != nil {
			budget -= len(*listen.Album)
		}
		for _, credits := range [][]string{listen.Artists, listen.AlbumArtists} {
			for _, name := range credits {
				budget -= 32 + len(name)
			}
		}
		if budget < 0 {
			return nil, errSQLiteWorker
		}
		listens = append(listens, listen)
	}
	if scanner.Err() != nil {
		return nil, errSQLiteWorker
	}
	return listens, nil
}

// RunSQLiteWorker handles the internal subprocess command before server setup.
func RunSQLiteWorker(args []string, output io.Writer) (bool, error) {
	if len(args) != 2 || args[0] != sqliteWorkerCommand {
		return false, nil
	}
	encoder := json.NewEncoder(output)
	if err := limitSQLiteWorker(); err != nil {
		return true, encoder.Encode(sqliteWorkerResult{Error: err.Error()})
	}

	var batch Batch
	if err := batch.readMalojaSQLite(context.Background(), args[1]); err != nil {
		return true, encoder.Encode(sqliteWorkerResult{Error: err.Error(), TooLarge: errors.Is(err, ErrSQLiteImportSize)})
	}
	if err := encoder.Encode(sqliteWorkerResult{}); err != nil {
		return true, err
	}
	for _, listen := range batch.Files[0] {
		if err := encoder.Encode(listen); err != nil {
			return true, err
		}
	}
	return true, nil
}
