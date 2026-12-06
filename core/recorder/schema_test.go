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
	if err != nil { t.Fatal(err) }
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestMigrateCreatesEventSchemaAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := Migrate(ctx, db); err != nil { t.Fatal(err) }
	kind, version, err := DetectSchema(ctx, db)
	if err != nil { t.Fatal(err) }
	if kind != SchemaUnified || version != CurrentSchemaVersion {
		t.Fatalf("schema = %s v%d", kind, version)
	}
	if err := Migrate(ctx, db); err != nil { t.Fatalf("second initialization: %v", err) }
	var versionRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&versionRows); err != nil { t.Fatal(err) }
	if versionRows != 1 { t.Fatalf("schema version rows = %d, want 1", versionRows) }
	var legacyTables int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='legacy_imports'`).Scan(&legacyTables); err != nil { t.Fatal(err) }
	if legacyTables != 0 { t.Fatal("new event store must not contain legacy import tables") }
}

func TestMigratePersistsCallerVolumeIdentity(t *testing.T) {
	db := openTestDB(t)
	identity := VolumeIdentity{StoreUID: "store-a", VolumeID: "volume-b", Sequence: 2, PreviousVolumeID: "volume-a", AppVersion: "1.0.0"}
	if err := MigrateWithIdentity(context.Background(), db, identity); err != nil { t.Fatal(err) }
	meta, err := ReadVolumeMetadata(context.Background(), db)
	if err != nil { t.Fatal(err) }
	if meta.StoreUID != identity.StoreUID || meta.VolumeID != identity.VolumeID ||
		meta.Sequence != identity.Sequence || meta.PreviousVolumeID != identity.PreviousVolumeID || meta.State != "ACTIVE" {
		t.Fatalf("volume identity mismatch: %+v", meta)
	}
}

func TestEventSchemaCountersFTSAndColdPayload(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := Migrate(ctx, db); err != nil { t.Fatal(err) }
	result, err := db.Exec(`INSERT INTO sessions(session_uid, protocol, transport, target, started_at) VALUES ('uid-1', 'serial', 'SERIAL', 'COM1', 1796472000000)`)
	if err != nil { t.Fatal(err) }
	sessionID, err := result.LastInsertId()
	if err != nil { t.Fatal(err) }
	event, err := db.Exec(`INSERT INTO events(event_uid, session_id, request_id, direction, event_type, status, transport, connection_id, endpoint, leg, created_at, rtt_us, payload_len, summary)
		VALUES ('event-1', ?, 'req-1', 'RX', 'FRAME', 'TIMEOUT', 'SERIAL', 'conn-1', 'COM1', 'serial', 1796472000123, 82, 3, 'Modbus response timeout')`, sessionID)
	if err != nil { t.Fatal(err) }
	eventID, err := event.LastInsertId()
	if err != nil { t.Fatal(err) }
	if _, err := db.Exec(`INSERT INTO event_payloads(event_id, raw_bytes) VALUES (?, ?)`, eventID, []byte{0x01, 0x03, 0x00}); err != nil { t.Fatal(err) }

	var eventCount, errorCount, rxCount, rxBytes, rttCount, rttSum int64
	if err := db.QueryRow(`SELECT event_count, error_count, rx_count, rx_bytes, rtt_count, rtt_sum_us FROM sessions WHERE id=?`, sessionID).
		Scan(&eventCount, &errorCount, &rxCount, &rxBytes, &rttCount, &rttSum); err != nil { t.Fatal(err) }
	if eventCount != 1 || errorCount != 1 || rxCount != 1 || rxBytes != 3 || rttCount != 1 || rttSum != 82 {
		t.Fatalf("session counters = events:%d errors:%d rx:%d bytes:%d rtt:%d/%d", eventCount, errorCount, rxCount, rxBytes, rttCount, rttSum)
	}
	var volumeEvents, volumeBytes int64
	if err := db.QueryRow(`SELECT event_count, payload_bytes FROM volume_meta WHERE singleton=1`).Scan(&volumeEvents, &volumeBytes); err != nil { t.Fatal(err) }
	if volumeEvents != 1 || volumeBytes != 3 { t.Fatalf("volume counters = %d/%d", volumeEvents, volumeBytes) }
	var ftsCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM events_fts WHERE events_fts MATCH 'timeout'`).Scan(&ftsCount); err != nil { t.Fatal(err) }
	if ftsCount != 1 { t.Fatalf("FTS rows = %d, want 1", ftsCount) }
	var payloadAvailable int
	if err := db.QueryRow(`SELECT payload_available FROM v_events_readable WHERE id=?`, eventID).Scan(&payloadAvailable); err != nil { t.Fatal(err) }
	if payloadAvailable != 1 { t.Fatalf("payload_available = %d", payloadAvailable) }
	var hasPayloadHex int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('v_events_readable') WHERE name='payload_hex'`).Scan(&hasPayloadHex); err != nil { t.Fatal(err) }
	if hasPayloadHex != 0 { t.Fatal("hot event view must not materialize raw BLOB as HEX") }
	var recentErrors int
	if err := db.QueryRow(`SELECT COUNT(*) FROM v_recent_errors`).Scan(&recentErrors); err != nil { t.Fatal(err) }
	if recentErrors != 1 { t.Fatalf("recent errors = %d, want 1", recentErrors) }
}

func TestMigrateRejectsUnversionedDatabaseWithoutMutatingIt(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if _, err := db.Exec(`CREATE TABLE sessions(id INTEGER PRIMARY KEY, started_at TEXT, ended_at TEXT, mode TEXT, endpoint TEXT, parameters TEXT)`); err != nil { t.Fatal(err) }
	if _, err := db.Exec(`CREATE TABLE received_data(id INTEGER PRIMARY KEY, session_id INTEGER, received_at TEXT, source TEXT, size_bytes INTEGER, raw_data BLOB)`); err != nil { t.Fatal(err) }
	kind, _, err := DetectSchema(ctx, db)
	if err != nil { t.Fatal(err) }
	if kind != SchemaUnknown { t.Fatalf("schema kind = %s, want unknown", kind) }
	if err := Migrate(ctx, db); !errors.Is(err, ErrUnsupportedSchema) { t.Fatalf("Migrate error = %v, want ErrUnsupportedSchema", err) }
	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil { t.Fatal(err) }
	if journalMode != "delete" { t.Fatalf("rejected database journal mode changed to %q", journalMode) }
	var exists int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name='received_data'`).Scan(&exists); err != nil { t.Fatal(err) }
	if exists != 1 { t.Fatal("previous database table was changed or removed") }
}

