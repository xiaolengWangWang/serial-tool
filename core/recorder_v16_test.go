package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func sampleUnifiedEvent(i int) UnifiedEvent {
	return UnifiedEvent{SessionUID:"session-queue-test",Protocol:"serial",Target:"COM3",StartedAt:1796464800000,RequestID:fmt.Sprintf("req-%d",i),Direction:"RX",Status:"SUCCESS",CreatedAt:time.Now().UTC().UnixMilli(),Payload:[]byte{byte(i),0x03},Summary:"serial RX test"}
}

func TestInsertEventsBatchSeparatesPayloadAndPreservesRTT(t *testing.T) {
	db:=openTestUnifiedDB(t,filepath.Join(t.TempDir(),"batch.sqlite3"))
	rtt:=int64(82)
	first:=sampleUnifiedEvent(1); first.RTTUS=&rtt
	batch:=[]UnifiedEvent{first,sampleUnifiedEvent(2)}
	if err:=db.InsertEventsBatch(context.Background(),batch); err!=nil { t.Fatal(err) }
	if err:=db.WithRead(context.Background(),func(tx *sql.Tx) error {
		var count,payloads int
		var gotRTT sql.NullInt64
		if err:=tx.QueryRow("SELECT COUNT(*) FROM events").Scan(&count); err!=nil{return err}
		if err:=tx.QueryRow("SELECT COUNT(*) FROM event_payloads").Scan(&payloads); err!=nil{return err}
		if err:=tx.QueryRow("SELECT rtt_us FROM events WHERE request_id='req-1'").Scan(&gotRTT); err!=nil{return err}
		if count!=2||payloads!=2||!gotRTT.Valid||gotRTT.Int64!=82 {t.Fatalf("events=%d payloads=%d rtt=%+v",count,payloads,gotRTT)}
		if _,err:=tx.Exec("INSERT INTO events(session_id,direction,status,created_at) VALUES(1,'BAD','SUCCESS',1)"); err==nil {t.Fatal("CHECK constraint accepted invalid direction")}
		return nil
	});err!=nil{t.Fatal(err)}
}

func TestInsertEventsBatchRejectsInvalidBatchAtomically(t *testing.T) {
	db:=openTestUnifiedDB(t,filepath.Join(t.TempDir(),"invalid.sqlite3"))
	first:=sampleUnifiedEvent(1); second:=sampleUnifiedEvent(2); second.Direction="bad"
	if err:=db.InsertEventsBatch(context.Background(),[]UnifiedEvent{first,second});err==nil{t.Fatal("invalid event was accepted")}
	if err:=db.WithRead(context.Background(),func(tx *sql.Tx)error{var n int;if err:=tx.QueryRow("SELECT COUNT(*) FROM events").Scan(&n);err!=nil{return err};if n!=0{t.Fatalf("partial batch persisted %d events",n)};return nil});err!=nil{t.Fatal(err)}
}

func TestUnifiedRecorderDrainsAcceptedEventsOnClose(t *testing.T) {
	db:=openTestUnifiedDB(t,filepath.Join(t.TempDir(),"recorder.sqlite3"))
	r,err:=NewUnifiedRecorder(db);if err!=nil{t.Fatal(err)}
	const n=250
	for i:=0;i<n;i++{if got:=r.Enqueue(sampleUnifiedEvent(i));got!=EnqueueAccepted{t.Fatalf("enqueue %d = %s",i,got)}}
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel()
	if err:=r.Close(ctx);err!=nil{t.Fatal(err)}
	s:=r.Stats();if s.Accepted!=n||s.Committed!=n||s.Uncommitted!=0{t.Fatalf("unexpected stats: %+v",s)}
}

func TestUnifiedRecorderConcurrentEnqueueAndClose(t *testing.T) {
	db:=openTestUnifiedDB(t,filepath.Join(t.TempDir(),"concurrent.sqlite3"))
	r,err:=NewUnifiedRecorder(db);if err!=nil{t.Fatal(err)}
	var wg sync.WaitGroup
	for g:=0;g<8;g++{wg.Add(1);go func(g int){defer wg.Done();for i:=0;i<100;i++{r.Enqueue(sampleUnifiedEvent(g*100+i))}}(g)}
	wg.Wait()
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel()
	if err:=r.Close(ctx);err!=nil{t.Fatal(err)}
	s:=r.Stats();if s.Accepted!=s.Committed{t.Fatalf("accepted/committed mismatch: %+v",s)}
}

func TestUnifiedRecorderRejectsAfterClose(t *testing.T) {
	db:=openTestUnifiedDB(t,filepath.Join(t.TempDir(),"closed.sqlite3"))
	r,err:=NewUnifiedRecorder(db);if err!=nil{t.Fatal(err)}
	if err:=r.Close(context.Background());err!=nil{t.Fatal(err)}
	if got:=r.Enqueue(sampleUnifiedEvent(1));got!=EnqueueClosed{t.Fatalf("enqueue after close = %s",got)}
	if s:=r.Stats();s.RejectedClose!=1{t.Fatalf("unexpected stats: %+v",s)}
}

