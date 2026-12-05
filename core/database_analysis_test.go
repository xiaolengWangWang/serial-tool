package core

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const analysisStart = "2026-09-10T00:00:00Z"
const analysisEnd = "2026-09-10T00:00:02Z"

func analysisTestDB(t *testing.T, dir, name string) *UnifiedDB {
	t.Helper()
	if dir == "" { dir = t.TempDir() }
	if name == "" { name = "commbox-volume-000001-test.sqlite3" }
	return openTestUnifiedDB(t, filepath.Join(dir, name))
}

func analysisTime(t *testing.T, value string) int64 {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil { t.Fatal(err) }
	return parsed.UTC().UnixMilli()
}

func insertAnalysisEvent(t *testing.T, db *UnifiedDB, sessionUID, at, direction, transport, status string, raw []byte) {
	t.Helper()
	protocol := "serial"
	if strings.HasPrefix(strings.ToUpper(transport), "TCP") { protocol = "tcp" }
	if strings.HasPrefix(strings.ToUpper(transport), "UDP") { protocol = "udp" }
	eventType := "FRAME"
	if direction == "SYS" { eventType = "DISCONNECT" }
	if status == "TIMEOUT" { eventType = "TIMEOUT" }
	event := UnifiedEvent{
		SessionUID: sessionUID, Protocol: protocol, Transport: transport, Target: "COM3",
		ConfigJSON: "{}", StartedAt: analysisTime(t, analysisStart),
		Direction: direction, EventType: eventType, Status: status,
		CreatedAt: analysisTime(t, at), Endpoint: "COM3", Payload: raw,
		Summary: status + " " + direction + " test event",
	}
	if err := db.InsertEventsBatch(context.Background(), []UnifiedEvent{event}); err != nil { t.Fatal(err) }
}

func sealAnalysisDB(t *testing.T, db *UnifiedDB) {
	t.Helper()
	if err := db.Seal(context.Background(), time.Now().UTC().UnixMilli()); err != nil { t.Fatal(err) }
	if err := db.Close(); err != nil { t.Fatal(err) }
}

func requireAnalysisContains(t *testing.T, report string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(report, want) { t.Fatalf("missing %q in report:\n%s", want, report) }
	}
}

func TestDatabaseAnalysisFilteringAndChronologicalOutput(t *testing.T) {
	dir := t.TempDir()
	name := "commbox-volume-000001-filter.sqlite3"
	db := analysisTestDB(t, dir, name)
	insertAnalysisEvent(t, db, "tcp-session", "2026-09-10T00:00:00Z", "TX", "TCP", "SUCCESS", []byte{0,1,0,0,0,6,1,3,0,0,0,10})
	insertAnalysisEvent(t, db, "serial-session", "2026-09-10T00:00:01Z", "RX", "SERIAL", "SUCCESS", []byte{1,3,0,0,0,10,0xc5,0xcd})
	insertAnalysisEvent(t, db, "serial-session", "2026-09-10T00:00:01.500Z", "SYS", "SERIAL", "ERROR", []byte("ERROR SYS test event"))
	insertAnalysisEvent(t, db, "serial-session", "2026-09-10T00:00:02.001Z", "TX", "SERIAL", "SUCCESS", []byte{9})
	sealAnalysisDB(t, db)

	for _, tc := range []struct{ direction, counts string }{
		{"ALL", "筛选总计：3 条；RX：1 条 / 8 字节；TX：1 条 / 12 字节"},
		{"RX", "筛选总计：1 条；RX：1 条 / 8 字节；TX：0 条 / 0 字节"},
		{"TX", "筛选总计：1 条；RX：0 条 / 0 字节；TX：1 条 / 12 字节"},
	} {
		t.Run(tc.direction, func(t *testing.T) {
			report, err := AnalyzeDatabase(dir, name, analysisStart, analysisEnd, tc.direction, 100)
			if err != nil { t.Fatal(err) }
			requireAnalysisContains(t, report, tc.counts)
			if tc.direction == "ALL" {
				requireAnalysisContains(t, report, "HEX：", "实际详细解析：3 条", "connection lost")
				if strings.Index(report, "事件 #1 |") > strings.Index(report, "事件 #2 |") {
					t.Fatal("event details are not chronological")
				}
			}
		})
	}
	report, err := AnalyzeDatabase(dir, name, analysisStart, analysisEnd, "ALL", 2)
	if err != nil { t.Fatal(err) }
	requireAnalysisContains(t, report, "筛选总计：3 条", "实际选中：2 条；未选中：1 条", "因记录上限省略：1 条")
	if strings.Contains(report, "事件 #1 |") { t.Fatal("selected oldest instead of newest") }
}

