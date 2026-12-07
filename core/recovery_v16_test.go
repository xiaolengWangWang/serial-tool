package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func failedBatchRecoveryTestEvent(uid, direction string, createdAt int64) UnifiedEvent {
	return UnifiedEvent{
		EventUID: uid,
		SessionUID: "failed-batch-recovery-session",
		Protocol: "tcp",
		Target: "127.0.0.1:5504",
		ConfigJSON: `{"mode":"TCP 客户端","parameters":"protocol=TCP"}`,
		StartedAt: 1796472000000,
		RequestID: "recovery-request-" + uid,
		Direction: direction,
		EventType: "FRAME",
		Status: "SUCCESS",
		Transport: "TCP",
		ConnectionID: "recovery-connection",
		Endpoint: "127.0.0.1:5504",
		Leg: "client",
		CreatedAt: createdAt,
		Payload: []byte{0x01, 0x03, byte(createdAt % 251), 0x2A},
		Summary: "failed batch recovery test",
		MetaJSON: `{"source":"recovery-test"}`,
	}
}

func TestRecoverFailedBatchSidecarReconcilesUnknownCommitAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("close EngineStore: %v", err)
		}
	}()

	ctx := context.Background()
	base := time.Now().UTC().UnixMilli()
	committed := failedBatchRecoveryTestEvent("recovery-already-committed", "TX", base)
	missing := failedBatchRecoveryTestEvent("recovery-not-committed", "RX", base+1)
	if err := store.db.InsertEventsBatch(ctx, []UnifiedEvent{committed}); err != nil {
		t.Fatal(err)
	}

	sidecarPath, err := writeFailedBatchSidecarAt(dir, store.db, []UnifiedEvent{committed, missing}, base+100)
	if err != nil {
		t.Fatal(err)
	}
	result, err := store.RecoverFailedBatchSidecar(ctx, sidecarPath)
	if err != nil {
		t.Fatalf("recover failed batch sidecar: %v", err)
	}
	if result.TotalEvents != 2 || result.AlreadyPresentEvents != 1 || result.RecoveredEvents != 1 {
		t.Fatalf("recovery result = %+v, want total=2 already=1 recovered=1", result)
	}
	if result.TargetVolumeID != store.VolumeID() {
		t.Fatalf("recovery target volume = %s, want active volume %s", result.TargetVolumeID, store.VolumeID())
	}

	var total, sessionCount int
	if err := store.db.WithRead(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRow("SELECT COUNT(*) FROM events WHERE event_uid IN (?,?)",
			committed.EventUID, missing.EventUID).Scan(&total); err != nil {
			return err
		}
		return tx.QueryRow("SELECT event_count FROM sessions WHERE session_uid=?",
			missing.SessionUID).Scan(&sessionCount)
	}); err != nil {
		t.Fatal(err)
	}
	if total != 2 || sessionCount != 2 {
		t.Fatalf("recovered event count=%d session event_count=%d, want 2/2", total, sessionCount)
	}

	var missingID int64
	if err := store.db.WithRead(ctx, func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT id FROM events WHERE event_uid=?", missing.EventUID).Scan(&missingID)
	}); err != nil {
		t.Fatal(err)
	}
	payload, err := store.db.GetEventPayload(ctx, store.VolumeID(), missingID)
	if err != nil {
		t.Fatal(err)
	}
	if string(payload) != string(missing.Payload) {
		t.Fatalf("recovered payload = %x, want %x", payload, missing.Payload)
	}

	// The sidecar remains available for audit. Re-running must reconcile both
	// event UIDs and must not increment event/session counters a second time.
	if _, err := os.Stat(sidecarPath); err != nil {
		t.Fatalf("original sidecar was removed: %v", err)
	}
	repeated, err := store.RecoverFailedBatchSidecar(ctx, sidecarPath)
	if err != nil {
		t.Fatalf("repeat sidecar recovery: %v", err)
	}
	if repeated.TotalEvents != 2 || repeated.AlreadyPresentEvents != 2 || repeated.RecoveredEvents != 0 {
		t.Fatalf("repeat recovery result = %+v, want total=2 already=2 recovered=0", repeated)
	}
	if err := store.db.WithRead(ctx, func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT event_count FROM sessions WHERE session_uid=?",
			missing.SessionUID).Scan(&sessionCount)
	}); err != nil {
		t.Fatal(err)
	}
	if sessionCount != 2 {
		t.Fatalf("repeat recovery duplicated session counters: %d", sessionCount)
	}
}