func TestUnifiedRecorderQueueCapacity(t *testing.T) {
	db:=openTestUnifiedDB(t,filepath.Join(t.TempDir(),"capacity.sqlite3"))
	r:=&UnifiedRecorder{db:db,queue:make(chan UnifiedEvent,4096),batchSize:100,flush:150*time.Millisecond,done:make(chan struct{})}
	for i:=0;i<4096;i++{if got:=r.Enqueue(sampleUnifiedEvent(i));got!=EnqueueAccepted{t.Fatalf("enqueue %d = %s",i,got)}}
	if got:=r.Enqueue(sampleUnifiedEvent(9999));got!=EnqueueFull{t.Fatalf("enqueue full = %s",got)}
	s:=r.Stats();if s.Accepted!=4096||s.RejectedFull!=1||s.QueueDepth!=4096{t.Fatalf("unexpected capacity stats: %+v",s)}
}

func TestUnifiedRecorderCopiesPayloadOnEnqueue(t *testing.T) {
	db := openTestUnifiedDB(t, filepath.Join(t.TempDir(), "payload-copy.sqlite3"))
	r, err := NewUnifiedRecorder(db)
	if err != nil { t.Fatal(err) }
	payload := []byte{0x01, 0x03, 0x00}
	event := sampleUnifiedEvent(77)
	event.RequestID = "copy-check"
	event.Payload = payload
	if got := r.Enqueue(event); got != EnqueueAccepted { t.Fatalf("enqueue = %s", got) }
	payload[0] = 0xFF
	if err := r.Close(context.Background()); err != nil { t.Fatal(err) }
	if err := db.WithRead(context.Background(), func(tx *sql.Tx) error {
		var got []byte
		if err := tx.QueryRow("SELECT p.raw_bytes FROM event_payloads p JOIN events e ON e.id=p.event_id WHERE e.request_id='copy-check'").Scan(&got); err != nil { return err }
		if len(got) != 3 || got[0] != 0x01 { t.Fatalf("stored payload changed after enqueue: % X", got) }
		return nil
	}); err != nil { t.Fatal(err) }
}

func TestUnifiedRecorderRetriesTransientErrors(t *testing.T) {
	db := openTestUnifiedDB(t, filepath.Join(t.TempDir(), "retry.sqlite3"))
	var attempts atomic.Int32
	r := &UnifiedRecorder{
		db: db, queue: make(chan UnifiedEvent, 4096), batchSize: 100,
		flush: 150 * time.Millisecond, done: make(chan struct{}),
		writeBatch: func(ctx context.Context, batch []UnifiedEvent) error {
			if attempts.Add(1) < 3 { return errors.New("database is locked") }
			return db.InsertEventsBatch(ctx, batch)
		},
	}
	go r.run()
	if got := r.Enqueue(sampleUnifiedEvent(1)); got != EnqueueAccepted { t.Fatalf("enqueue = %s", got) }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.Close(ctx); err != nil { t.Fatal(err) }
	if attempts.Load() != 3 { t.Fatalf("write attempts = %d, want 3", attempts.Load()) }
	stats := r.Stats()
	if stats.Committed != 1 || stats.Uncommitted != 0 { t.Fatalf("unexpected retry stats: %+v", stats) }
}

func TestUnifiedRecorderDoesNotRetryUnknownCommitOutcome(t *testing.T) {
	db := openTestUnifiedDB(t, filepath.Join(t.TempDir(), "unknown-commit.sqlite3"))
	var attempts atomic.Int32
	r := &UnifiedRecorder{
		db: db, queue: make(chan UnifiedEvent, 4096), batchSize: 100,
		flush: 150 * time.Millisecond, done: make(chan struct{}),
		writeBatch: func(context.Context, []UnifiedEvent) error {
			attempts.Add(1)
			return &BatchWriteError{Stage: "commit", Err: errors.New("connection lost after commit")}
		},
	}
	go r.run()
	if got := r.Enqueue(sampleUnifiedEvent(1)); got != EnqueueAccepted { t.Fatalf("enqueue = %s", got) }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.Close(ctx); err == nil { t.Fatal("unknown commit outcome was reported as success") }
	if attempts.Load() != 1 { t.Fatalf("unknown commit was retried %d times", attempts.Load()) }
	stats := r.Stats()
	if stats.OutcomeUnknown != 1 || stats.FailedBatch != 1 || stats.Uncommitted != 1 {
		t.Fatalf("unexpected unknown commit stats: %+v", stats)
	}
	if len(r.FailedEvents()) != 1 { t.Fatal("failed batch was not retained") }
}

func TestUnifiedRecorderRetainsPermanentFailureAndStopsIntake(t *testing.T) {
	db := openTestUnifiedDB(t, filepath.Join(t.TempDir(), "failed-batch.sqlite3"))
	r, err := NewUnifiedRecorder(db)
	if err != nil { t.Fatal(err) }
	event := sampleUnifiedEvent(1)
	event.Direction = "INVALID"
	if got := r.Enqueue(event); got != EnqueueAccepted { t.Fatalf("enqueue = %s", got) }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.Close(ctx); err == nil { t.Fatal("permanent batch failure was not returned") }
	if got := r.Enqueue(sampleUnifiedEvent(2)); got != EnqueueClosed { t.Fatalf("enqueue after failure = %s", got) }
	stats := r.Stats()
	if stats.Accepted != 1 || stats.Committed != 0 || stats.Uncommitted != 1 || stats.FailedBatch != 1 {
		t.Fatalf("unexpected failed batch stats: %+v", stats)
	}
	failed := r.FailedEvents()
	if len(failed) != 1 || failed[0].Direction != "INVALID" { t.Fatalf("failed batch content lost: %+v", failed) }
}
