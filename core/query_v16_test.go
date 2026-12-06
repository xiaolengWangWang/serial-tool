package core

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestQueryEventsCursorUsesHotMetadataAndVolumeBoundCursor(t *testing.T) {
	db:=openTestUnifiedDB(t,filepath.Join(t.TempDir(),"cursor.sqlite3"))
	batch:=make([]UnifiedEvent,3)
	for i:=range batch {batch[i]=sampleUnifiedEvent(i);batch[i].Summary="Modbus response timeout";batch[i].Status="ERROR";batch[i].CreatedAt=time.Now().UTC().UnixMilli()+int64(i);batch[i].Payload=[]byte{byte(i),0xff}}
	if err:=db.InsertEventsBatch(context.Background(),batch);err!=nil{t.Fatal(err)}
	first,next,err:=db.QueryEventsCursor(context.Background(),EventFilter{Limit:1,ErrorsOnly:true})
	if err!=nil{t.Fatal(err)}
	if len(first)!=1||next==nil||first[0].VolumeID!=db.VolumeID(){t.Fatalf("first page=%+v cursor=%+v",first,next)}
	if first[0].RTTUS!=nil{t.Fatal("unmeasured RTT should remain NULL")}
	second,_,err:=db.QueryEventsCursor(context.Background(),EventFilter{Limit:2,Cursor:next})
	if err!=nil{t.Fatal(err)}
	if len(second)!=2||second[0].ID>=first[0].ID{t.Fatalf("cursor page not descending: %+v",second)}
	_,_,err=db.QueryEventsCursor(context.Background(),EventFilter{Cursor:&EventCursor{VolumeID:"another-volume",EventID:first[0].ID}})
	if err==nil||!strings.Contains(err.Error(),"分卷"){t.Fatalf("cross-volume cursor error=%v",err)}
}

func TestGetEventPayloadRequiresMatchingVolume(t *testing.T) {
	db:=openTestUnifiedDB(t,filepath.Join(t.TempDir(),"payload.sqlite3"))
	event:=sampleUnifiedEvent(7);event.RequestID="payload-7"
	if err:=db.InsertEventsBatch(context.Background(),[]UnifiedEvent{event});err!=nil{t.Fatal(err)}
	var id int64
	if err:=db.WithRead(context.Background(),func(tx *sql.Tx)error{return tx.QueryRow("SELECT id FROM events WHERE request_id='payload-7'").Scan(&id)});err!=nil{t.Fatal(err)}
	if _,err:=db.GetEventPayload(context.Background(),"wrong-volume",id);err==nil{t.Fatal("cross-volume payload lookup accepted")}
	got,err:=db.GetEventPayload(context.Background(),db.VolumeID(),id)
	if err!=nil{t.Fatal(err)}
	if len(got)!=2||got[0]!=7||got[1]!=3{t.Fatalf("payload=% X",got)}
}

func TestSearchEventsFTSIsBoundedAndSessionScoped(t *testing.T) {
	db:=openTestUnifiedDB(t,filepath.Join(t.TempDir(),"fts-search.sqlite3"))
	a:=sampleUnifiedEvent(1);a.SessionUID="fts-a";a.Summary="Modbus response timeout on register read"
	b:=sampleUnifiedEvent(2);b.SessionUID="fts-b";b.Summary="Modbus response timeout on register write"
	c:=sampleUnifiedEvent(3);c.SessionUID="fts-b";c.Summary="Serial port disconnected"
	if err:=db.InsertEventsBatch(context.Background(),[]UnifiedEvent{a,b,c});err!=nil{t.Fatal(err)}
	got,err:=db.SearchEventsFTS(context.Background(),"\"Modbus response timeout\"","fts-b",1)
	if err!=nil{t.Fatal(err)}
	if len(got)!=1||got[0].SessionUID!="fts-b"{t.Fatalf("FTS result=%+v",got)}
	if _,err:=db.SearchEventsFTS(context.Background(),"","",10);err==nil{t.Fatal("empty FTS query accepted")}
}

func TestQueryEventsCursorFiltersTimeAndDirection(t *testing.T) {
	db:=openTestUnifiedDB(t,filepath.Join(t.TempDir(),"filter.sqlite3"))
	base:=time.Now().UTC().UnixMilli()
	a:=sampleUnifiedEvent(1);a.CreatedAt=base;a.Direction="TX"
	b:=sampleUnifiedEvent(2);b.CreatedAt=base+10;b.Direction="RX"
	c:=sampleUnifiedEvent(3);c.CreatedAt=base+20;c.Direction="RX"
	if err:=db.InsertEventsBatch(context.Background(),[]UnifiedEvent{a,b,c});err!=nil{t.Fatal(err)}
	got,_,err:=db.QueryEventsCursor(context.Background(),EventFilter{Direction:"RX",FromMS:base+10,ToMS:base+20,Limit:10})
	if err!=nil{t.Fatal(err)}
	if len(got)!=2||got[0].CreatedAt!=base+20{t.Fatalf("filtered events=%+v",got)}
}

func TestQueryEventsErrorsOnlyExcludesInformationalEvents(t *testing.T) {
	db:=openTestUnifiedDB(t,filepath.Join(t.TempDir(),"errors-only.sqlite3"))
	info:=sampleUnifiedEvent(1);info.EventUID="info-event";info.Direction="SYS";info.EventType="DISCONNECT";info.Status="INFO";info.Summary="peer closed connection"
	ok:=sampleUnifiedEvent(2);ok.EventUID="success-event";ok.Status="SUCCESS"
	failed:=sampleUnifiedEvent(3);failed.EventUID="failed-event";failed.Status="ERROR"
	if err:=db.InsertEventsBatch(context.Background(),[]UnifiedEvent{info,ok,failed});err!=nil{t.Fatal(err)}
	got,_,err:=db.QueryEventsCursor(context.Background(),EventFilter{ErrorsOnly:true,Limit:10})
	if err!=nil{t.Fatal(err)}
	if len(got)!=1||got[0].EventUID!="failed-event"{t.Fatalf("ErrorsOnly returned %+v",got)}
}
