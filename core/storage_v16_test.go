package core

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSQLiteUnifiedSchemaAndFTS(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer store.Close()
	if err := store.StartSession("TCP 客户端", "127.0.0.1:502", "{}"); err != nil { t.Fatal(err) }
	payload := []byte{0x01, 0x03, 0x02, 0x00, 0x64}
	if err := store.Record(Packet{Timestamp: time.Now(), Source: "响应帧", Direction: "RX", Data: payload}); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := store.Flush(ctx); err != nil { t.Fatal(err) }
	var events, payloads, frames int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&events); err != nil { t.Fatal(err) }
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM event_payloads`).Scan(&payloads); err != nil { t.Fatal(err) }
	if err := store.db.QueryRow(`SELECT total_frames FROM sessions WHERE session_uid=?`, store.sessionUID).Scan(&frames); err != nil { t.Fatal(err) }
	if events != 1 || payloads != 1 || frames != 1 { t.Fatalf("events=%d payloads=%d session_frames=%d", events, payloads, frames) }
	var stored []byte
	if err := store.db.QueryRow(`SELECT raw_bytes FROM event_payloads LIMIT 1`).Scan(&stored); err != nil { t.Fatal(err) }
	if !bytes.Equal(stored, payload) { t.Fatalf("payload = % X, want % X", stored, payload) }
	var rtt sql.NullInt64
	if err := store.db.QueryRow(`SELECT rtt_us FROM events LIMIT 1`).Scan(&rtt); err != nil { t.Fatal(err) }
	if rtt.Valid { t.Fatalf("unmeasured RTT must be NULL, got %d", rtt.Int64) }
	results, err := store.SearchEventsFTS(ctx, "响应帧", 10)
	if err != nil { t.Fatal(err) }
	if len(results) != 1 || results[0].Direction != "RX" { t.Fatalf("FTS results = %+v", results) }
	stats := store.WriteStats()
	if stats.Accepted != 1 || stats.Committed != 1 || stats.Uncommitted != 0 { t.Fatalf("write stats = %+v", stats) }
}

func TestStoreEventCursorPagination(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer store.Close()
	if err := store.StartSession("串口", "COM3", "115200,8,N,1"); err != nil { t.Fatal(err) }
	for i := 0; i < 3; i++ {
		if err := store.Record(Packet{Timestamp: time.Now().Add(time.Duration(i)*time.Millisecond), Source: "RX", Direction: "RX", Data: []byte{byte(i)}}); err != nil { t.Fatal(err) }
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := store.Flush(ctx); err != nil { t.Fatal(err) }
	first, cursor, err := store.QueryEventsCursor(ctx, EventFilter{Limit: 2})
	if err != nil { t.Fatal(err) }
	if len(first) != 2 || cursor == nil { t.Fatalf("first page = %d rows, cursor=%v", len(first), cursor) }
	second, next, err := store.QueryEventsCursor(ctx, EventFilter{Limit: 2, Cursor: cursor})
	if err != nil { t.Fatal(err) }
	if len(second) != 1 || next != nil { t.Fatalf("second page = %d rows, next=%v", len(second), next) }
}

func TestAIDiagnosticRedactsSensitiveFieldsByDefault(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer store.Close()
	target := "192.0.2.10:502"
	if err := store.StartSession("TCP", target, ""); err != nil { t.Fatal(err) }
	if err := store.Record(Packet{Timestamp: time.Now(), Source: "断开", Direction: "SYS", Data: []byte{0xde, 0xad, 0xbe, 0xef}}); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := store.Flush(ctx); err != nil { t.Fatal(err) }
	redacted, err := store.AIDiagnosticJSON(ctx)
	if err != nil { t.Fatal(err) }
	if bytes.Contains(redacted, []byte(target)) || bytes.Contains(redacted, []byte("deadbeef")) { t.Fatalf("default diagnostic leaked target or raw payload: %s", redacted) }
	var doc map[string]any
	if err := json.Unmarshal(redacted, &doc); err != nil { t.Fatal(err) }
	if doc["database_spec"] != "1.6.0" { t.Fatalf("database_spec = %v", doc["database_spec"]) }
	included, err := store.AIDiagnosticJSONWithOptions(ctx, AIDiagnosticOptions{IncludeTarget: true, IncludePayload: true})
	if err != nil { t.Fatal(err) }
	if !bytes.Contains(included, []byte(target)) || !bytes.Contains(included, []byte("deadbeef")) { t.Fatalf("explicit diagnostic opt-in omitted evidence: %s", included) }
}

func TestLegacySQLiteVolumeMigratesWithBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "serial-data-20260910-001.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil { t.Fatal(err) }
	statements := []string{
		`PRAGMA journal_mode=WAL`,
		`CREATE TABLE sessions(id INTEGER PRIMARY KEY, started_at TEXT, ended_at TEXT, mode TEXT, endpoint TEXT, parameters TEXT)`,
		`CREATE TABLE received_data(id INTEGER PRIMARY KEY, session_id INTEGER, received_at TEXT, source TEXT, size_bytes INTEGER, raw_data BLOB, text_data TEXT, is_utf8 INTEGER, packet_id TEXT, direction TEXT, transport TEXT, connection_id TEXT, endpoint TEXT, leg TEXT, session_key TEXT)`,
		`INSERT INTO sessions(id,started_at,ended_at,mode,endpoint,parameters) VALUES(1,'2026-09-10T00:00:00Z',NULL,'TCP','127.0.0.1:502','')`,
		`INSERT INTO received_data(id,session_id,received_at,source,size_bytes,raw_data,text_data,is_utf8,packet_id,direction) VALUES(1,1,'2026-09-10T00:00:01Z','响应帧',3,x'010203','',0,'legacy-packet','RX')`,
	}
	for _, statement := range statements { if _, err := db.Exec(statement); err != nil { t.Fatal(err) } }
	if err := db.Close(); err != nil { t.Fatal(err) }
	store, err := OpenStore(dir)
	if err != nil { t.Fatal(err) }
	defer store.Close()
	var events int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&events); err != nil { t.Fatal(err) }
	if events != 1 { t.Fatalf("migrated events = %d, want 1", events) }
	var payload []byte
	if err := store.db.QueryRow(`SELECT raw_bytes FROM event_payloads WHERE event_id=1`).Scan(&payload); err != nil { t.Fatal(err) }
	if !bytes.Equal(payload, []byte{1, 2, 3}) { t.Fatalf("migrated payload = % X", payload) }
	var uid, protocol string
	if err := store.db.QueryRow(`SELECT session_uid,protocol FROM sessions WHERE id=1`).Scan(&uid, &protocol); err != nil { t.Fatal(err) }
	if !strings.HasPrefix(uid, "legacy-") || protocol != "tcp" { t.Fatalf("migrated session uid=%q protocol=%q", uid, protocol) }
	backups, err := filepath.Glob(path + ".pre-v1.6-*.bak")
	if err != nil || len(backups) != 1 { t.Fatalf("migration backup files = %v, err=%v", backups, err) }
}

func TestVolumeArchiveAndSnapshotVerification(t *testing.T) {
	oldLimit := databaseSizeLimit
	databaseSizeLimit = 32 << 10
	t.Cleanup(func() { databaseSizeLimit = oldLimit })
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil { t.Fatal(err) }
	if err := store.StartSession("串口", "COM4", ""); err != nil { t.Fatal(err) }
	if err := store.Record(Packet{Timestamp: time.Now(), Source: "RX", Direction: "RX", Data: bytes.Repeat([]byte{0xa5}, 80<<10)}); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := store.Flush(ctx); err != nil { t.Fatal(err) }
	archives, err := filepath.Glob(filepath.Join(dir, "serial-data-*.sqlite3.gz"))
	if err != nil || len(archives) == 0 { t.Fatalf("expected a verified archive, got %v (%v)", archives, err) }
	for _, archive := range archives {
		if _, err := os.Stat(archive + ".sha256"); err != nil { t.Fatalf("archive checksum missing: %v", err) }
		db, release, err := OpenArchiveReadOnly(dir, filepath.Base(archive))
		if err != nil { t.Fatal(err) }
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&n); err != nil { release(); t.Fatal(err) }
		release()
		if n == 0 { t.Fatal("archive contains no events") }
	}
	snapshot := filepath.Join(dir, "manual-snapshot.sqlite3")
	if err := store.ExportSnapshot(ctx, snapshot); err != nil { t.Fatal(err) }
	check, err := openSQLite(snapshot, true, 1, 1)
	if err != nil { t.Fatal(err) }
	if err := verifyDatabase(check); err != nil { check.Close(); t.Fatal(err) }
	_ = check.Close()
	if err := store.Close(); err != nil { t.Fatal(err) }
}
