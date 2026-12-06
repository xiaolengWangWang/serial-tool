package core

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// BenchmarkUnifiedRecorderCommitThroughput measures end-to-end accepted-to-committed
// throughput, including the final queue drain. It intentionally uses the production
// queue/batch/flush defaults rather than calling InsertEventsBatch directly.
func BenchmarkUnifiedRecorderCommitThroughput(b *testing.B) {
	ctx := context.Background()
	db, err := OpenUnifiedDB(ctx, filepath.Join(b.TempDir(), "recorder-throughput.sqlite3"))
	if err != nil {
		b.Fatal(err)
	}
	startedAt := time.Now().UTC().UnixMilli()
	session := UnifiedSession{
		UID: "benchmark-session",
		Protocol: "serial",
		Transport: "SERIAL",
		Target: "COM3",
		ConfigJSON: `{}`,
		StartedAt: startedAt,
	}
	if err := db.EnsureSession(ctx, session); err != nil {
		_ = db.Close()
		b.Fatal(err)
	}
	recorder, err := NewUnifiedRecorder(db)
	if err != nil {
		_ = db.Close()
		b.Fatal(err)
	}

	payload := []byte{0x01, 0x03, 0x00, 0x00, 0x00, 0x02}
	b.ReportAllocs()
	b.SetBytes(int64(len(payload)))
	b.ResetTimer()
	start := time.Now()
	for i := 0; i < b.N; i++ {
		eventUID, err := newUnifiedEventUID()
		if err != nil {
			b.Fatal(err)
		}
		event := UnifiedEvent{
			EventUID: eventUID,
			SessionUID: session.UID,
			Protocol: session.Protocol,
			Target: session.Target,
			StartedAt: session.StartedAt,
			Direction: "RX",
			EventType: "FRAME",
			Status: "SUCCESS",
			Transport: "SERIAL",
			Endpoint: "COM3",
			CreatedAt: startedAt + int64(i),
			Payload: payload,
			Summary: "benchmark serial RX",
		}
		for {
			switch recorder.Enqueue(event) {
			case EnqueueAccepted:
				goto accepted
			case EnqueueFull:
				time.Sleep(50 * time.Microsecond)
			default:
				b.Fatalf("recorder stopped while enqueueing event %d", i)
			}
		}
	accepted:
	}
	closeCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	if err := recorder.Close(closeCtx); err != nil {
		cancel()
		_ = db.Close()
		b.Fatal(err)
	}
	cancel()
	elapsed := time.Since(start)
	stats := recorder.Stats()
	if stats.Committed != int64(b.N) || stats.Uncommitted != 0 {
		_ = db.Close()
		b.Fatalf("commit accounting mismatch: accepted=%d committed=%d uncommitted=%d", stats.Accepted, stats.Committed, stats.Uncommitted)
	}
	b.StopTimer()
	b.ReportMetric(float64(stats.Committed)/elapsed.Seconds(), "events/s")
	if err := db.Close(); err != nil {
		b.Fatal(err)
	}
}
