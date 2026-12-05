package recorder

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestOpenPoolsUsesSingleWriterAndBoundedReadOnlyPool(t *testing.T) {
	pools, err := OpenPools(context.Background(), filepath.Join(t.TempDir(), "capture.sqlite3"), ProfileDesktop)
	if err != nil {
		t.Fatal(err)
	}
	defer pools.Close()

	writeStats, readStats := pools.Stats()
	if writeStats.MaxOpenConnections != 1 {
		t.Fatalf("writer max connections = %d, want 1", writeStats.MaxOpenConnections)
	}
	if readStats.MaxOpenConnections < 1 || readStats.MaxOpenConnections > 4 {
		t.Fatalf("read max connections = %d, want 1..4", readStats.MaxOpenConnections)
	}

	if err := pools.WithWrite(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO sessions(session_uid, protocol, target, started_at) VALUES ('pool-uid', 'serial', 'COM1', 1)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := pools.WithRead(context.Background(), func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM sessions WHERE session_uid='pool-uid'`).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			return errors.New("read pool did not see committed writer transaction")
		}
		_, err := tx.Exec(`INSERT INTO sessions(session_uid, protocol, target, started_at) VALUES ('forbidden', 'serial', 'COM2', 2)`)
		if err == nil {
			return errors.New("read pool allowed a write")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPoolsCloseWaitsForReadAndRejectsNewOperations(t *testing.T) {
	pools, err := OpenPools(context.Background(), filepath.Join(t.TempDir(), "capture.sqlite3"), ProfileDesktop)
	if err != nil {
		t.Fatal(err)
	}
	if err := pools.Close(); err != nil {
		t.Fatal(err)
	}
	if err := pools.WithRead(context.Background(), func(*sql.Tx) error { return nil }); err == nil {
		t.Fatal("read succeeded after close")
	}
	if err := pools.WithWrite(context.Background(), func(*sql.Tx) error { return nil }); err == nil {
		t.Fatal("write succeeded after close")
	}
}
