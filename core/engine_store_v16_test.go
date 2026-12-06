package core

import (
	"bytes"
	"fmt"
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"serial-tool/core/recorder"
)



func waitEngineStoreRecorderIdle(t *testing.T, store *EngineStore) {
	waitEngineStoreRecorderIdleWithin(t, store, 10*time.Second)
}

func waitEngineStoreRecorderIdleWithin(t *testing.T, store *EngineStore, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		stats := store.RecorderStats()
		if stats.Uncommitted == 0 && stats.QueueDepth == 0 {
			return
		}
		if stats.FailedBatch > 0 || stats.OutcomeUnknown > 0 {
			t.Fatalf("Recorder failed: %+v", stats)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("Recorder did not become idle within %s: %+v", timeout, store.RecorderStats())
}

func waitVolumeSequence(t *testing.T, store *EngineStore, sequence int64) {
	waitVolumeSequenceWithin(t, store, sequence, 15*time.Second)
}

func waitVolumeSequenceWithin(t *testing.T, store *EngineStore, sequence int64, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if store.VolumeSequence() >= sequence {
			return
		}
		if err := store.LastRotationError(); err != nil {
			t.Fatalf("volume rotation failed: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("volume sequence did not reach %d within %s; current=%d last_error=%v",
		sequence, timeout, store.VolumeSequence(), store.LastRotationError())
}

func waitEngineRecorderIdle(t *testing.T, engine *Engine) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		stats := engine.store.RecorderStats()
		if stats.Uncommitted == 0 && stats.QueueDepth == 0 { return }
		if stats.FailedBatch > 0 || stats.OutcomeUnknown > 0 {
			t.Fatalf("Recorder entered failed state: %+v", stats)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("Recorder did not become idle: %+v", engine.store.RecorderStats())
}

func openEngineStoreForTest(t *testing.T) *EngineStore {
	t.Helper()
	store, err := OpenEngineStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() {
		if err := store.Close(); err != nil { t.Errorf("close EngineStore: %v", err) }
	})
	return store
}

func TestEngineStoreWritesUnifiedEventsAndSessionStats(t *testing.T) {
	store := openEngineStoreForTest(t)
	store.SetCaptureKey("tcp-session-uid")
	if err := store.StartSession(string(ModeTCPClient), "127.0.0.1:502", "protocol=TCP,role=客户端"); err != nil { t.Fatal(err) }
	at := time.UnixMilli(1796472000100)
	if err := store.Record(Packet{
		ID: "packet-tx-1", SessionKey: "tcp-session-uid", Timestamp: at,
		Direction: "TX", Transport: "TCP", ConnectionID: "tcp-conn-1",
		Endpoint: "127.0.0.1:502", Source: "发送", Leg: "network", Data: []byte{1,3,0,0,0,2},
	}); err != nil { t.Fatal(err) }
	if err := store.Record(Packet{
		ID: "packet-rx-1", SessionKey: "tcp-session-uid", Timestamp: at.Add(time.Millisecond),
		Direction: "RX", Transport: "TCP", ConnectionID: "tcp-conn-1",
		Endpoint: "127.0.0.1:502", Source: "TCP 127.0.0.1:502", Leg: "network", Data: []byte{1,3,4,0,1,0,2},
	}); err != nil { t.Fatal(err) }
	if err := store.Record(Packet{
		ID: "packet-disconnect-1", SessionKey: "tcp-session-uid", Timestamp: at.Add(2*time.Millisecond),
		Direction: "EVENT", Source: "断开", Data: []byte("对端正常关闭"),
	}); err != nil { t.Fatal(err) }
	store.EndSession()
	path := store.Path()
	if err := store.Close(); err != nil { t.Fatal(err) }

	db, err := sql.Open("sqlite", path)
	if err != nil { t.Fatal(err) }
	defer db.Close()
	var total, txCount, rxCount, errors int
	var protocol, state string
	if err := db.QueryRow(`SELECT event_count, tx_count, rx_count, error_count, protocol, state
		FROM sessions WHERE session_uid='tcp-session-uid'`).Scan(&total,&txCount,&rxCount,&errors,&protocol,&state); err != nil { t.Fatal(err) }
	if total != 4 || txCount != 1 || rxCount != 1 || errors != 0 || protocol != "tcp" || state != "CLOSED" {
		t.Fatalf("session stats events=%d tx=%d rx=%d errors=%d protocol=%s state=%s", total,txCount,rxCount,errors,protocol,state)
	}
	rows, err := db.Query(`SELECT e.direction,e.event_type,e.status,e.payload_len,p.raw_bytes
		FROM events e JOIN sessions s ON s.id=e.session_id
		JOIN event_payloads p ON p.event_id=e.id
		WHERE s.session_uid='tcp-session-uid' ORDER BY e.id`)
	if err != nil { t.Fatal(err) }
	defer rows.Close()
	type gotEvent struct { direction,eventType,status string; size int; payload []byte }
	var got []gotEvent
	for rows.Next() {
		var e gotEvent
		if err := rows.Scan(&e.direction,&e.eventType,&e.status,&e.size,&e.payload); err != nil { t.Fatal(err) }
		got = append(got,e)
	}
	if err := rows.Err(); err != nil { t.Fatal(err) }
	want := []gotEvent{
		{direction:"SYS",eventType:"CONNECT",status:"INFO",size:0,payload:[]byte{}},
		{direction:"TX",eventType:"FRAME",status:"SUCCESS",size:6,payload:[]byte{1,3,0,0,0,2}},
		{direction:"RX",eventType:"FRAME",status:"SUCCESS",size:7,payload:[]byte{1,3,4,0,1,0,2}},
		{direction:"SYS",eventType:"DISCONNECT",status:"INFO",size:18,payload:[]byte("对端正常关闭")},
	}
	if len(got) != len(want) { t.Fatalf("event count = %d, want %d: %+v",len(got),len(want),got) }
	for i := range want {
		if got[i].direction != want[i].direction || got[i].eventType != want[i].eventType ||
			got[i].status != want[i].status || got[i].size != want[i].size || string(got[i].payload) != string(want[i].payload) {
			t.Fatalf("event %d = %+v, want %+v",i,got[i],want[i])
		}
	}
}

func TestEngineStoreMapsHTTPRequestAndResponse(t *testing.T) {
	store := openEngineStoreForTest(t)
	store.SetCaptureKey("http-session-uid")
	if err := store.StartSession(string(ModeHTTPClient), "https://example.invalid/api", ""); err != nil { t.Fatal(err) }
	at := time.Now().UTC()
	for _, packet := range []Packet{
		{ID:"http-request",SessionKey:"http-session-uid",Timestamp:at,Direction:"TX",Source:"发送",Data:[]byte("GET /api")},
		{ID:"http-response",SessionKey:"http-session-uid",Timestamp:at.Add(time.Millisecond),Direction:"RX",Source:"HTTP https://example.invalid/api",Data:[]byte("200 OK")},
	} {
		if err := store.Record(packet); err != nil { t.Fatal(err) }
	}
	store.EndSession()
	path := store.Path()
	if err := store.Close(); err != nil { t.Fatal(err) }
	db, err := sql.Open("sqlite",path); if err != nil { t.Fatal(err) }; defer db.Close()
	rows, err := db.Query(`SELECT e.direction,e.event_type FROM events e JOIN sessions s ON s.id=e.session_id WHERE s.session_uid='http-session-uid' ORDER BY e.id`)
	if err != nil { t.Fatal(err) }; defer rows.Close()
	var pairs []string
	for rows.Next() { var d,typ string; if err:=rows.Scan(&d,&typ);err!=nil{t.Fatal(err)}; pairs=append(pairs,d+":"+typ) }
	if len(pairs)!=3 || pairs[0]!="SYS:CONNECT" || pairs[1]!="TX:HTTP_REQUEST" || pairs[2]!="RX:HTTP_RESPONSE" {
		t.Fatalf("HTTP event mapping = %v",pairs)
	}
}

func TestEngineStoreVirtualSerialBackgroundSession(t *testing.T) {
	store := openEngineStoreForTest(t)
	handle, err := store.NewSession("虚拟串口","127.0.0.1:9000","")
	if err != nil { t.Fatal(err) }
	if err := store.ReceivedForSession(handle,"虚拟串口 #1 发送",[]byte{0x01,0x02}); err != nil { t.Fatal(err) }
	if err := store.ReceivedForSession(handle,"虚拟串口 #1 接收",[]byte{0x03,0x04}); err != nil { t.Fatal(err) }
	store.EndSessionID(handle)
	path := store.Path()
	if err := store.Close(); err != nil { t.Fatal(err) }
	db, err := sql.Open("sqlite",path); if err != nil { t.Fatal(err) }; defer db.Close()
	var protocol, state string
	var txCount, rxCount int
	if err := db.QueryRow(`SELECT protocol,state,tx_count,rx_count FROM sessions WHERE target='127.0.0.1:9000'`).Scan(&protocol,&state,&txCount,&rxCount); err != nil { t.Fatal(err) }
	if protocol!="tcp" || state!="CLOSED" || txCount!=1 || rxCount!=1 {
		t.Fatalf("virtual serial session protocol=%s state=%s tx=%d rx=%d",protocol,state,txCount,rxCount)
	}
}

func TestEngineUsesV2DatabaseAndLeavesLegacyCaptureDatabaseUntouched(t *testing.T) {
	dir := t.TempDir()
	legacyPath := filepath.Join(dir,"serial-data-20261206-001.sqlite3")
	legacy, err := sql.Open("sqlite",legacyPath)
	if err != nil { t.Fatal(err) }
	if _,err:=legacy.Exec(`
		CREATE TABLE sessions(id INTEGER PRIMARY KEY, started_at TEXT, ended_at TEXT, mode TEXT, endpoint TEXT, parameters TEXT);
		CREATE TABLE received_data(id INTEGER PRIMARY KEY, session_id INTEGER, received_at TEXT, source TEXT, size_bytes INTEGER, raw_data BLOB);
		INSERT INTO sessions VALUES(1,'2026-12-06T00:00:00Z',NULL,'串口','COM9','baud=9600');
		INSERT INTO received_data VALUES(1,1,'2026-12-06T00:00:01Z','RX',2,x'0102');
	`);err!=nil{t.Fatal(err)}
	if err:=legacy.Close();err!=nil{t.Fatal(err)}
	before,err:=os.ReadFile(legacyPath);if err!=nil{t.Fatal(err)}

	engine,err:=New(dir,nil,nil)
	if err!=nil{t.Fatal(err)}
	engine.Close()
	newPath:=filepath.Join(dir,engineVolumeFilename)
	if _,err:=os.Stat(newPath);err!=nil{t.Fatalf("new v2 event volume was not created: %v",err)}
	after,err:=os.ReadFile(legacyPath);if err!=nil{t.Fatal(err)}
	if string(before)!=string(after){t.Fatal("legacy capture database was modified by the new Engine")}
	if _,err:=os.Stat(filepath.Join(dir,"commbox-settings-v2.json"));err==nil {
		// Settings file is created only when a setting is changed.
		t.Fatal("empty settings file should not be created during startup")
	}
}

func TestEngineStoreSettingsRejectsSymlinkAndOversizedFiles(t *testing.T) {
	t.Run("symlink", func(t *testing.T) {
		dir := t.TempDir()
		outside := filepath.Join(t.TempDir(), "outside.json")
		original := []byte("{\"outside\":\"must-not-be-read-or-modified\"}")
		if err := os.WriteFile(outside, original, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, engineSettingsName)); err != nil {
			t.Skipf("symlink creation is unavailable: %v", err)
		}
		if _, err := OpenEngineStore(dir); err == nil {
			t.Fatal("EngineStore accepted a settings symlink")
		}
		got, err := os.ReadFile(outside)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(original) {
			t.Fatal("external settings target was modified")
		}
	})
	t.Run("oversized", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, engineSettingsName)
		if err := os.WriteFile(path, make([]byte, (1<<20)+1), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenEngineStore(dir); err == nil {
			t.Fatal("EngineStore accepted a settings file above the 1 MiB limit")
		}
	})
}

