package recorder

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func createLegacyFixture(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
		CREATE TABLE sessions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			started_at TEXT NOT NULL,
			ended_at TEXT,
			mode TEXT NOT NULL,
			endpoint TEXT NOT NULL,
			parameters TEXT NOT NULL
		);
		CREATE TABLE received_data (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_id INTEGER NOT NULL,
			received_at TEXT NOT NULL,
			source TEXT NOT NULL,
			size_bytes INTEGER NOT NULL,
			raw_data BLOB NOT NULL,
			text_data TEXT,
			is_utf8 INTEGER NOT NULL DEFAULT 1
		);
		INSERT INTO sessions(started_at, mode, endpoint, parameters)
		VALUES ('2026-12-05T10:00:00.000Z', '串口', 'COM3', 'baud=115200');
		INSERT INTO received_data(session_id, received_at, source, size_bytes, raw_data, text_data, is_utf8)
		VALUES (1, '2026-12-05T10:00:01.123Z', '接收', 4, x'010300FF', '�', 0);
		INSERT INTO received_data(session_id, received_at, source, size_bytes, raw_data, text_data, is_utf8)
		VALUES (1, '2026-12-05T10:00:02.456Z', '发送', 2, x'0106', '0106', 1);
	`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateLegacyFileCreatesVerifiedCopy(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "serial-data-20261205-001.sqlite3")
	target := filepath.Join(dir, "serial-data-v16-20261205-001.sqlite3")
	createLegacyFixture(t, source)
	before, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}

	report, err := MigrateLegacyFile(context.Background(), source, target, "volume-test-001")
	if err != nil {
		t.Fatal(err)
	}
	if report.Sessions != 1 || report.Events != 2 || report.PayloadBytes != 6 {
		t.Fatalf("migration report = %+v", report)
	}
	if report.PayloadSHA256 == "" || report.PublishedPath != target {
		t.Fatalf("migration report missing verification: %+v", report)
	}
	after, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("legacy source file was modified")
	}

	db, err := sql.Open("sqlite", target)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	kind, version, err := DetectSchema(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if kind != SchemaUnified || version != CurrentSchemaVersion {
		t.Fatalf("target schema = %s v%d", kind, version)
	}
	var protocol, endpoint string
	var startedAt int64
	if err := db.QueryRow(`SELECT protocol, target, started_at FROM sessions`).Scan(&protocol, &endpoint, &startedAt); err != nil {
		t.Fatal(err)
	}
	if protocol != "serial" || endpoint != "COM3" || startedAt != 1796464800000 {
		t.Fatalf("migrated session = %s %s %d", protocol, endpoint, startedAt)
	}
	var rx, tx, payloadCount int
	if err := db.QueryRow(`SELECT SUM(direction='RX'), SUM(direction='TX') FROM events`).Scan(&rx, &tx); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM event_payloads`).Scan(&payloadCount); err != nil {
		t.Fatal(err)
	}
	if rx != 1 || tx != 1 || payloadCount != 2 {
		t.Fatalf("migrated events RX=%d TX=%d payloads=%d", rx, tx, payloadCount)
	}
	var ftsCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM events_fts WHERE events_fts MATCH '0106'`).Scan(&ftsCount); err != nil {
		t.Fatal(err)
	}
	// The fixture's summary is indexed even though the raw bytes are stored separately.
	if ftsCount != 1 {
		t.Fatalf("FTS result count = %d, want 1", ftsCount)
	}
}

func TestMigrateLegacyFileRefusesExistingTarget(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "legacy.sqlite3")
	target := filepath.Join(dir, "existing.sqlite3")
	createLegacyFixture(t, source)
	if err := os.WriteFile(target, []byte("do not overwrite"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateLegacyFile(context.Background(), source, target, "volume-test-002"); err == nil {
		t.Fatal("migration overwrote an existing target")
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "do not overwrite" {
		t.Fatal("existing target contents changed")
	}
}

func TestMigrateLegacyFileRefusesNonEmptyWAL(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "legacy.sqlite3")
	db, err := sql.Open("sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE sessions(id INTEGER PRIMARY KEY, started_at TEXT, ended_at TEXT, mode TEXT, endpoint TEXT, parameters TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE received_data(id INTEGER PRIMARY KEY, session_id INTEGER, received_at TEXT, source TEXT, size_bytes INTEGER, raw_data BLOB)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO sessions VALUES (1, '2026-12-05T10:00:00Z', NULL, '串口', 'COM3', '')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO received_data VALUES (1, 1, '2026-12-05T10:00:01Z', '接收', 3, x'010203')`); err != nil {
		t.Fatal(err)
	}
	walInfo, err := os.Stat(source + "-wal")
	if err != nil || walInfo.Size() == 0 {
		db.Close()
		t.Fatal("fixture did not create a non-empty WAL")
	}
	target := filepath.Join(dir, "new.sqlite3")
	if _, err := MigrateLegacyFile(context.Background(), source, target, "volume-test-003"); err == nil {
		db.Close()
		t.Fatal("migration accepted a legacy source with an active WAL")
	}
	_ = db.Close()
}

func TestSQLiteReadOnlyURIWindowsDrive(t *testing.T) {
	got := sqliteReadOnlyURI(`C:\\data dir\\capture.sqlite3`)
	want := "file:///C:/data%20dir/capture.sqlite3?mode=ro"
	if got != want {
		t.Fatalf("SQLite URI = %q, want %q", got, want)
	}
}

func TestSQLiteReadOnlyURIUnixPath(t *testing.T) {
	got := sqliteReadOnlyURI("/var/lib/commbox/capture.sqlite3")
	want := "file:///var/lib/commbox/capture.sqlite3?mode=ro"
	if got != want {
		t.Fatalf("SQLite URI = %q, want %q", got, want)
	}
}
