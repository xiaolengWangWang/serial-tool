package core

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readDiagnosticEntry(t *testing.T, archive *zip.ReadCloser, name string) string {
	t.Helper()
	for _, file := range archive.File {
		if file.Name != name { continue }
		reader, err := file.Open()
		if err != nil { t.Fatal(err) }
		content, err := io.ReadAll(reader)
		closeErr := reader.Close()
		if err != nil { t.Fatal(err) }
		if closeErr != nil { t.Fatal(closeErr) }
		return string(content)
	}
	t.Fatalf("diagnostic entry %q not found", name)
	return ""
}

func TestExportDiagnosticBundleIsMetadataOnly(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil { t.Fatal(err) }
	defer store.Close()

	store.SetCaptureKey("diagnostic-session")
	if err := store.StartSession(string(ModeTCPClient), "192.0.2.10:502", "password=diagnostic-secret"); err != nil { t.Fatal(err) }
	if err := store.Record(Packet{
		ID: "diagnostic-packet", SessionKey: "diagnostic-session",
		Direction: "TX", Transport: "TCP", Source: "发送",
		Data: []byte("RAW-PACKET-SECRET-DO-NOT-EXPORT"),
	}); err != nil { t.Fatal(err) }
	waitEngineStoreRecorderIdle(t, store)

	destination := filepath.Join(t.TempDir(), "commbox-diagnostic.zip")
	result, err := store.ExportDiagnosticBundle(context.Background(), destination)
	if err != nil { t.Fatal(err) }
	if result.Path != destination || result.SizeBytes <= 0 || result.VolumeCount != 1 {
		t.Fatalf("diagnostic result = %+v", result)
	}
	archive, err := zip.OpenReader(destination)
	if err != nil { t.Fatal(err) }
	defer archive.Close()

	manifestText := readDiagnosticEntry(t, archive, "manifest.json")
	var report DiagnosticReport
	if err := json.Unmarshal([]byte(manifestText), &report); err != nil { t.Fatal(err) }
	if !report.VolumeChainValid || report.VolumeCount != 1 || report.SchemaVersion != UnifiedSchemaVersion {
		t.Fatalf("diagnostic manifest = %+v", report)
	}
	if report.RawPayloadsIncluded { t.Fatal("diagnostic package must not include raw payloads") }
	if strings.Contains(manifestText, `"checksum_verified"`) {
		t.Fatal("volume diagnostics must not report an SHA-256 checksum that is not calculated")
	}
	if len(report.Volumes) != 1 || !report.Volumes[0].IntegrityOK || report.Volumes[0].ForeignKeyViolations != 0 {
		t.Fatalf("volume integrity report = %+v", report.Volumes)
	}
	chainText := readDiagnosticEntry(t, archive, "volume-chain.json")
	if !strings.Contains(chainText, report.ActiveVolumeID) { t.Fatal("volume chain report omitted active volume ID") }
	_ = readDiagnosticEntry(t, archive, "README.txt")
	_ = readDiagnosticEntry(t, archive, "integrity/commbox-volume-v2-000001.sqlite3.json")

	for _, file := range archive.File {
		if strings.HasSuffix(file.Name, ".sqlite3") || strings.HasSuffix(file.Name, ".gz") {
			t.Fatalf("raw database/archive unexpectedly included: %s", file.Name)
		}
		reader, err := file.Open()
		if err != nil { t.Fatal(err) }
		content, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil { t.Fatal(err) }
		text := string(content)
		if strings.Contains(text, "RAW-PACKET-SECRET-DO-NOT-EXPORT") ||
			strings.Contains(text, "diagnostic-secret") ||
			strings.Contains(text, "192.0.2.10:502") {
			t.Fatalf("diagnostic package contains sensitive session data in %s", file.Name)
		}
	}
}

func TestExportDiagnosticBundleSummarizesFailedBatchWithoutPayload(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil { t.Fatal(err) }
	defer store.Close()
	event := UnifiedEvent{
		EventUID: "failed-event-1", SessionUID: "failed-session-1", Protocol: "tcp",
		Target: "198.51.100.7:502", Direction: "TX", EventType: "FRAME", Status: "SUCCESS",
		CreatedAt: 1796472000100, StartedAt: 1796472000000,
		Payload: []byte("FAILED-BATCH-RAW-SECRET"),
	}
	path, err := writeFailedBatchSidecar(dir, store.db, []UnifiedEvent{event})
	if err != nil { t.Fatal(err) }
	if path == "" { t.Fatal("failed-batch sidecar path is empty") }

	destination := filepath.Join(t.TempDir(), "failed-batch-diagnostic.zip")
	result, err := store.ExportDiagnosticBundle(context.Background(), destination)
	if err != nil { t.Fatal(err) }
	if result.FailedBatchCount != 1 { t.Fatalf("failed batch count=%d, want 1", result.FailedBatchCount) }
	archive, err := zip.OpenReader(destination)
	if err != nil { t.Fatal(err) }
	defer archive.Close()
	index := readDiagnosticEntry(t, archive, "failed-batches/index.json")
	if !strings.Contains(index, `"event_count": 1`) || !strings.Contains(index, `"payload_bytes": 23`) {
		t.Fatalf("failed batch summary missing counts: %s", index)
	}
	if strings.Contains(index, "FAILED-BATCH-RAW-SECRET") || strings.Contains(index, "198.51.100.7:502") {
		t.Fatal("failed batch summary leaked raw payload or target")
	}
}

