package recorder

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "capture.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestMigrateCreatesUnifiedSchemaAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	kind, version, err := DetectSchema(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if kind != SchemaUnified || version != CurrentSchemaVersion {
		t.Fatalf("schema = %s v%d", kind, version)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("second migration: %v", err)
	}
	var versionRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&versionRows); err != nil {
		t.Fatal(err)
	}
	if versionRows != 1 {
		t.Fatalf("migration rows = %d, want 1", versionRows)
	}
}

func TestUnifiedSchemaForeignKeysCountersFTSAndViews(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	result, err := db.Exec(`INSERT INTO sessions(session_uid, protocol, target, started_at) VALUES ('uid-1', 'serial', 'COM1', 1796472000000)`)
	if err != nil {
		t.Fatal(err)
	}
	sessionID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	event, err := db.Exec(`INSERT INTO events(session_id, request_id, direction, status, created_at, payload_len, summary) VALUES (?, 'req-1', 'RX', 'TIMEOUT', 1796472000123, 3, 'Modbus response timeout')`, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	eventID, err := event.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO event_payloads(event_id, raw_bytes) VALUES (?, ?)`, eventID, []byte{0x01, 0x03, 0x00}); err != nil {
		t.Fatal(err)
	}
	var total, failed int
	if err := db.QueryRow(`SELECT total_frames, error_frames FROM sessions WHERE id = ?`, sessionID).Scan(&total, &failed); err != nil {
		t.Fatal(err)
	}
	if total != 1 || failed != 1 {
		t.Fatalf("session counters = %d/%d, want 1/1", total, failed)
	}
	var ftsCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM events_fts WHERE events_fts MATCH 'timeout'`).Scan(&ftsCount); err != nil {
		t.Fatal(err)
	}
	if ftsCount != 1 {
		t.Fatalf("FTS rows = %d, want 1", ftsCount)
	}
	var payloadHex string
	if err := db.QueryRow(`SELECT payload_hex FROM v_events_readable WHERE id = ?`, eventID).Scan(&payloadHex); err != nil {
		t.Fatal(err)
	}
	if payloadHex != "010300" {
		t.Fatalf("payload hex = %q", payloadHex)
	}
	var recentErrors int
	if err := db.QueryRow(`SELECT COUNT(*) FROM v_recent_errors`).Scan(&recentErrors); err != nil {
		t.Fatal(err)
	}
	if recentErrors != 1 {
		t.Fatalf("recent errors = %d, want 1", recentErrors)
	}
}

func TestMigrateRejectsUnversionedDatabaseWithoutMutatingIt(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if _, err := db.Exec(`CREATE TABLE sessions(id INTEGER PRIMARY KEY, started_at TEXT, ended_at TEXT, mode TEXT, endpoint TEXT, parameters TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE received_data(id INTEGER PRIMARY KEY, session_id INTEGER, received_at TEXT, source TEXT, size_bytes INTEGER, raw_data BLOB)`); err != nil {
		t.Fatal(err)
	}
	kind, _, err := DetectSchema(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if kind != SchemaUnknown {
		t.Fatalf("schema kind = %s, want unknown", kind)
	}
	if err := Migrate(ctx, db); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("Migrate error = %v, want ErrUnsupportedSchema", err)
	}
	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatal(err)
	}
	if journalMode != "delete" {
		t.Fatalf("rejected database journal mode changed to %q", journalMode)
	}
	var exists int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name='received_data'`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists != 1 {
		t.Fatal("legacy table was changed or removed")
	}
}

func TestMigrateRejectsFutureSchema(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if _, err := db.Exec(`CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (99, 1)`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); !errors.Is(err, ErrFutureSchema) {
		t.Fatalf("Migrate error = %v, want ErrFutureSchema", err)
	}
}

func TestUnifiedSchemaRejectsOrphanEvents(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO events(session_id, direction, created_at) VALUES (999, 'RX', 1)`); err == nil {
		t.Fatal("orphan event insert succeeded")
	}
}
