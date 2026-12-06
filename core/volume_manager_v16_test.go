package core

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"serial-tool/core/recorder"
)

func TestOpenEngineStoreRemovesUnpublishedVolumeCandidate(t *testing.T) {
	dir := t.TempDir()
	firstPath := unifiedVolumePath(dir, 1)
	first, err := OpenUnifiedDBWithIdentity(context.Background(), firstPath, recorder.VolumeIdentity{
		StoreUID: "store-pending-test", VolumeID: "volume-pending-test-1", Sequence: 1,
	})
	if err != nil { t.Fatal(err) }
	if err := first.EnsureSession(context.Background(), UnifiedSession{
		UID: "pending-session", Protocol: "tcp", Transport: "TCP", Target: "127.0.0.1:6001",
		ConfigJSON: `{"mode":"TCP 客户端"}`, StartedAt: 1796472000000,
	}); err != nil { t.Fatal(err) }
	if err := first.Close(); err != nil { t.Fatal(err) }

	pending := unifiedVolumePath(dir, 2) + ".pending"
	if err := os.WriteFile(pending, []byte("incomplete candidate"), 0o600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(pending+"-wal", []byte("partial wal"), 0o600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(pending+"-shm", []byte("partial shm"), 0o600); err != nil { t.Fatal(err) }

	store, err := OpenEngineStore(dir)
	if err != nil { t.Fatal(err) }
	defer store.Close()
	if store.VolumeSequence() != 1 { t.Fatalf("active sequence=%d, want 1", store.VolumeSequence()) }
	for _, path := range []string{pending, pending+"-wal", pending+"-shm"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) { t.Fatalf("unpublished candidate remains: %s (%v)", path, err) }
	}
}

func TestOpenEngineStoreRecoversPublishedCandidateBeforeOldVolumeSeal(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	firstPath := unifiedVolumePath(dir, 1)
	first, err := OpenUnifiedDBWithIdentity(ctx, firstPath, recorder.VolumeIdentity{
		StoreUID: "store-rollover-recovery", VolumeID: "volume-rollover-1", Sequence: 1,
	})
	if err != nil { t.Fatal(err) }
	session := UnifiedSession{
		UID: "recovered-session", Protocol: "tcp", Transport: "TCP", Target: "127.0.0.1:6002",
		ConfigJSON: `{"mode":"TCP 客户端","parameters":"protocol=TCP"}`, StartedAt: 1796472000000,
	}
	if err := first.EnsureSession(ctx, session); err != nil { t.Fatal(err) }
	firstVolumeID := first.VolumeID()
	if err := first.Close(); err != nil { t.Fatal(err) }

	secondPath := unifiedVolumePath(dir, 2)
	second, err := OpenUnifiedDBWithIdentity(ctx, secondPath, recorder.VolumeIdentity{
		StoreUID: "store-rollover-recovery", VolumeID: "volume-rollover-2", Sequence: 2,
		PreviousVolumeID: firstVolumeID,
	})
	if err != nil { t.Fatal(err) }
	if err := second.RestoreSession(ctx, UnifiedSessionSnapshot{Session: session, State: "OPEN"}); err != nil { t.Fatal(err) }
	if err := second.Close(); err != nil { t.Fatal(err) }

	store, err := OpenEngineStore(dir)
	if err != nil { t.Fatal(err) }
	defer store.Close()
	if store.VolumeSequence() != 2 { t.Fatalf("active sequence=%d, want 2", store.VolumeSequence()) }

	var firstState, secondState string
	oldDB, err := OpenUnifiedDB(ctx, firstPath)
	if err != nil { t.Fatal(err) }
	if err := oldDB.WithRead(ctx, func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT state FROM volume_meta WHERE singleton=1").Scan(&firstState)
	}); err != nil { t.Fatal(err) }
	if err := oldDB.Close(); err != nil { t.Fatal(err) }
	if err := store.db.WithRead(ctx, func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT state FROM sessions WHERE session_uid=?", session.UID).Scan(&secondState)
	}); err != nil { t.Fatal(err) }
	if firstState != "SEALED" { t.Fatalf("previous volume state=%s, want SEALED", firstState) }
	if secondState != "INTERRUPTED" { t.Fatalf("recovered session state=%s, want INTERRUPTED", secondState) }
}

func TestValidateUnifiedVolumeChainRejectsBrokenPreviousID(t *testing.T) {
	volumes := []unifiedVolumeFile{
		{sequence: 1, meta: recorder.VolumeMetadata{StoreUID: "store", VolumeID: "volume-1", Sequence: 1}},
		{sequence: 2, meta: recorder.VolumeMetadata{StoreUID: "store", VolumeID: "volume-2", Sequence: 2, PreviousVolumeID: "wrong-volume"}},
	}
	if err := validateUnifiedVolumeChain(volumes); err == nil {
		t.Fatal("broken previous_volume_id was accepted")
	}
}

func TestEngineStoreRotationFailureLeavesOldRecorderWritable(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil { t.Fatal(err) }
	defer store.Close()
	store.SetCaptureKey("rotation-failure-session")
	if err := store.StartSession(string(ModeTCPClient), "127.0.0.1:6003", ""); err != nil { t.Fatal(err) }

	conflict := unifiedVolumePath(dir, 2)
	if err := os.WriteFile(conflict, []byte("do not overwrite"), 0o600); err != nil { t.Fatal(err) }
	if err := store.rotateVolume(context.Background()); err == nil {
		t.Fatal("rotation should reject an existing next-volume path")
	}
	if store.VolumeSequence() != 1 { t.Fatalf("volume sequence changed after rejected rotation: %d", store.VolumeSequence()) }
	if err := store.Record(Packet{
		ID: "after-rotation-rejected", SessionKey: "rotation-failure-session",
		Direction: "TX", Transport: "TCP", Data: []byte{1, 2, 3},
	}); err != nil { t.Fatalf("old recorder stopped accepting events after rejected rotation: %v", err) }
	waitEngineStoreRecorderIdle(t, store)
}
