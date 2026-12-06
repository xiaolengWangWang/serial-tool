package core

import (
	"encoding/hex"
	"runtime"
	"sync"
	"testing"
)

func TestNewUnifiedEventUIDConcurrentUniquenessAndFormat(t *testing.T) {
	const (
		workers = 16
		perWorker = 1024
	)
	uids := make(chan string, workers*perWorker)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				uid, err := newUnifiedEventUID()
				if err != nil {
					errs <- err
					return
				}
				uids <- uid
			}
		}()
	}
	wg.Wait()
	close(uids)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	seen := make(map[string]struct{}, workers*perWorker)
	for uid := range uids {
		if len(uid) != 32 {
			t.Fatalf("event UID length = %d, want 32: %q", len(uid), uid)
		}
		if _, err := hex.DecodeString(uid); err != nil {
			t.Fatalf("event UID is not hexadecimal: %q: %v", uid, err)
		}
		if _, exists := seen[uid]; exists {
			t.Fatalf("duplicate event UID generated: %s", uid)
		}
		seen[uid] = struct{}{}
	}
	if len(seen) != workers*perWorker {
		t.Fatalf("generated %d unique UIDs, want %d", len(seen), workers*perWorker)
	}
}

var benchmarkUnifiedEventUIDSink string

func BenchmarkUnifiedEventUID(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		uid, err := newUnifiedEventUID()
		if err != nil {
			b.Fatal(err)
		}
		benchmarkUnifiedEventUIDSink = uid
	}
}


// BenchmarkUnifiedEventUIDParallel isolates contention in the process-local
// UID allocator. Run with -cpu=1,4,16 to distinguish allocator cost from
// SQLite and Recorder queue costs.
func BenchmarkUnifiedEventUIDParallel(b *testing.B) {
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		var last string
		for pb.Next() {
			uid, err := newUnifiedEventUID()
			if err != nil {
				b.Error(err)
				return
			}
			last = uid
		}
		runtime.KeepAlive(last)
	})
}