func TestDatabaseAnalysisEmptyAndInvalidOptions(t *testing.T) {
	dir := t.TempDir()
	name := "commbox-volume-000001-empty.sqlite3"
	db := analysisTestDB(t, dir, name)
	sealAnalysisDB(t, db)
	report, err := AnalyzeDatabase(dir, name, analysisStart, analysisEnd, "ALL", 2000)
	if err != nil { t.Fatal(err) }
	requireAnalysisContains(t, report, "筛选总计：0 条", "实际详细解析：0 条", "没有符合条件")
	for _, tc := range []struct{ start, end, direction string; limit int }{
		{"", analysisEnd, "ALL", 100},
		{"2026-09-10 00:00:00", analysisEnd, "ALL", 100},
		{analysisStart, "invalid", "ALL", 100},
		{analysisEnd, analysisStart, "ALL", 100},
		{analysisStart, analysisEnd, "rx", 100},
		{analysisStart, analysisEnd, "ALL", 0},
		{analysisStart, analysisEnd, "ALL", -1},
		{analysisStart, analysisEnd, "ALL", 1000001},
	} {
		if _, err := AnalyzeDatabase(dir, name, tc.start, tc.end, tc.direction, tc.limit); err == nil {
			t.Fatalf("accepted invalid options: %+v", tc)
		}
	}
}

func TestDatabaseAnalysisDetailAndPayloadCaps(t *testing.T) {
	dir := t.TempDir()
	name := "commbox-volume-000001-caps.sqlite3"
	db := analysisTestDB(t, dir, name)
	for i := 0; i < 23; i++ {
		insertAnalysisEvent(t, db, "serial-session", analysisStart, "TX", "SERIAL", "SUCCESS", []byte{byte(i)})
	}
	sealAnalysisDB(t, db)
	report, err := AnalyzeDatabase(dir, name, analysisStart, analysisEnd, "ALL", 100)
	if err != nil { t.Fatal(err) }
	requireAnalysisContains(t, report, "实际选中：23 条", "实际详细解析：20 条", "选中但未详细解析：3 条")
	if strings.Count(report, "HEX") != 20 || strings.Count(report, "事件 #") != 20 { t.Fatal(report) }

	dir2 := t.TempDir()
	name2 := "commbox-volume-000001-large.sqlite3"
	db2 := analysisTestDB(t, dir2, name2)
	insertAnalysisEvent(t, db2, "serial-session", "2026-09-10T00:00:00Z", "TX", "SERIAL", "SUCCESS", []byte{1})
	insertAnalysisEvent(t, db2, "serial-session", "2026-09-10T00:00:01Z", "TX", "SERIAL", "SUCCESS", make([]byte, analysisByteLimit+1))
	sealAnalysisDB(t, db2)
	report, err = AnalyzeDatabase(dir2, name2, analysisStart, analysisEnd, "ALL", 100)
	if err != nil { t.Fatal(err) }
	requireAnalysisContains(t, report, "筛选总计：2 条", "实际选中：0 条", "字节上限触发：true", "因字节上限省略：2 条")
}

func TestDatabaseAnalysisFilesAreReadOnlyAndOldFilesAreIgnored(t *testing.T) {
	dir := t.TempDir()
	name := "commbox-volume-000001-readonly.sqlite3"
	db := analysisTestDB(t, dir, name)
	insertAnalysisEvent(t, db, "serial-session", analysisStart, "RX", "SERIAL", "SUCCESS", []byte{1,2})
	sealAnalysisDB(t, db)
	oldPath := filepath.Join(dir, "serial-data-20260910-001.sqlite3")
	if err := os.WriteFile(oldPath, []byte("old format"), 0600); err != nil { t.Fatal(err) }
	if err := os.Mkdir(filepath.Join(dir, "commbox-volume-directory.sqlite3"), 0700); err != nil { t.Fatal(err) }
	files, err := ListAnalysisDatabases(dir)
	if err != nil || len(files) != 1 || files[0] != name { t.Fatalf("files %v: %v", files, err) }
	for _, bad := range []string{"", "../"+name, filepath.Join(dir,name), "sub/"+name, "sub\\"+name, "serial-data-20260910-001.sqlite3", "commbox-volume-link.sqlite3", "commbox-volume-missing.sqlite3", name+"?mode=rw", "commbox-volume-\\x00.sqlite3"} {
		if _, err := AnalyzeDatabase(dir, bad, analysisStart, analysisEnd, "ALL", 100); err == nil { t.Fatalf("accepted %q", bad) }
	}
	if _, err := os.Stat(filepath.Join(dir, "commbox-volume-missing.sqlite3")); !os.IsNotExist(err) { t.Fatal("created missing database") }
	readDB, err := openAnalysisDatabase(dir, name)
	if err != nil { t.Fatal(err) }
	if _, err := readDB.Exec(`CREATE TABLE forbidden_write (id INTEGER)`); err == nil { t.Fatal("read-only connection allowed write") }
	if err := readDB.Close(); err != nil { t.Fatal(err) }
	if _, err := AnalyzeDatabase(dir, name, analysisStart, analysisEnd, "ALL", 100); err != nil { t.Fatal(err) }
	empty, err := ListAnalysisDatabases(t.TempDir())
	if err != nil || empty == nil || len(empty) != 0 { t.Fatalf("empty files: %v %v", empty, err) }
	if _, err := ListAnalysisDatabases(filepath.Join(dir,"missing")); err == nil { t.Fatal("missing directory accepted") }
}