func TestEngineStoreSettingsTempSymlinkCannotOverwriteExternalFile(t *testing.T) {
	store := openEngineStoreForTest(t)
	defer store.Close()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	original := []byte("keep external file intact")
	if err := os.WriteFile(outside, original, 0o600); err != nil {
		t.Fatal(err)
	}
	tempLink := store.settingsPath + ".tmp"
	if err := os.Symlink(outside, tempLink); err != nil {
		t.Skipf("symlink creation is unavailable: %v", err)
	}
	if err := store.SetSetting("theme", "soft"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("external temp symlink target was modified: %q", got)
	}
}

func TestEngineStoreSettingsUseSeparateVersionedJSON(t *testing.T) {
	store:=openEngineStoreForTest(t)
	if err:=store.SetSetting("deepseek.model","test-model");err!=nil{t.Fatal(err)}
	path:=filepath.Join(store.Dir(),engineSettingsName)
	if err:=store.Close();err!=nil{t.Fatal(err)}
	data,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
	if len(data)==0{t.Fatal("settings JSON is empty")}
	if _,err:=os.Stat(filepath.Join(filepath.Dir(path),"commbox-settings.sqlite3"));!os.IsNotExist(err){
		t.Fatal("new EngineStore must not open or create the legacy settings database")
	}
	reopened,err:=OpenEngineStore(filepath.Dir(path));if err!=nil{t.Fatal(err)}
	defer reopened.Close()
	if got:=reopened.GetSetting("deepseek.model");got!="test-model"{t.Fatalf("setting = %q",got)}
}