func TestMigrateRejectsPreviousV16DevelopmentSchema(t *testing.T) {
	db := openTestDB(t)
	if _, err := db.Exec(`CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL) STRICT`); err != nil { t.Fatal(err) }
	if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (1, 1)`); err != nil { t.Fatal(err) }
	if err := Migrate(context.Background(), db); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("Migrate error = %v, want ErrUnsupportedSchema", err)
	}
}

func TestMigrateRejectsFutureSchema(t *testing.T) {
	db := openTestDB(t)
	if _, err := db.Exec(`CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL) STRICT`); err != nil { t.Fatal(err) }
	if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (99, 1)`); err != nil { t.Fatal(err) }
	if err := Migrate(context.Background(), db); !errors.Is(err, ErrFutureSchema) { t.Fatalf("Migrate error = %v, want ErrFutureSchema", err) }
}

func TestEventSchemaRejectsOrphanEvents(t *testing.T) {
	db := openTestDB(t)
	if err := Migrate(context.Background(), db); err != nil { t.Fatal(err) }
	if _, err := db.Exec(`INSERT INTO events(event_uid, session_id, direction, event_type, status, created_at) VALUES ('orphan', 999, 'RX', 'FRAME', 'SUCCESS', 1)`); err == nil {
		t.Fatal("orphan event insert succeeded")
	}
}

func TestInformationalSystemEventsDoNotCountAsErrors(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := Migrate(ctx, db); err != nil { t.Fatal(err) }
	result, err := db.Exec(`INSERT INTO sessions(session_uid, protocol, transport, target, started_at)
		VALUES ('info-session', 'tcp', 'TCP', '127.0.0.1:502', 1796472000000)`)
	if err != nil { t.Fatal(err) }
	sessionID, err := result.LastInsertId()
	if err != nil { t.Fatal(err) }
	if _, err := db.Exec(`INSERT INTO events(event_uid, session_id, direction, event_type, status, created_at, summary)
		VALUES ('info-event', ?, 'SYS', 'DISCONNECT', 'INFO', 1796472000100, 'peer closed connection')`, sessionID); err != nil {
		t.Fatal(err)
	}
	var errors int
	if err := db.QueryRow(`SELECT error_count FROM sessions WHERE id=?`, sessionID).Scan(&errors); err != nil { t.Fatal(err) }
	if errors != 0 { t.Fatalf("informational event counted as error: %d", errors) }
	var recentErrors int
	if err := db.QueryRow(`SELECT COUNT(*) FROM v_recent_errors`).Scan(&recentErrors); err != nil { t.Fatal(err) }
	if recentErrors != 0 { t.Fatalf("informational event appeared in recent errors: %d", recentErrors) }
}
