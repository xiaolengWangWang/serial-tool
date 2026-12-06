package core

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// BenchmarkUnifiedRecorderEnqueue isolates the in-memory queue, payload ownership
// copy, and producer synchronization from SQLite transaction latency.
func BenchmarkUnifiedRecorderEnqueue(b *testing.B) {
	recorder := &UnifiedRecorder{
		queue: make(chan UnifiedEvent, 4096),
		batchSize: 100,
		flush: 150 * time.Millisecond,
		done: make(chan struct{}),
		writeBatch: func(context.Context, []UnifiedEvent) error { return nil },
	}
	go recorder.run()

	payload := []byte{0x01, 0x03, 0x00, 0x00, 0x00, 0x02}
	b.ReportAllocs()
	b.ResetTimer()
	start := time.Now()
	for i := 0; i < b.N; i++ {
		event := UnifiedEvent{
			EventUID: fmt.Sprintf("enqueue-%d", i),
			SessionUID: "benchmark-session",
			Protocol: "serial",
			Target: "COM3",
			StartedAt: 1796464800000,
			Direction: "RX",
			EventType: "FRAME",
			Status: "SUCCESS",
			Transport: "SERIAL",
			Endpoint: "COM3",
			CreatedAt: 1796464800000 + int64(i),
			Payload: payload,
			Summary: "serial RX benchmark",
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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	if err := recorder.Close(ctx); err != nil {
		cancel()
		b.Fatal(err)
	}
	cancel()
	elapsed := time.Since(start)
	stats := recorder.Stats()
	b.StopTimer()
	if stats.Committed != int64(b.N) || stats.Uncommitted != 0 {
		b.Fatalf("enqueue accounting mismatch: accepted=%d committed=%d uncommitted=%d", stats.Accepted, stats.Committed, stats.Uncommitted)
	}
	b.ReportMetric(float64(stats.Committed)/elapsed.Seconds(), "events/s")
}

// BenchmarkUnifiedDBInsertEventsBatch isolates the validated SQLite transaction
// and its schema triggers/indexes from the recorder goroutine and queue.
func BenchmarkUnifiedDBInsertEventsBatch(b *testing.B) {
	ctx := context.Background()
	db, err := OpenUnifiedDB(ctx, filepath.Join(b.TempDir(), "batch-throughput.sqlite3"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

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
		b.Fatal(err)
	}

	const batchSize = 100
	payload := []byte{0x01, 0x03, 0x00, 0x00, 0x00, 0x02}
	batch := make([]UnifiedEvent, batchSize)
	b.ReportAllocs()
	b.SetBytes(int64(batchSize * len(payload)))
	b.ResetTimer()
	start := time.Now()
	for i := 0; i < b.N; i++ {
		for j := range batch {
			sequence := i*batchSize + j
			batch[j] = UnifiedEvent{
				EventUID: fmt.Sprintf("db-batch-%d", sequence),
				SessionUID: session.UID,
				Protocol: session.Protocol,
				Target: session.Target,
				StartedAt: session.StartedAt,
				Direction: "RX",
				EventType: "FRAME",
				Status: "SUCCESS",
				Transport: "SERIAL",
				Endpoint: "COM3",
				CreatedAt: startedAt + int64(sequence),
				Payload: payload,
				Summary: "serial RX benchmark",
			}
		}
		if err := db.InsertEventsBatch(ctx, batch); err != nil {
			b.Fatal(err)
		}
	}
	elapsed := time.Since(start)
	b.StopTimer()
	events := int64(b.N * batchSize)
	b.ReportMetric(float64(events)/elapsed.Seconds(), "events/s")
}