func TestDatabaseAnalysisRejectsOldOrCorruptSchema(t *testing.T) {
	for _, kind := range []string{"old schema", "corrupt"} {
		t.Run(kind, func(t *testing.T) {
			dir:=t.TempDir()
			name:="commbox-volume-000001-invalid.sqlite3"
			path:=filepath.Join(dir,name)
			if kind=="old schema" {
				raw,err:=sql.Open("sqlite",path);if err!=nil{t.Fatal(err)}
				if _,err:=raw.Exec(`CREATE TABLE sessions(id INTEGER PRIMARY KEY, mode TEXT)`);err!=nil{t.Fatal(err)}
				if err:=raw.Close();err!=nil{t.Fatal(err)}
			} else if err:=os.WriteFile(path,[]byte("not a SQLite database"),0600);err!=nil{t.Fatal(err)}
			if _,err:=AnalyzeDatabase(dir,name,analysisStart,analysisEnd,"ALL",100);err==nil{t.Fatal("invalid database accepted")}
		})
	}
}

func TestDatabaseAnalysisMultipleVolumes(t *testing.T) {
	dir:=t.TempDir()
	first:="commbox-volume-000001-first.sqlite3"
	second:="commbox-volume-000002-second.sqlite3"
	a:=analysisTestDB(t,dir,first)
	insertAnalysisEvent(t,a,"serial-session","2026-09-10T00:00:00Z","TX","SERIAL","SUCCESS",[]byte{0xff})
	sealAnalysisDB(t,a)
	b:=analysisTestDB(t,dir,second)
	insertAnalysisEvent(t,b,"serial-session","2026-09-10T00:00:01Z","RX","SERIAL","SUCCESS",[]byte{0xfe})
	sealAnalysisDB(t,b)
	report,err:=AnalyzeDatabases(dir,[]string{first,second,first},analysisStart,analysisEnd,"ALL",1)
	if err!=nil{t.Fatal(err)}
	requireAnalysisContains(t,report,"数据库分卷：2 个","筛选总计：2 条；RX：1 条 / 1 字节；TX：1 条 / 1 字节","实际选中：1 条；未选中：1 条","来源分卷："+second)
	if strings.Contains(report,"来源分卷："+first){t.Fatal("selected an older event instead of the newest event")}
	for _,names:=range [][]string{nil,{}, {first,"commbox-volume-missing.sqlite3"},{first,"../"+first}} {
		if _,err:=AnalyzeDatabases(dir,names,analysisStart,analysisEnd,"ALL",1000000);err==nil{t.Fatalf("invalid selection accepted: %v",names)}
	}
}

func TestDatabaseAnalysisTransportNormalization(t *testing.T) {
	for mode,want:=range map[string]string{"TCP 服务端":"TCP"," tcp client ":"TCP","UDP 客户端":"UDP","串口服务器":"串口","serial":"串口","HTTP 客户端":"HTTP 客户端"} {
		if got:=analysisTransport(mode);got!=want{t.Fatalf("%q: got %q, want %q",mode,got,want)}
	}
}

func TestDatabaseAnalysisReportsEventIdentity(t *testing.T) {
	dir:=t.TempDir()
	name:="commbox-volume-000001-identity.sqlite3"
	db:=analysisTestDB(t,dir,name)
	insertAnalysisEvent(t,db,"stable-session","2026-09-10T00:00:00Z","SYS","SERIAL","ERROR",[]byte("disconnected"))
	sealAnalysisDB(t,db)
	report,err:=AnalyzeDatabase(dir,name,analysisStart,analysisEnd,"ALL",100)
	if err!=nil{t.Fatal(err)}
	requireAnalysisContains(t,report,"事件 #1","DISCONNECT","Session UID：stable-session","状态：ERROR")
}