func TestEngineDoHTTPRequestPersistsRequestResponseAndRTT(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil { t.Error(err) }
		if string(body) != "request-payload" { t.Errorf("request body = %q", body) }
		w.Header().Set("Content-Type","text/plain")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("server-reply"))
	}))
	defer server.Close()

	engine, err := New(t.TempDir(), nil, nil)
	if err != nil { t.Fatal(err) }
	if err := engine.Connect(Config{Mode:ModeHTTPClient,Address:server.URL}); err != nil { t.Fatal(err) }
	result, err := engine.DoHTTPRequest(context.Background(), HTTPRequestSpec{
		Method:http.MethodPost, URL:server.URL+"/capture",
		Headers:http.Header{"X-Test":[]string{"sqlite-v16"}},
		Body:[]byte("request-payload"),
	})
	if err != nil { t.Fatal(err) }
	if result.StatusCode != http.StatusCreated || string(result.RawBody)!="server-reply" {
		t.Fatalf("HTTP response = %d %q",result.StatusCode,result.RawBody)
	}
	dir:=engine.DataDir()
	engine.Close()
	db,err:=sql.Open("sqlite",filepath.Join(dir,engineVolumeFilename));if err!=nil{t.Fatal(err)};defer db.Close()
	rows,err:=db.Query(`SELECT e.direction,e.event_type,e.request_id,e.rtt_us,p.raw_bytes
		FROM events e JOIN event_payloads p ON p.event_id=e.id
		WHERE e.event_type IN ('HTTP_REQUEST','HTTP_RESPONSE') ORDER BY e.id`)
	if err!=nil{t.Fatal(err)};defer rows.Close()
	var got []struct{direction,eventType,requestID string;rtt sql.NullInt64;payload []byte}
	for rows.Next(){var item struct{direction,eventType,requestID string;rtt sql.NullInt64;payload []byte};if err:=rows.Scan(&item.direction,&item.eventType,&item.requestID,&item.rtt,&item.payload);err!=nil{t.Fatal(err)};got=append(got,item)}
	if err:=rows.Err();err!=nil{t.Fatal(err)}
	if len(got)!=2{t.Fatalf("HTTP event count=%d, want 2",len(got))}
	if got[0].direction!="TX"||got[0].eventType!="HTTP_REQUEST"||got[0].requestID==""||!strings.Contains(string(got[0].payload),"request-payload"){
		t.Fatalf("HTTP request event = %+v",got[0])
	}
	if got[1].direction!="RX"||got[1].eventType!="HTTP_RESPONSE"||got[1].requestID!=got[0].requestID||!strings.Contains(string(got[1].payload),"server-reply")||!got[1].rtt.Valid||got[1].rtt.Int64<0{
		t.Fatalf("HTTP response event = %+v",got[1])
	}
}

