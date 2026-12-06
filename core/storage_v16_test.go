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

func TestSessionSnapshotsRestoreLifecycleWithoutCopyingVolumeCounters(t *testing.T) {
	ctx := context.Background()
	first := openTestUnifiedDB(t, filepath.Join(t.TempDir(), "first.sqlite3"))
	if err := first.EnsureSession(ctx, UnifiedSession{
		UID:"session-open",Protocol:"tcp",Transport:"TCP",Target:"127.0.0.1:502",
		ConfigJSON:`{"mode":"TCP 客户端","parameters":"protocol=TCP"}`,StartedAt:1796472000000,
	}); err != nil { t.Fatal(err) }
	if err := first.EnsureSession(ctx, UnifiedSession{
		UID:"session-closed",Protocol:"serial",Transport:"SERIAL",Target:"COM4",
		ConfigJSON:`{"mode":"串口","parameters":"baud=9600"}`,StartedAt:1796471000000,
	}); err != nil { t.Fatal(err) }
	if err := first.EndSession(ctx,"session-closed",1796471100000); err != nil { t.Fatal(err) }
	result,err:=first.writer.ExecContext(ctx,`INSERT INTO events(event_uid,session_id,direction,event_type,status,created_at,payload_len,summary)
		SELECT 'snapshot-event',id,'RX','FRAME','SUCCESS',1796471000100,3,'closed session frame'
		FROM sessions WHERE session_uid='session-closed'`)
	if err!=nil{t.Fatal(err)}
	eventID,err:=result.LastInsertId();if err!=nil{t.Fatal(err)}
	if _,err:=first.writer.ExecContext(ctx,`INSERT INTO event_payloads(event_id,raw_bytes) VALUES(?,?)`,eventID,[]byte{1,2,3});err!=nil{t.Fatal(err)}
	meta,err:=first.VolumeMetadata(ctx);if err!=nil{t.Fatal(err)}
	snapshots,err:=first.SessionSnapshots(ctx);if err!=nil{t.Fatal(err)}
	if len(snapshots)!=2{t.Fatalf("snapshots=%d, want 2",len(snapshots))}
	if err:=first.Close();err!=nil{t.Fatal(err)}

	second,err:=OpenUnifiedDBWithIdentity(ctx,filepath.Join(t.TempDir(),"second.sqlite3"),recorder.VolumeIdentity{
		StoreUID:meta.StoreUID,Sequence:2,PreviousVolumeID:meta.VolumeID,
	});if err!=nil{t.Fatal(err)}
	defer second.Close()
	for _,snapshot:=range snapshots{if err:=second.RestoreSession(ctx,snapshot);err!=nil{t.Fatal(err)}}
	restored,err:=second.SessionSnapshots(ctx);if err!=nil{t.Fatal(err)}
	if len(restored)!=2{t.Fatalf("restored snapshots=%d, want 2",len(restored))}
	byUID:=map[string]UnifiedSessionSnapshot{}
	for _,snapshot:=range restored{byUID[snapshot.Session.UID]=snapshot}
	if byUID["session-open"].State!="OPEN"||byUID["session-open"].EndedAt!=0{
		t.Fatalf("open session state not preserved: %+v",byUID["session-open"])
	}
	if byUID["session-closed"].State!="CLOSED"||byUID["session-closed"].EndedAt!=1796471100000{
		t.Fatalf("closed session state not preserved: %+v",byUID["session-closed"])
	}
	var copiedEventCount int
	if err:=second.WithRead(ctx,func(tx *sql.Tx)error{return tx.QueryRow("SELECT COUNT(*) FROM events").Scan(&copiedEventCount)});err!=nil{t.Fatal(err)}
	if copiedEventCount!=0{t.Fatalf("old events were copied into new volume: %d",copiedEventCount)}
	var copiedPayloadBytes int64
	if err:=second.WithRead(ctx,func(tx *sql.Tx)error{return tx.QueryRow("SELECT payload_bytes FROM volume_meta WHERE singleton=1").Scan(&copiedPayloadBytes)});err!=nil{t.Fatal(err)}
	if copiedPayloadBytes!=0{t.Fatalf("old payload bytes copied into new volume: %d",copiedPayloadBytes)}
}

func TestInterruptOpenSessionsMarksCrashRecoveryState(t *testing.T) {
	ctx:=context.Background()
	db:=openTestUnifiedDB(t,filepath.Join(t.TempDir(),"interrupt.sqlite3"))
	if err:=db.EnsureSession(ctx,UnifiedSession{
		UID:"crashed-session",Protocol:"tcp",Transport:"TCP",Target:"127.0.0.1:502",
		ConfigJSON:"{}",StartedAt:1796472000000,
	});err!=nil{t.Fatal(err)}
	interruptedAt:=int64(1796473000000)
	if err:=db.InterruptOpenSessions(ctx,interruptedAt);err!=nil{t.Fatal(err)}
	snapshots,err:=db.SessionSnapshots(ctx);if err!=nil{t.Fatal(err)}
	if len(snapshots)!=1||snapshots[0].State!="INTERRUPTED"||snapshots[0].EndedAt!=interruptedAt{
		t.Fatalf("interrupted session snapshot = %+v",snapshots)
	}
}
