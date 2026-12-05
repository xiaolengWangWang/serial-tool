package core

import (
	"context"
	"database/sql"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func createLegacyV16TestDB(t *testing.T, withPacketMetadata bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "serial-data-20261205-001.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec("CREATE TABLE sessions (id INTEGER PRIMARY KEY AUTOINCREMENT, started_at TEXT NOT NULL, ended_at TEXT, mode TEXT NOT NULL, endpoint TEXT NOT NULL, parameters TEXT NOT NULL)")
	if err != nil {
		t.Fatal(err)
	}
	if withPacketMetadata {
		_, err = db.Exec("CREATE TABLE received_data (id INTEGER PRIMARY KEY AUTOINCREMENT, session_id INTEGER NOT NULL, received_at TEXT NOT NULL, source TEXT NOT NULL, size_bytes INTEGER NOT NULL, raw_data BLOB NOT NULL, text_data TEXT, is_utf8 INTEGER NOT NULL DEFAULT 1, packet_id TEXT NOT NULL DEFAULT '', direction TEXT NOT NULL DEFAULT '', transport TEXT NOT NULL DEFAULT '', connection_id TEXT NOT NULL DEFAULT '', endpoint TEXT NOT NULL DEFAULT '', leg TEXT NOT NULL DEFAULT '', session_key TEXT NOT NULL DEFAULT '')")
	} else {
		_, err = db.Exec("CREATE TABLE received_data (id INTEGER PRIMARY KEY AUTOINCREMENT, session_id INTEGER NOT NULL, received_at TEXT NOT NULL, source TEXT NOT NULL, size_bytes INTEGER NOT NULL, raw_data BLOB NOT NULL)")
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO sessions(id, started_at, ended_at, mode, endpoint, parameters) VALUES(1, ?, ?, '串口', 'COM3', 'baud=9600')",
		"2026-12-05T01:00:00.000Z", "2026-12-05T01:01:00.000Z"); err != nil {
		t.Fatal(err)
	}
	if withPacketMetadata {
		records := []struct {
			source, direction, transport, packetID, text string
			raw                                          []byte
		}{
			{"发送", "TX", "SERIAL", "packet-1", "", []byte{1, 3, 0, 0, 0, 2}},
			{"串口", "RX", "SERIAL", "packet-2", "", []byte{1, 3, 4, 0, 5, 0, 6}},
			{"断开", "EVENT", "", "event-1", "serial disconnected", []byte("serial disconnected")},
		}
		times := []string{"2026-12-05T01:00:01.000Z", "2026-12-05T01:00:02.000Z", "2026-12-05T01:00:03.000Z"}
		for i, record := range records {
			_, err := db.Exec("INSERT INTO received_data(session_id, received_at, source, size_bytes, raw_data, text_data, packet_id, direction, transport, endpoint, leg, session_key) VALUES(1, ?, ?, ?, ?, ?, ?, ?, ?, 'COM3', 'serial', 'session-key-1')",
				times[i], record.source, len(record.raw), record.raw, record.text, record.packetID, record.direction, record.transport)
			if err != nil {
				t.Fatal(err)
			}
		}
	} else {
		raw := []byte{0x10, 0x20}
		if _, err := db.Exec("INSERT INTO received_data(session_id, received_at, source, size_bytes, raw_data) VALUES(1, ?, '接收', ?, ?)",
			"2026-12-05T01:00:02.000Z", len(raw), raw); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func openTestUnifiedDB(t *testing.T, path string) *UnifiedDB {
	t.Helper()
	db, err := OpenUnifiedDB(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close unified DB: %v", err)
		}
	})
	return db
}

func TestOpenUnifiedDBSchemaAndReadOnlyPool(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v16", "volume.sqlite3")
	db := openTestUnifiedDB(t, path)
	if db.Profile() != ProfileDesktop {
		t.Fatalf("profile = %q, want %q", db.Profile(), ProfileDesktop)
	}
	version, err := db.SchemaVersion(context.Background())
	if err != nil || version != UnifiedSchemaVersion {
		t.Fatalf("schema version = %d, err = %v", version, err)
	}
	if err := db.WithRead(context.Background(), func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='view' AND name IN ('v_events_readable','v_session_stats','v_recent_errors')").Scan(&count); err != nil {
			return err
		}
		if count != 3 {
			t.Fatalf("v1.6 views = %d, want 3", count)
		}
		if _, err := tx.Exec("CREATE TABLE should_not_exist(id INTEGER)"); err == nil {
			t.Fatal("read-only transaction accepted a schema write")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestOpenUnifiedDBRejectsPreviousSQLiteWithoutModifyingIt(t *testing.T) {
	legacy := createLegacyV16TestDB(t, true)
	before, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}
	_, err = OpenUnifiedDB(context.Background(), legacy)
	if !errors.Is(err, ErrUnsupportedDatabaseSchema) {
		t.Fatalf("OpenUnifiedDB error = %v, want ErrUnsupportedDatabaseSchema", err)
	}
	after, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("rejected previous SQLite database was modified")
	}
	if _, err := os.Stat(legacy + "-wal"); !os.IsNotExist(err) {
		t.Fatalf("rejection unexpectedly created WAL file: %v", err)
	}
}