func TestEngineStoreAutoRotatesAndPreservesCrossVolumeSession(t *testing.T) {
	dir:=t.TempDir()
	store,err:=OpenEngineStore(dir);if err!=nil{t.Fatal(err)}
	store.SetVolumeLimit(1<<20)
	store.SetCaptureKey("rotate-session-uid")
	if err:=store.StartSession(string(ModeTCPClient),"127.0.0.1:502","protocol=TCP");err!=nil{t.Fatal(err)}
	oldPath:=store.Path()
	large:=make([]byte,2<<20)
	if err:=store.Record(Packet{
		ID:"rotate-large-tx",SessionKey:"rotate-session-uid",Timestamp:time.Now().UTC(),
		Direction:"TX",Transport:"TCP",Endpoint:"127.0.0.1:502",Source:"发送",Data:large,
	});err!=nil{t.Fatal(err)}
	waitEngineStoreRecorderIdle(t,store)
	waitVolumeSequence(t,store,2)
	newPath:=store.Path()
	if newPath==oldPath{t.Fatal("volume path did not change after rotation")}
	if store.StoreUID()==""||store.VolumeID()==""{t.Fatal("new volume identity is empty")}
	if err:=store.Record(Packet{
		ID:"rotate-after-rx",SessionKey:"rotate-session-uid",Timestamp:time.Now().UTC(),
		Direction:"RX",Transport:"TCP",Endpoint:"127.0.0.1:502",Source:"接收",Data:[]byte{9,8,7},
	});err!=nil{t.Fatal(err)}
	waitEngineStoreRecorderIdle(t,store)
	sessions,err:=store.RecentSessions(10);if err!=nil{t.Fatal(err)}
	if len(sessions)!=1{t.Fatalf("recent sessions after rotation=%d, want 1",len(sessions))}
	store.EndSession()
	waitEngineStoreRecorderIdle(t,store)
	if err:=store.Close();err!=nil{t.Fatal(err)}

	oldDB,err:=sql.Open("sqlite",oldPath);if err!=nil{t.Fatal(err)};defer oldDB.Close()
	newDB,err:=sql.Open("sqlite",newPath);if err!=nil{t.Fatal(err)};defer newDB.Close()
	var oldState,newState,oldVolumeID,newPreviousID,oldStoreUID,newStoreUID string
	var oldSeq,newSeq int64
	if err:=oldDB.QueryRow("SELECT state,volume_id,store_uid,sequence_no FROM volume_meta WHERE singleton=1").Scan(&oldState,&oldVolumeID,&oldStoreUID,&oldSeq);err!=nil{t.Fatal(err)}
	if err:=newDB.QueryRow("SELECT state,previous_volume_id,store_uid,sequence_no FROM volume_meta WHERE singleton=1").Scan(&newState,&newPreviousID,&newStoreUID,&newSeq);err!=nil{t.Fatal(err)}
	if oldState!="SEALED"||newState!="ACTIVE"||oldSeq!=1||newSeq!=2||newPreviousID!=oldVolumeID||newStoreUID!=oldStoreUID{
		t.Fatalf("volume chain old=%s/%d/%s new=%s/%d prev=%s store=%s",oldState,oldSeq,oldVolumeID,newState,newSeq,newPreviousID,newStoreUID)
	}
	var oldLarge,newRX int
	if err:=oldDB.QueryRow("SELECT COUNT(*) FROM events WHERE event_uid='rotate-large-tx'").Scan(&oldLarge);err!=nil{t.Fatal(err)}
	if err:=newDB.QueryRow("SELECT COUNT(*) FROM events WHERE event_uid='rotate-after-rx'").Scan(&newRX);err!=nil{t.Fatal(err)}
	if oldLarge!=1||newRX!=1{t.Fatalf("events across volumes old=%d new=%d",oldLarge,newRX)}
	var state string
	var rxCount int
	if err:=newDB.QueryRow("SELECT state,rx_count FROM sessions WHERE session_uid='rotate-session-uid'").Scan(&state,&rxCount);err!=nil{t.Fatal(err)}
	if state!="CLOSED"||rxCount!=1{t.Fatalf("restored session state=%s rx_count=%d",state,rxCount)}
	archive:=filepath.Join(dir,"archives",filepath.Base(oldPath)+".gz")
	if _,err:=os.Stat(archive);err!=nil{t.Fatalf("sealed volume archive missing: %v",err)}
	if _,err:=os.Stat(archive+".manifest.json");err!=nil{t.Fatalf("archive manifest missing: %v",err)}
}

func TestEngineStoreRestartMarksOpenSessionInterrupted(t *testing.T) {
	dir:=t.TempDir()
	store,err:=OpenEngineStore(dir);if err!=nil{t.Fatal(err)}
	store.SetCaptureKey("crashed-session-uid")
	if err:=store.StartSession(string(ModeTCPClient),"127.0.0.1:503","protocol=TCP");err!=nil{t.Fatal(err)}
	if err:=store.Record(Packet{ID:"before-crash",SessionKey:"crashed-session-uid",Direction:"TX",Transport:"TCP",Data:[]byte{1}});err!=nil{t.Fatal(err)}
	waitEngineStoreRecorderIdle(t,store)
	path:=store.Path()
	if err:=store.Close();err!=nil{t.Fatal(err)}

	reopened,err:=OpenEngineStore(dir);if err!=nil{t.Fatal(err)}
	defer reopened.Close()
	if reopened.Path()!=path{t.Fatalf("reopened active volume path changed: %s != %s",reopened.Path(),path)}
	var state string
	var endedAt sql.NullInt64
	if err:=reopened.db.WithRead(context.Background(),func(tx *sql.Tx)error{
		return tx.QueryRow("SELECT state,ended_at FROM sessions WHERE session_uid='crashed-session-uid'").Scan(&state,&endedAt)
	});err!=nil{t.Fatal(err)}
	if state!="INTERRUPTED"||!endedAt.Valid{t.Fatalf("crashed session state=%s ended_at=%+v",state,endedAt)}
}