func TestExportDiagnosticBundleRedactsLocalDataDirectoryFromErrors(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sensitive-home-path-marker", "CommBox", "data")
	store, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	store.mu.Lock()
	store.lastRotationError = fmt.Errorf("archive failed for %s: permission denied", dir)
	store.mu.Unlock()
	// A directory with a sidecar filename causes ReadFile to return an OS error
	// that normally embeds the absolute path.
	badSidecar := filepath.Join(dir, "commbox-failed-batch-path-leak.json")
	if err := os.Mkdir(badSidecar, 0o700); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "redacted-diagnostic.zip")
	if _, err := store.ExportDiagnosticBundle(context.Background(), destination); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(destination)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()

	for _, name := range []string{"manifest.json", "failed-batches/index.json"} {
		content := readDiagnosticEntry(t, archive, name)
		if strings.Contains(content, dir) || strings.Contains(content, "sensitive-home-path-marker") {
			t.Fatalf("%s leaked the absolute data directory: %s", name, content)
		}
	}
	var report DiagnosticReport
	if err := json.Unmarshal([]byte(readDiagnosticEntry(t, archive, "manifest.json")), &report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.LastRotationError, "<data-dir>") {
		t.Fatalf("last rotation error was not sanitized: %q", report.LastRotationError)
	}
}

func TestExportDiagnosticBundleRefusesOverwrite(t *testing.T) {
	store, err := OpenEngineStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer store.Close()
	destination := filepath.Join(t.TempDir(), "existing.zip")
	if err := os.WriteFile(destination, []byte("keep"), 0o600); err != nil { t.Fatal(err) }
	if _, err := store.ExportDiagnosticBundle(context.Background(), destination); err == nil {
		t.Fatal("diagnostic export overwrote an existing file")
	}
	data, err := os.ReadFile(destination)
	if err != nil { t.Fatal(err) }
	if string(data) != "keep" { t.Fatal("existing diagnostic destination was modified") }
}


func TestExportDiagnosticBundleDoesNotBlockPacketWrites(t *testing.T) {
	store := openEngineStoreForTest(t)
	store.SetCaptureKey("diagnostic-concurrent-write-session")
	if err := store.StartSession(string(ModeTCPClient), "127.0.0.1:5503", "protocol=TCP"); err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, 16<<20)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	if err := store.Record(Packet{
		ID: "diagnostic-export-seed", SessionKey: "diagnostic-concurrent-write-session",
		Direction: "TX", Transport: "TCP", Data: payload,
	}); err != nil {
		t.Fatal(err)
	}
	waitEngineStoreRecorderIdle(t, store)

	exportDone := make(chan error, 1)
	go func() {
		_, err := store.ExportDiagnosticBundle(context.Background(), filepath.Join(store.Dir(), "concurrent-diagnostic.zip"))
		exportDone <- err
	}()

	deadline := time.Now().Add(10 * time.Second)
	observedExport := false
	storeMutexAvailable := false
	for time.Now().Before(deadline) {
		if store.rotationMu.TryLock() {
			store.rotationMu.Unlock()
		} else {
			observedExport = true
			if store.mu.TryLock() {
				store.mu.Unlock()
				storeMutexAvailable = true
				break
			}
		}
		select {
		case err := <-exportDone:
			if err != nil {
				t.Fatalf("export diagnostic bundle: %v", err)
			}
			if !storeMutexAvailable {
				t.Fatal("diagnostic export completed without exposing a write-available window")
			}
		default:
		}
		time.Sleep(time.Millisecond)
	}
	if !observedExport {
		t.Fatal("did not observe diagnostic export holding the rotation lock")
	}
	if !storeMutexAvailable {
		t.Fatal("diagnostic export held EngineStore.mu for the duration of volume inspection")
	}

	if err := store.Record(Packet{
		ID: "diagnostic-export-concurrent-rx", SessionKey: "diagnostic-concurrent-write-session",
		Direction: "RX", Transport: "TCP", Data: []byte{0x01, 0x03, 0x02, 0x00, 0x2A},
	}); err != nil {
		t.Fatalf("packet write was blocked or rejected during diagnostic export: %v", err)
	}
	waitEngineStoreRecorderIdle(t, store)
	select {
	case err := <-exportDone:
		if err != nil {
			t.Fatalf("export diagnostic bundle: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("diagnostic export did not finish")
	}
}