func TestRecoverFailedBatchSidecarRejectsForeignStoreAndMismatchedExistingEvent(t *testing.T) {
	dirA, dirB := t.TempDir(), t.TempDir()
	storeA, err := OpenEngineStore(dirA)
	if err != nil {
		t.Fatal(err)
	}
	defer storeA.Close()
	storeB, err := OpenEngineStore(dirB)
	if err != nil {
		t.Fatal(err)
	}
	defer storeB.Close()

	ctx := context.Background()
	base := time.Now().UTC().UnixMilli()
	foreignEvent := failedBatchRecoveryTestEvent("foreign-store-event", "TX", base)
	foreignSidecar, err := writeFailedBatchSidecarAt(dirA, storeA.db, []UnifiedEvent{foreignEvent}, base+10)
	if err != nil {
		t.Fatal(err)
	}
	foreignBytes, err := os.ReadFile(foreignSidecar)
	if err != nil {
		t.Fatal(err)
	}
	copiedForeignSidecar := filepath.Join(dirB, filepath.Base(foreignSidecar))
	if err := os.WriteFile(copiedForeignSidecar, foreignBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storeB.RecoverFailedBatchSidecar(ctx, copiedForeignSidecar); err == nil ||
		!strings.Contains(err.Error(), "其他 SQLite Store") {
		t.Fatalf("foreign store sidecar error = %v", err)
	}

	expected := failedBatchRecoveryTestEvent("recovery-content-mismatch", "RX", base+1)
	existing := expected
	existing.Payload = []byte("different already-committed payload")
	if err := storeB.db.InsertEventsBatch(ctx, []UnifiedEvent{existing}); err != nil {
		t.Fatal(err)
	}
	mismatchSidecar, err := writeFailedBatchSidecarAt(dirB, storeB.db, []UnifiedEvent{expected}, base+20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storeB.RecoverFailedBatchSidecar(ctx, mismatchSidecar); err == nil ||
		!strings.Contains(err.Error(), "内容与失败批次 sidecar 不一致") {
		t.Fatalf("mismatched existing event error = %v", err)
	}
}


func TestRecoverFailedBatchSidecarImportsLargeBatchInBoundedChunks(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("close EngineStore: %v", err)
		}
	}()

	const eventCount = 205
	base := time.Now().UTC().UnixMilli()
	events := make([]UnifiedEvent, 0, eventCount)
	for i := 0; i < eventCount; i++ {
		direction := "TX"
		if i%2 == 1 {
			direction = "RX"
		}
		events = append(events, failedBatchRecoveryTestEvent(
			fmt.Sprintf("recovery-chunk-%03d", i), direction, base+int64(i),
		))
	}
	sidecarPath, err := writeFailedBatchSidecarAt(dir, store.db, events, base+1000)
	if err != nil {
		t.Fatal(err)
	}
	result, err := store.RecoverFailedBatchSidecar(context.Background(), sidecarPath)
	if err != nil {
		t.Fatalf("recover 205-event sidecar: %v", err)
	}
	if result.TotalEvents != eventCount || result.AlreadyPresentEvents != 0 || result.RecoveredEvents != eventCount {
		t.Fatalf("large recovery result = %+v, want total/recovered=%d and already=0", result, eventCount)
	}
	var actual int
	if err := store.db.WithRead(context.Background(), func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT COUNT(*) FROM events").Scan(&actual)
	}); err != nil {
		t.Fatal(err)
	}
	if actual != eventCount {
		t.Fatalf("large recovery inserted %d events, want %d", actual, eventCount)
	}
}