func TestOpenEngineStoreCreatesNextVolumeAfterSealedVolume(t *testing.T) {
	dir:=t.TempDir()
	path:=unifiedVolumePath(dir,1)
	db,err:=OpenUnifiedDBWithIdentity(context.Background(),path,recorder.VolumeIdentity{
		StoreUID:"store-001",VolumeID:"volume-001",Sequence:1,
	});if err!=nil{t.Fatal(err)}
	if err:=db.EnsureSession(context.Background(),UnifiedSession{
		UID:"session-before-restart",Protocol:"tcp",Transport:"TCP",Target:"127.0.0.1:504",
		ConfigJSON:`{"mode":"TCP 客户端","parameters":"protocol=TCP"}`,StartedAt:1796472000000,
	});err!=nil{t.Fatal(err)}
	if err:=db.Seal(context.Background(),1796473000000);err!=nil{t.Fatal(err)}
	if err:=db.Close();err!=nil{t.Fatal(err)}

	store,err:=OpenEngineStore(dir);if err!=nil{t.Fatal(err)}
	defer store.Close()
	if store.VolumeSequence()!=2||store.StoreUID()!="store-001"{t.Fatalf("new volume sequence=%d store_uid=%s",store.VolumeSequence(),store.StoreUID())}
	var state string
	if err:=store.db.WithRead(context.Background(),func(tx *sql.Tx)error{
		return tx.QueryRow("SELECT state FROM sessions WHERE session_uid='session-before-restart'").Scan(&state)
	});err!=nil{t.Fatal(err)}
	if state!="INTERRUPTED"{t.Fatalf("restored session state=%s, want INTERRUPTED",state)}
}


func TestEngineStoreAutoRotatesAtProduction50MiBThreshold(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if store.volumeLimit != 50<<20 {
		t.Fatalf("default volume limit = %d bytes, want 50 MiB", store.volumeLimit)
	}
	store.SetCaptureKey("production-threshold-session")
	if err := store.StartSession(string(ModeTCPClient), "127.0.0.1:5502", "protocol=TCP"); err != nil {
		t.Fatal(err)
	}
	oldPath := store.Path()

	// Use a deterministic payload slightly larger than the production limit.
	// The database stores the uncompressed BLOB, so this exercises the actual
	// SQLite/WAL family-size threshold rather than a test-only small limit.
	payload := make([]byte, 52<<20)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	if err := store.Record(Packet{
		ID: "production-threshold-tx", SessionKey: "production-threshold-session",
		Timestamp: time.Now().UTC(), Direction: "TX", Transport: "TCP",
		Endpoint: "127.0.0.1:5502", Source: "发送", Data: payload,
	}); err != nil {
		t.Fatal(err)
	}
	waitEngineStoreRecorderIdle(t, store)
	waitVolumeSequence(t, store, 2)
	newPath := store.Path()
	if newPath == oldPath {
		t.Fatal("production 50 MiB threshold did not rotate the active volume")
	}

	if err := store.Record(Packet{
		ID: "production-threshold-rx", SessionKey: "production-threshold-session",
		Timestamp: time.Now().UTC(), Direction: "RX", Transport: "TCP",
		Endpoint: "127.0.0.1:5502", Source: "接收", Data: []byte{0x01, 0x03, 0x02, 0x00, 0x2A},
	}); err != nil {
		t.Fatal(err)
	}
	waitEngineStoreRecorderIdle(t, store)
	store.EndSession()
	waitEngineStoreRecorderIdle(t, store)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	oldDB, err := sql.Open("sqlite", oldPath)
	if err != nil {
		t.Fatal(err)
	}
	defer oldDB.Close()
	newDB, err := sql.Open("sqlite", newPath)
	if err != nil {
		t.Fatal(err)
	}
	defer newDB.Close()

	var oldState, oldVolumeID string
	var oldSequence, oldTXCount int
	if err := oldDB.QueryRow(`SELECT m.state, m.volume_id, m.sequence_no, s.tx_count
		FROM volume_meta m CROSS JOIN sessions s
		WHERE m.singleton=1 AND s.session_uid='production-threshold-session'`).Scan(&oldState, &oldVolumeID, &oldSequence, &oldTXCount); err != nil {
		t.Fatal(err)
	}
	var payloadLength, storedLength int
	var firstBytes, lastBytes []byte
	if err := oldDB.QueryRow(`SELECT e.payload_len, length(p.raw_bytes), substr(p.raw_bytes, 1, 4), substr(p.raw_bytes, -4)
		FROM events e JOIN event_payloads p ON p.event_id=e.id
		WHERE e.event_uid='production-threshold-tx'`).Scan(&payloadLength, &storedLength, &firstBytes, &lastBytes); err != nil {
		t.Fatal(err)
	}
	if oldState != "SEALED" || oldSequence != 1 || oldTXCount != 1 {
		t.Fatalf("old volume state=%s sequence=%d tx_count=%d, want SEALED/1/1", oldState, oldSequence, oldTXCount)
	}
	if payloadLength != len(payload) || storedLength != len(payload) ||
		!bytes.Equal(firstBytes, payload[:4]) || !bytes.Equal(lastBytes, payload[len(payload)-4:]) {
		t.Fatalf("50 MiB+ payload was not preserved: payload_len=%d stored_len=%d first=%x last=%x", payloadLength, storedLength, firstBytes, lastBytes)
	}

	var newState, previousVolumeID string
	var newSequence, txCount, rxCount int
	if err := newDB.QueryRow(`SELECT m.state, m.previous_volume_id, m.sequence_no, s.tx_count, s.rx_count
		FROM volume_meta m CROSS JOIN sessions s
		WHERE m.singleton=1 AND s.session_uid='production-threshold-session'`).Scan(&newState, &previousVolumeID, &newSequence, &txCount, &rxCount); err != nil {
		t.Fatal(err)
	}
	// Session identity and lifecycle continue across volumes, while event counters
	// remain local to each volume by design.
	if newState != "ACTIVE" || newSequence != 2 || previousVolumeID != oldVolumeID || txCount != 0 || rxCount != 1 {
		t.Fatalf("new volume/session state=%s sequence=%d previous=%s tx=%d rx=%d", newState, newSequence, previousVolumeID, txCount, rxCount)
	}
	archive := filepath.Join(dir, "archives", filepath.Base(oldPath)+".gz")
	if _, err := os.Stat(archive); err != nil {
		t.Fatalf("50 MiB volume archive missing: %v", err)
	}
	if _, err := os.Stat(archive + ".manifest.json"); err != nil {
		t.Fatalf("50 MiB volume archive manifest missing: %v", err)
	}
}


