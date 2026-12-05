package core

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func sampleUnifiedEvent(i int) UnifiedEvent {
	return UnifiedEvent{SessionUID:"session-queue-test",Protocol:"serial",Target:"COM3",StartedAt:time.Now().UTC().UnixMilli(),RequestID:fmt.Sprintf("req-%d",i),Direction:"RX",Status:"SUCCESS",CreatedAt:time.Now().UTC().UnixMilli(),Payload:[]byte{byte(i),0x03},Summary:"serial RX test"}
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