func TestRecoverFailedBatchSidecarReconcilesAcrossSealedVolumes(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("close EngineStore: %v", err)
		}
	}()
	store.SetVolumeLimit(512 << 10)
	store.SetCaptureKey("failed-batch-recovery-session")
	if err := store.StartSession(string(ModeTCPClient), "127.0.0.1:5504", "protocol=TCP"); err != nil {
		t.Fatal(err)
	}
	waitEngineStoreRecorderIdle(t, store)

	ctx := context.Background()
	sessionUID := store.CurrentSessionUID()
	var startedAt int64
	var configJSON string
	if err := store.db.WithRead(ctx, func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT started_at,config_json FROM sessions WHERE session_uid=?", sessionUID).
			Scan(&startedAt, &configJSON)
	}); err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC().UnixMilli()
	committed := failedBatchRecoveryTestEvent("recovery-in-sealed-volume", "TX", base)
	committed.SessionUID = sessionUID
	committed.StartedAt = startedAt
	committed.ConfigJSON = configJSON
	missing := failedBatchRecoveryTestEvent("recovery-into-active-volume", "RX", base+1)
	missing.SessionUID = sessionUID
	missing.StartedAt = startedAt
	missing.ConfigJSON = configJSON

	sourceVolumeID := store.VolumeID()
	if err := store.db.InsertEventsBatch(ctx, []UnifiedEvent{committed}); err != nil {
		t.Fatal(err)
	}
	sidecarPath, err := writeFailedBatchSidecarAt(dir, store.db, []UnifiedEvent{committed, missing}, base+100)
	if err != nil {
		t.Fatal(err)
	}

	largePayload := make([]byte, 600<<10)
	for i := range largePayload {
		largePayload[i] = byte((i*17 + 9) % 251)
	}
	if err := store.Record(Packet{
		ID: "recovery-volume-rotation-trigger",
		SessionKey: sessionUID,
		Timestamp: time.Now().UTC(),
		Direction: "TX",
		Transport: "TCP",
		Endpoint: "127.0.0.1:5504",
		Source: "发送",
		Data: largePayload,
	}); err != nil {
		t.Fatal(err)
	}
	waitEngineStoreRecorderIdle(t, store)
	waitVolumeSequence(t, store, 2)
	if store.VolumeID() == sourceVolumeID {
		t.Fatal("volume rotation did not change the active volume ID")
	}

	result, err := store.RecoverFailedBatchSidecar(ctx, sidecarPath)
	if err != nil {
		t.Fatalf("recover sidecar across sealed and active volumes: %v", err)
	}
	if result.TotalEvents != 2 || result.AlreadyPresentEvents != 1 || result.RecoveredEvents != 1 {
		t.Fatalf("cross-volume recovery result = %+v, want total=2 already=1 recovered=1", result)
	}
	if result.TargetVolumeID != store.VolumeID() {
		t.Fatalf("recovery target volume = %s, want active volume %s", result.TargetVolumeID, store.VolumeID())
	}

	names, err := ListAnalysisDatabases(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 {
		t.Fatalf("database volume count = %d, want 2: %v", len(names), names)
	}
	for i, name := range names {
		db, err := openAnalysisDatabase(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		var committedCount, missingCount int
		err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE event_uid=?", committed.EventUID).Scan(&committedCount)
		if err == nil {
			err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE event_uid=?", missing.EventUID).Scan(&missingCount)
		}
		closeErr := db.Close()
		if err != nil {
			t.Fatal(err)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
		if i == 0 && (committedCount != 1 || missingCount != 0) {
			t.Fatalf("sealed volume contains committed/missing events = %d/%d, want 1/0", committedCount, missingCount)
		}
		if i == 1 && (committedCount != 0 || missingCount != 1) {
			t.Fatalf("active volume contains committed/missing events = %d/%d, want 0/1", committedCount, missingCount)
		}
	}
}


func TestRecoverFailedBatchSidecarRejectsTamperedV2Checksum(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("close EngineStore: %v", err)
		}
	}()

	ctx := context.Background()
	base := time.Now().UTC().UnixMilli()
	event := failedBatchRecoveryTestEvent("recovery-tampered-v2", "TX", base)
	path, err := writeFailedBatchSidecarAt(dir, store.db, []UnifiedEvent{event}, base+100)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(data), "failed batch recovery test", "tamper batch recovery test", 1)
	if tampered == string(data) {
		t.Fatal("test event summary was not found in the serialized sidecar")
	}
	if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecoverFailedBatchSidecar(ctx, path); err == nil ||
		!strings.Contains(err.Error(), "SHA-256 校验失败") {
		t.Fatalf("tampered v2 sidecar error = %v, want embedded checksum failure", err)
	}
}

func TestRecoverFailedBatchSidecarV1ReturnsUnverifiedWarning(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("close EngineStore: %v", err)
		}
	}()

	ctx := context.Background()
	base := time.Now().UTC().UnixMilli()
	event := failedBatchRecoveryTestEvent("recovery-legacy-v1", "RX", base)
	path, err := writeFailedBatchSidecarAt(dir, store.db, []UnifiedEvent{event}, base+100)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	document["format_version"] = json.RawMessage("1")
	delete(document, "sha256")
	legacy, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := store.RecoverFailedBatchSidecar(ctx, path)
	if err != nil {
		t.Fatalf("explicit v1 sidecar recovery failed: %v", err)
	}
	if result.ChecksumVerified {
		t.Fatal("legacy v1 sidecar was incorrectly reported as checksum-verified")
	}
	if len(result.Warnings) == 0 || !strings.Contains(strings.Join(result.Warnings, " "), "旧版 v1") {
		t.Fatalf("legacy v1 recovery warnings = %v, want an explicit checksum warning", result.Warnings)
	}
	if result.RecoveredEvents != 1 || result.TotalEvents != 1 {
		t.Fatalf("legacy v1 recovery result = %+v, want one recovered event", result)
	}
}
