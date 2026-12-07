//go:build !windows

package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func openEngineStoreWithFailedRecorder(t *testing.T) (*EngineStore, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.recorder.Close(context.Background()); err != nil {
		t.Fatalf("close initial idle Recorder: %v", err)
	}
	store.recorder = newUnifiedRecorder(func(context.Context, []UnifiedEvent) error {
		return errors.New("injected permanent write failure")
	})
	store.SetCaptureKey("close-sidecar-recovery-session")
	if err := store.StartSession(string(ModeTCPClient), "127.0.0.1:5512", "protocol=TCP"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, dir
}

func TestEngineStoreRetainsDBAndLeaseWhenSidecarPersistenceFails(t *testing.T) {
	if syscall.Geteuid() == 0 {
		t.Skip("directory permission failure is not enforceable when tests run as root")
	}
	store, dir := openEngineStoreWithFailedRecorder(t)
	leasePath := store.lease.Name()

	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	closeErr := store.closeWithContext(context.Background())
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if closeErr == nil || !strings.Contains(closeErr.Error(), "写入失败批次 sidecar 失败") {
		t.Fatalf("close error = %v, want sidecar persistence failure", closeErr)
	}
	if store.closeComplete {
		t.Fatal("sidecar persistence failure marked EngineStore close complete")
	}
	if _, err := os.Stat(leasePath); err != nil {
		t.Fatalf("Lease was released after sidecar persistence failed: %v", err)
	}
	if _, err := store.db.VolumeMetadata(context.Background()); err != nil {
		t.Fatalf("database was closed after sidecar persistence failed: %v", err)
	}
	if matches, err := filepath.Glob(filepath.Join(dir, "commbox-failed-batch-*.json*")); err != nil || len(matches) != 0 {
		t.Fatalf("failed sidecar write left partial files %v (error %v)", matches, err)
	}

	retryErr := store.closeWithContext(context.Background())
	if retryErr == nil {
		t.Fatal("successful sidecar persistence must still report the retained Recorder write failure")
	}
	if !store.closeComplete {
		t.Fatal("close retry did not finish after sidecar persistence became available")
	}
	if _, err := os.Stat(leasePath); !os.IsNotExist(err) {
		t.Fatalf("Lease remains after successful close retry: %v", err)
	}
	matches, err := filepath.Glob(filepath.Join(dir, "commbox-failed-batch-*.json"))
	if err != nil || len(matches) != 1 || matches[0] != store.failedBatchSidecarPath {
		t.Fatalf("persisted sidecar files = %v, expected exactly %q (error %v)", matches, store.failedBatchSidecarPath, err)
	}

	_ = store.closeWithContext(context.Background())
	matches, err = filepath.Glob(filepath.Join(dir, "commbox-failed-batch-*.json"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("repeated completed Close generated duplicate sidecars: %v (error %v)", matches, err)
	}
}

func TestEngineStoreCloseRetryAfterLeaseCleanupFailureDoesNotDuplicateSidecar(t *testing.T) {
	store, dir := openEngineStoreWithFailedRecorder(t)
	leasePath := store.lease.Name()
	heldPath := leasePath + ".held"
	if err := os.Rename(leasePath, heldPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(leasePath, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(leasePath, "keep")
	if err := os.WriteFile(marker, []byte("block lease removal"), 0o600); err != nil {
		t.Fatal(err)
	}

	firstErr := store.closeWithContext(context.Background())
	if firstErr == nil || !strings.Contains(firstErr.Error(), "删除 SQLite Lease 文件失败") {
		t.Fatalf("first close error = %v, want Lease cleanup failure", firstErr)
	}
	if !store.leaseClosed {
		t.Fatal("Lease descriptor was not marked closed after cleanup failure")
	}
	sidecarPath := store.failedBatchSidecarPath
	if sidecarPath == "" {
		t.Fatal("failed-batch sidecar was not persisted before Lease cleanup")
	}
	if _, err := os.Stat(sidecarPath); err != nil {
		t.Fatalf("persisted sidecar is missing after Lease cleanup failure: %v", err)
	}

	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(leasePath); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(heldPath); err != nil {
		t.Fatal(err)
	}

	secondErr := store.closeWithContext(context.Background())
	if secondErr == nil {
		t.Fatal("close retry must preserve the original Recorder write failure")
	}
	if !store.closeComplete {
		t.Fatal("close retry did not finish after Lease cleanup became available")
	}
	if store.failedBatchSidecarPath != sidecarPath {
		t.Fatalf("sidecar path changed across Close retry: %q != %q", store.failedBatchSidecarPath, sidecarPath)
	}
	matches, err := filepath.Glob(filepath.Join(dir, "commbox-failed-batch-*.json"))
	if err != nil || len(matches) != 1 || matches[0] != sidecarPath {
		t.Fatalf("Close retry duplicated or lost sidecar: %v (error %v)", matches, err)
	}
}
