package core

import (
	"context"
	"database/sql"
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
