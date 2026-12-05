package core

import (
	"context"
	"database/sql"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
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



func TestMigrateLegacyVolumePreservesDataAndIsIdempotent(t *testing.T) {
	source := createLegacyV16TestDB(t, true)
	before, err := legacyFileFingerprint(source)
	if err != nil {
		t.Fatal(err)
	}
	db := openTestUnifiedDB(t, filepath.Join(t.TempDir(), "v16.sqlite3"))
	result, err := db.MigrateLegacyVolume(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if result.SessionsImported != 1 || result.EventsImported != 3 || result.AlreadyImported {
		t.Fatalf("unexpected import result: %+v", result)
	}
	after, err := legacyFileFingerprint(source)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("legacy source changed during migration")
	}
	if err := db.WithRead(context.Background(), func(tx *sql.Tx) error {
		var protocol, target, uid string
		var total, failed int64
		if err := tx.QueryRow("SELECT protocol, target, session_uid, total_frames, error_frames FROM sessions").Scan(&protocol, &target, &uid, &total, &failed); err != nil {
			return err
		}
		if protocol != "serial" || target != "COM3" || uid != "session-key-1" || total != 3 || failed != 1 {
			t.Fatalf("unexpected migrated session: protocol=%s target=%s uid=%s total=%d failed=%d", protocol, target, uid, total, failed)
		}
		var raw []byte
		if err := tx.QueryRow("SELECT p.raw_bytes FROM event_payloads p JOIN events e ON e.id=p.event_id WHERE e.request_id='packet-1'").Scan(&raw); err != nil {
			return err
		}
		if len(raw) != 6 || raw[0] != 1 || raw[1] != 3 {
			t.Fatalf("raw payload not preserved: % X", raw)
		}
		var errorsCount, ftsCount int
		if err := tx.QueryRow("SELECT COUNT(*) FROM v_recent_errors").Scan(&errorsCount); err != nil {
			return err
		}
		if err := tx.QueryRow("SELECT COUNT(*) FROM events_fts WHERE events_fts MATCH 'disconnected'").Scan(&ftsCount); err != nil {
			return err
		}
		if errorsCount != 1 || ftsCount != 1 {
			t.Fatalf("error view=%d FTS matches=%d", errorsCount, ftsCount)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	repeated, err := db.MigrateLegacyVolume(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if !repeated.AlreadyImported || repeated.EventsImported != 3 {
		t.Fatalf("repeat import was not idempotent: %+v", repeated)
	}
}

func TestMigrateLegacyVolumeSupportsMinimalOldSchema(t *testing.T) {
	source := createLegacyV16TestDB(t, false)
	db := openTestUnifiedDB(t, filepath.Join(t.TempDir(), "minimal-v16.sqlite3"))
	result, err := db.MigrateLegacyVolume(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if result.SessionsImported != 1 || result.EventsImported != 1 {
		t.Fatalf("unexpected import result: %+v", result)
	}
	if err := db.WithRead(context.Background(), func(tx *sql.Tx) error {
		var uid, direction string
		if err := tx.QueryRow("SELECT s.session_uid, e.direction FROM sessions s JOIN events e ON e.session_id=s.id").Scan(&uid, &direction); err != nil {
			return err
		}
		if !strings.HasPrefix(uid, "legacy:") || direction != "RX" {
			t.Fatalf("legacy fallback mapping: uid=%q direction=%q", uid, direction)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateLegacyVolumeRejectsChangedSourceAfterImport(t *testing.T) {
	source := createLegacyV16TestDB(t, true)
	db := openTestUnifiedDB(t, filepath.Join(t.TempDir(), "changed-v16.sqlite3"))
	if _, err := db.MigrateLegacyVolume(context.Background(), source); err != nil {
		t.Fatal(err)
	}
	legacy, err := sql.Open("sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte{9, 9}
	_, err = legacy.Exec("INSERT INTO received_data(session_id, received_at, source, size_bytes, raw_data, packet_id, direction, transport, endpoint, leg, session_key) VALUES(1, '2026-12-05T01:00:04Z', '接收', 2, ?, 'packet-4', 'RX', 'SERIAL', 'COM3', 'serial', 'session-key-1')", raw)
	if err != nil {
		legacy.Close()
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.MigrateLegacyVolume(context.Background(), source); err == nil {
		t.Fatal("changed legacy source was silently imported twice")
	}
}

func TestUnifiedSessionLifecycleAndRecentProfiles(t *testing.T) {
	db := openTestUnifiedDB(t, filepath.Join(t.TempDir(), "session-lifecycle.sqlite3"))
	session := UnifiedSession{
		UID: "stable-session-uid", Protocol: "serial", Target: "COM7",
		ConfigJSON: `{"mode":"串口","parameters":"baud=115200"}`,
		StartedAt: 1796464800000,
	}
	if err := db.EnsureSession(context.Background(), session); err != nil { t.Fatal(err) }
	if err := db.EnsureSession(context.Background(), session); err != nil { t.Fatalf("idempotent EnsureSession: %v", err) }
	conflict := session
	conflict.Target = "COM8"
	if err := db.EnsureSession(context.Background(), conflict); err == nil { t.Fatal("conflicting session UID metadata accepted") }
	endedAt := int64(1796464860000)
	if err := db.EndSession(context.Background(), session.UID, endedAt); err != nil { t.Fatal(err) }
	if err := db.EndSession(context.Background(), session.UID, endedAt-1000); err != nil { t.Fatal(err) }
	if err := db.WithRead(context.Background(), func(tx *sql.Tx) error {
		var count int
		var storedEnd int64
		if err := tx.QueryRow("SELECT COUNT(*), MAX(ended_at) FROM sessions WHERE session_uid=?", session.UID).Scan(&count, &storedEnd); err != nil { return err }
		if count != 1 || storedEnd != endedAt { t.Fatalf("session rows=%d ended_at=%d", count, storedEnd) }
		return nil
	}); err != nil { t.Fatal(err) }
	recent, err := db.RecentSessions(context.Background(), 10)
	if err != nil { t.Fatal(err) }
	if len(recent) != 1 || recent[0].Mode != "串口" || recent[0].Endpoint != "COM7" || recent[0].Parameters != "baud=115200" {
		t.Fatalf("recent session profile = %+v", recent)
	}
}