func TestWriteFailedBatchSidecarRefusesToOverwriteExistingFile(t *testing.T) {
	dir := t.TempDir()
	db := openTestUnifiedDB(t, filepath.Join(dir, "sidecar-source.sqlite3"))
	const createdAt int64 = 1796472000123
	path := filepath.Join(dir, "commbox-failed-batch-1796472000123.json")
	const original = "preserve-existing-sidecar"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := writeFailedBatchSidecarAt(dir, db, []UnifiedEvent{sampleUnifiedEvent(9001)}, createdAt); err == nil {
		t.Fatal("sidecar writer overwrote an existing failed-batch record")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Fatalf("existing sidecar changed: got %q, want %q", got, original)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temporary sidecar was not cleaned up: %v", err)
	}
}


func TestEngineStoreCloseCanRetryAfterRecorderTimeout(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	release := make(chan struct{})
	released := false
	releaseWriter := func() {
		if !released {
			close(release)
			released = true
		}
	}
	t.Cleanup(func() {
		releaseWriter()
		if !closed {
			_ = store.Close()
		}
	})

	if err := store.recorder.Close(context.Background()); err != nil {
		t.Fatalf("close initial idle Recorder: %v", err)
	}
	writeStarted := make(chan struct{}, 1)
	store.recorder = newUnifiedRecorder(func(ctx context.Context, batch []UnifiedEvent) error {
		select {
		case writeStarted <- struct{}{}:
		default:
		}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})

	store.SetCaptureKey("retry-close-session")
	if err := store.StartSession(string(ModeTCPClient), "127.0.0.1:5511", "protocol=TCP"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-writeStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("Recorder did not start the injected blocked write")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	closeErr := store.closeWithContext(ctx)
	cancel()
	if closeErr == nil || !strings.Contains(closeErr.Error(), "超时") {
		t.Fatalf("first close error = %v, want a timeout", closeErr)
	}
	if store.closeComplete {
		t.Fatal("timed-out close marked the EngineStore complete")
	}
	if _, err := os.Stat(store.lease.Name()); err != nil {
		t.Fatalf("Lease was released after a timed-out Recorder drain: %v", err)
	}
	if err := store.db.WithRead(context.Background(), func(tx *sql.Tx) error {
		var state string
		return tx.QueryRow("SELECT state FROM volume_meta WHERE singleton=1").Scan(&state)
	}); err != nil {
		t.Fatalf("database was closed after a timed-out Recorder drain: %v", err)
	}

	releaseWriter()
	select {
	case <-store.recorder.done:
	case <-time.After(3 * time.Second):
		t.Fatal("Recorder did not finish after the blocked write was released")
	}
	if err := store.closeWithContext(context.Background()); err != nil {
		t.Fatalf("second close did not complete: %v", err)
	}
	closed = true
	if !store.closeComplete {
		t.Fatal("successful retry did not mark the EngineStore closed")
	}
	if _, err := os.Stat(store.lease.Name()); !os.IsNotExist(err) {
		t.Fatalf("Lease remains after successful retry: %v", err)
	}
}

func TestWriteFailedBatchSidecarEnforcesByteLimitAndCleansTemp(t *testing.T) {
	dir := t.TempDir()
	db := openTestUnifiedDB(t, filepath.Join(dir, "sidecar-limit-source.sqlite3"))
	defer db.Close()

	const createdAt int64 = 1796472000123
	events := []UnifiedEvent{failedBatchRecoveryTestEvent("sidecar-limit-event", "TX", createdAt)}
	name := "commbox-failed-batch-1796472000123.json"
	path := filepath.Join(dir, name)
	tempPath := path + ".tmp"

	if _, err := writeFailedBatchSidecarAtLimit(dir, db, events, createdAt, 1); err == nil {
		t.Fatal("sidecar writer accepted an event beyond the injected one-byte limit")
	}
	for _, candidate := range []string{path, tempPath} {
		if _, err := os.Stat(candidate); !os.IsNotExist(err) {
			t.Fatalf("over-limit write left a published or temporary file %s: %v", candidate, err)
		}
	}

	if _, err := writeFailedBatchSidecarAtLimit(dir, db, events, createdAt, 1<<20); err != nil {
		t.Fatalf("write sidecar to determine exact encoded size: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	actualSize := info.Size()
	estimatedEventSize, err := estimateFailedBatchEventJSONBytes(events[0], 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	// The writer deliberately uses a conservative per-event allocation bound.
	// The smallest accepted limit is therefore max(actual encoded size, estimate).
	boundaryLimit := max(actualSize, estimatedEventSize)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := writeFailedBatchSidecarAtLimit(dir, db, events, createdAt, boundaryLimit); err != nil {
		t.Fatalf("sidecar at its effective minimum byte limit was rejected: %v", err)
	}
	info, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > boundaryLimit {
		t.Fatalf("sidecar size = %d, exceeds accepted limit %d", info.Size(), boundaryLimit)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := writeFailedBatchSidecarAtLimit(dir, db, events, createdAt, boundaryLimit-1); err == nil {
		t.Fatal("sidecar writer accepted a limit below its effective minimum")
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("below-limit write left a temporary file: %v", err)
	}
}


// TestEngineStoreLongRunningMultiVolumeQueryContinuity exercises repeated real
// rotations and verifies that the database analyzer can query every volume as
// one chronological event stream without losing session identity or payloads.
func TestEngineStoreLongRunningMultiVolumeQueryContinuity(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.SetVolumeLimit(512 << 10)
	store.SetCaptureKey("multi-volume-continuity-session")
	if err := store.StartSession(string(ModeTCPClient), "127.0.0.1:5504", "protocol=TCP"); err != nil {
		t.Fatal(err)
	}

	base := time.Now().UTC().Add(2 * time.Second).Truncate(time.Millisecond)
	const rotations = 12
	payload := make([]byte, 600<<10)
	for i := range payload {
		payload[i] = byte((i*31 + 17) % 251)
	}

	for i := 0; i < rotations; i++ {
		direction := "TX"
		source := "发送"
		if i%2 == 1 {
			direction = "RX"
			source = "接收"
		}
		if err := store.Record(Packet{
			ID: fmt.Sprintf("multi-volume-event-%02d", i),
			SessionKey: "multi-volume-continuity-session",
			Timestamp: base.Add(time.Duration(i) * time.Second),
			Direction: direction,
			Transport: "TCP",
			Endpoint: "127.0.0.1:5504",
			Source: source,
			Data: payload,
		}); err != nil {
			t.Fatalf("record event %d: %v", i, err)
		}
		waitEngineStoreRecorderIdle(t, store)
		waitVolumeSequence(t, store, int64(i+2))
	}

	// Add one event to the final active volume so the query spans all 13 volumes.
	if err := store.Record(Packet{
		ID: "multi-volume-event-final",
		SessionKey: "multi-volume-continuity-session",
		Timestamp: base.Add(rotations * time.Second),
		Direction: "RX",
		Transport: "TCP",
		Endpoint: "127.0.0.1:5504",
		Source: "接收",
		Data: []byte{0x01, 0x03, 0x02, 0x00, 0x2A},
	}); err != nil {
		t.Fatal(err)
	}
	waitEngineStoreRecorderIdle(t, store)
	store.EndSession()
	waitEngineStoreRecorderIdle(t, store)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	names, err := ListAnalysisDatabases(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != rotations+1 {
		t.Fatalf("volume count = %d, want %d: %v", len(names), rotations+1, names)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	paths, err := listUnifiedVolumeFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	chain := make([]unifiedVolumeFile, 0, len(paths))
	for i, path := range paths {
		volume, err := readUnifiedVolumeFile(ctx, path)
		if err != nil {
			t.Fatalf("read volume %d: %v", i+1, err)
		}
		chain = append(chain, volume)
		wantState := "SEALED"
		if i == rotations {
			wantState = "ACTIVE"
		}
		if volume.meta.Sequence != int64(i+1) || volume.meta.State != wantState {
			t.Fatalf("volume %d metadata sequence/state = %d/%s, want %d/%s",
				i+1, volume.meta.Sequence, volume.meta.State, i+1, wantState)
		}
		if len(volume.sessions) != 1 || volume.sessions[0].Session.UID != "multi-volume-continuity-session" {
			t.Fatalf("volume %d lost the stable session identity: %+v", i+1, volume.sessions)
		}

		db, err := openAnalysisDatabase(dir, filepath.Base(path))
		if err != nil {
			t.Fatalf("open volume %d for read-only verification: %v", i+1, err)
		}
		var eventCount int
		err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM events").Scan(&eventCount)
		closeErr := db.Close()
		if err != nil {
			t.Fatalf("count events in volume %d: %v", i+1, err)
		}
		if closeErr != nil {
			t.Fatalf("close volume %d: %v", i+1, closeErr)
		}
		wantEventCount := 1
		if i == 0 {
			// StartSession writes a CONNECT system event into the first volume.
			wantEventCount++
		}
		if eventCount != wantEventCount {
			t.Fatalf("volume %d event count = %d, want %d", i+1, eventCount, wantEventCount)
		}

		if i < rotations {
			archive := filepath.Join(dir, "archives", filepath.Base(path)+".gz")
			if _, err := os.Stat(archive); err != nil {
				t.Fatalf("sealed volume %d archive missing: %v", i+1, err)
			}
			if _, err := os.Stat(archive + ".manifest.json"); err != nil {
				t.Fatalf("sealed volume %d archive manifest missing: %v", i+1, err)
			}
		}
	}
	if err := validateUnifiedVolumeChain(chain); err != nil {
		t.Fatalf("13-volume chain validation failed: %v", err)
	}

	start := base.Add(-time.Second).Format(time.RFC3339Nano)
	end := base.Add((rotations + 1) * time.Second).Format(time.RFC3339Nano)
	report, err := AnalyzeDatabases(dir, names, start, end, "ALL", rotations+1)
	if err != nil {
		t.Fatalf("cross-volume continuous analysis failed: %v", err)
	}
	if !strings.Contains(report, "数据库分卷：13 个") ||
		!strings.Contains(report, "筛选总计：13 条") ||
		!strings.Contains(report, "Session UID：multi-volume-continuity-session") {
		t.Fatalf("cross-volume analysis summary is incomplete:\n%s", report)
	}

	var sourceVolumes []string
	for _, line := range strings.Split(report, "\n") {
		if strings.HasPrefix(line, "来源分卷：") {
			sourceVolumes = append(sourceVolumes, strings.TrimPrefix(line, "来源分卷："))
		}
	}
	// The time window starts after the session CONNECT event, so each of the
	// 13 payload events must map to exactly one volume in sequence.
	expectedSources := append([]string(nil), names...)
	if len(sourceVolumes) != len(expectedSources) {
		t.Fatalf("detail source volume count = %d, want %d; report:\n%s",
			len(sourceVolumes), len(expectedSources), report)
	}
	for i, source := range sourceVolumes {
		if source != expectedSources[i] {
			t.Fatalf("cross-volume chronology at event %d came from %s, want %s",
				i, source, expectedSources[i])
		}
	}
}


// TestEngineStoreRepeatedProduction50MiBRotations verifies that the real
// production threshold remains stable across multiple consecutive rotations,
// with archived source volumes still queryable as one chronological session.
func TestEngineStoreRepeatedProduction50MiBRotations(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	t.Cleanup(func() {
		if !closed {
			_ = store.Close()
		}
	})
	store.SetCaptureKey("production-multivolume-session")
	if err := store.StartSession(string(ModeTCPClient), "127.0.0.1:5510", "protocol=TCP"); err != nil {
		t.Fatal(err)
	}

	base := time.Now().UTC().Add(2 * time.Second).Truncate(time.Millisecond)
	const rotations = 3
	payload := make([]byte, 52<<20)
	for i := range payload {
		payload[i] = byte((i*31 + 17) % 251)
	}

	for i := 0; i < rotations; i++ {
		if err := store.Record(Packet{
			ID:         fmt.Sprintf("production-multivolume-%02d", i),
			SessionKey: "production-multivolume-session",
			Timestamp:  base.Add(time.Duration(i) * time.Second),
			Direction:  []string{"TX", "RX"}[i%2],
			Transport:  "TCP",
			Endpoint:   "127.0.0.1:5510",
			Source:     []string{"发送", "接收"}[i%2],
			Data:       payload,
		}); err != nil {
			t.Fatalf("record production-sized event %d: %v", i, err)
		}
		waitEngineStoreRecorderIdleWithin(t, store, 2*time.Minute)
		waitVolumeSequenceWithin(t, store, int64(i+2), 2*time.Minute)
	}

	store.EndSession()
	waitEngineStoreRecorderIdleWithin(t, store, 2*time.Minute)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true

	names, err := ListAnalysisDatabases(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != rotations+1 {
		t.Fatalf("production-threshold volume count = %d, want %d: %v", len(names), rotations+1, names)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	paths, err := listUnifiedVolumeFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	chain := make([]unifiedVolumeFile, 0, len(paths))
	for i, path := range paths {
		volume, err := readUnifiedVolumeFile(ctx, path)
		if err != nil {
			t.Fatalf("read production volume %d: %v", i+1, err)
		}
		chain = append(chain, volume)
		wantState := "SEALED"
		if i == rotations {
			wantState = "ACTIVE"
		}
		if volume.meta.Sequence != int64(i+1) || volume.meta.State != wantState {
			t.Fatalf("volume %d sequence/state = %d/%s, want %d/%s",
				i+1, volume.meta.Sequence, volume.meta.State, i+1, wantState)
		}
		if len(volume.sessions) != 1 || volume.sessions[0].Session.UID != "production-multivolume-session" {
			t.Fatalf("volume %d lost session continuity: %+v", i+1, volume.sessions)
		}
		if i < rotations {
			archive := filepath.Join(dir, "archives", filepath.Base(path)+".gz")
			deadline := time.Now().Add(60 * time.Second)
			for {
				_, archiveErr := os.Stat(archive)
				_, manifestErr := os.Stat(archive + ".manifest.json")
				if archiveErr == nil && manifestErr == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("production volume %d archive/manifest missing: archive=%v manifest=%v", i+1, archiveErr, manifestErr)
				}
				time.Sleep(50 * time.Millisecond)
			}
		}
	}
	if err := validateUnifiedVolumeChain(chain); err != nil {
		t.Fatalf("production-threshold volume chain invalid: %v", err)
	}

	start := base.Add(-time.Second).Format(time.RFC3339Nano)
	end := base.Add(rotations * time.Second).Format(time.RFC3339Nano)
	report, err := AnalyzeDatabases(dir, names, start, end, "ALL", rotations)
	if err != nil {
		t.Fatalf("production-threshold cross-volume query failed: %v", err)
	}
	if !strings.Contains(report, "数据库分卷：4 个") ||
		!strings.Contains(report, "筛选总计：3 条") {
		t.Fatalf("production-threshold cross-volume report incomplete:\n%s", report)
	}
}
