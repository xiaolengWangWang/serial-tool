package core

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"serial-tool/core/recorder"
)

func openTestUnifiedDB(t *testing.T, path string) *UnifiedDB {
	t.Helper()
	db, err := OpenUnifiedDB(context.Background(), path)
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() {
		if err := db.Close(); err != nil { t.Errorf("close unified DB: %v", err) }
	})
	return db
}

func createPreviousSQLiteDatabase(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil { t.Fatal(err) }
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
		CREATE TABLE sessions(id INTEGER PRIMARY KEY, started_at TEXT, ended_at TEXT, mode TEXT, endpoint TEXT, parameters TEXT);
		CREATE TABLE received_data(id INTEGER PRIMARY KEY, session_id INTEGER, received_at TEXT, source TEXT, size_bytes INTEGER, raw_data BLOB);
		INSERT INTO sessions VALUES(1, '2026-12-05T01:00:00Z', NULL, '串口', 'COM3', 'baud=9600');
		INSERT INTO received_data VALUES(1, 1, '2026-12-05T01:00:01Z', '接收', 2, x'0103');
	`)
	if err != nil { t.Fatal(err) }
	if err := db.Close(); err != nil { t.Fatal(err) }
}

func TestOpenUnifiedDBSchemaAndReadOnlyPool(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v16", "volume.sqlite3")
	db := openTestUnifiedDB(t, path)
	if db.Profile() != ProfileDesktop { t.Fatalf("profile = %q, want %q", db.Profile(), ProfileDesktop) }
	version, err := db.SchemaVersion(context.Background())
	if err != nil || version != UnifiedSchemaVersion { t.Fatalf("schema version = %d, err = %v", version, err) }
	if db.VolumeID() == "" || db.StoreUID() == "" || db.VolumeSequence() != 1 {
		t.Fatalf("invalid volume identity: store=%q volume=%q seq=%d", db.StoreUID(), db.VolumeID(), db.VolumeSequence())
	}
	if err := db.WithRead(context.Background(), func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='view' AND name IN ('v_events_readable','v_session_stats','v_recent_errors')").Scan(&count); err != nil { return err }
		if count != 3 { t.Fatalf("v1.6 views = %d, want 3", count) }
		if _, err := tx.Exec("CREATE TABLE should_not_exist(id INTEGER)"); err == nil { t.Fatal("read-only transaction accepted a schema write") }
		var legacy int
		if err := tx.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name='legacy_imports'").Scan(&legacy); err != nil { return err }
		if legacy != 0 { t.Fatal("legacy import table must not exist") }
		return nil
	}); err != nil { t.Fatal(err) }
	if _, err := os.Stat(path); err != nil { t.Fatal(err) }
}

func TestOpenUnifiedDBRejectsPreviousSQLiteWithoutModifyingIt(t *testing.T) {
	previous := filepath.Join(t.TempDir(), "serial-data-old.sqlite3")
	createPreviousSQLiteDatabase(t, previous)
	before, err := os.ReadFile(previous)
	if err != nil { t.Fatal(err) }
	_, err = OpenUnifiedDB(context.Background(), previous)
	if !errors.Is(err, ErrUnsupportedDatabaseSchema) { t.Fatalf("OpenUnifiedDB error = %v, want ErrUnsupportedDatabaseSchema", err) }
	after, err := os.ReadFile(previous)
	if err != nil { t.Fatal(err) }
	if string(before) != string(after) { t.Fatal("rejected previous SQLite database was modified") }
	if _, err := os.Stat(previous + "-wal"); !os.IsNotExist(err) { t.Fatalf("rejection unexpectedly created WAL file: %v", err) }
}

func TestOpenUnifiedDBRejectsPreviousV16Schema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old-v16.sqlite3")
	raw, err := sql.Open("sqlite", path)
	if err != nil { t.Fatal(err) }
	if _, err := raw.Exec(`
		CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);
		INSERT INTO schema_migrations(version, applied_at) VALUES(1, 1);
		CREATE TABLE sessions(id INTEGER PRIMARY KEY, session_uid TEXT NOT NULL);
		CREATE TABLE events(id INTEGER PRIMARY KEY, session_id INTEGER NOT NULL);
	`); err != nil { t.Fatal(err) }
	if err := raw.Close(); err != nil { t.Fatal(err) }
	_, err = OpenUnifiedDB(context.Background(), path)
	if !errors.Is(err, recorder.ErrUnsupportedSchema) { t.Fatalf("OpenUnifiedDB error = %v, want incompatible schema", err) }
}

func TestOpenUnifiedDBWithExplicitVolumeIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "volume-002.sqlite3")
	identity := recorder.VolumeIdentity{StoreUID: "store-001", VolumeID: "volume-002", Sequence: 2, PreviousVolumeID: "volume-001", AppVersion: "1.0.0"}
	db, err := OpenUnifiedDBWithIdentity(context.Background(), path, identity)
	if err != nil { t.Fatal(err) }
	defer db.Close()
	meta, err := db.VolumeMetadata(context.Background())
	if err != nil { t.Fatal(err) }
	if meta.StoreUID != identity.StoreUID || meta.VolumeID != identity.VolumeID || meta.Sequence != 2 || meta.PreviousVolumeID != identity.PreviousVolumeID {
		t.Fatalf("volume identity mismatch: %+v", meta)
	}
}

func TestVolumeIDSurvivesDatabaseRename(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "before.sqlite3")
	db := openTestUnifiedDB(t, oldPath)
	volumeID := db.VolumeID()
	if err := db.Close(); err != nil { t.Fatal(err) }
	newPath := filepath.Join(dir, "after.sqlite3")
	if err := os.Rename(oldPath, newPath); err != nil { t.Fatal(err) }
	reopened := openTestUnifiedDB(t, newPath)
	if reopened.VolumeID() != volumeID { t.Fatalf("volume ID changed after rename: %q != %q", reopened.VolumeID(), volumeID) }
}

func TestUnifiedSessionLifecycleAndRecentProfiles(t *testing.T) {
	db := openTestUnifiedDB(t, filepath.Join(t.TempDir(), "session-lifecycle.sqlite3"))
	session := UnifiedSession{
		UID: "stable-session-uid", Protocol: "serial", Transport: "SERIAL", Target: "COM7",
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
		var state string
		if err := tx.QueryRow("SELECT COUNT(*), MAX(ended_at), MAX(state) FROM sessions WHERE session_uid=?", session.UID).Scan(&count, &storedEnd, &state); err != nil { return err }
		if count != 1 || storedEnd != endedAt || state != "CLOSED" { t.Fatalf("session rows=%d ended_at=%d state=%s", count, storedEnd, state) }
		return nil
	}); err != nil { t.Fatal(err) }
	recent, err := db.RecentSessions(context.Background(), 10)
	if err != nil { t.Fatal(err) }
	if len(recent) != 1 || recent[0].Mode != "串口" || recent[0].Endpoint != "COM7" || recent[0].Parameters != "baud=115200" {
		t.Fatalf("recent session profile = %+v", recent)
	}
}
