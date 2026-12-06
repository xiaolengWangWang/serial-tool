package core

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestArchiveAndRestoreSQLiteVolumeVerified(t *testing.T) {
	dir:=t.TempDir()
	source:=filepath.Join(dir,"source.sqlite3")
	db:=openTestUnifiedDB(t,source)
	event:=sampleUnifiedEvent(31);event.RequestID="archive-test";event.Payload=[]byte{0,1,2,0xff}
	if err:=db.InsertEventsBatch(context.Background(),[]UnifiedEvent{event});err!=nil{t.Fatal(err)}
	if err:=db.Seal(context.Background(), time.Now().UTC().UnixMilli());err!=nil{t.Fatal(err)}
	if err:=db.Close();err!=nil{t.Fatal(err)}
	archive:=filepath.Join(dir,"archives","volume-001.sqlite3.gz")
	manifest,err:=ArchiveSQLiteVolume(context.Background(),source,archive)
	if err!=nil{t.Fatal(err)}
	if manifest.SourceBytes<=0||manifest.SourceSHA256==""||manifest.ArchiveSHA256==""{t.Fatalf("invalid archive manifest: %+v",manifest)}
	restored:=filepath.Join(dir,"restored","volume.sqlite3")
	got,err:=RestoreSQLiteArchive(context.Background(),archive,restored,DefaultArchiveRestoreLimit)
	if err!=nil{t.Fatal(err)}
	if got.SourceSHA256!=manifest.SourceSHA256{t.Fatalf("restore manifest mismatch: %+v",got)}
	restoredDB:=openTestUnifiedDB(t,restored)
	if err:=restoredDB.WithRead(context.Background(),func(tx *sql.Tx)error{
		var n int
		if err:=tx.QueryRow("SELECT COUNT(*) FROM events WHERE request_id='archive-test'").Scan(&n);err!=nil{return err}
		if n!=1{t.Fatalf("restored events=%d",n)}
		return nil
	});err!=nil{t.Fatal(err)}
}

func TestRestoreRejectsCorruptedArchiveAndOversizedPayload(t *testing.T) {
	dir:=t.TempDir()
	source:=filepath.Join(dir,"source.sqlite3")
	db:=openTestUnifiedDB(t,source)
	if err:=db.Seal(context.Background(), time.Now().UTC().UnixMilli());err!=nil{t.Fatal(err)}
	if err:=db.Close();err!=nil{t.Fatal(err)}
	archive:=filepath.Join(dir,"volume.sqlite3.gz")
	if _,err:=ArchiveSQLiteVolume(context.Background(),source,archive);err!=nil{t.Fatal(err)}
	f,err:=os.OpenFile(archive,os.O_APPEND|os.O_WRONLY,0);if err!=nil{t.Fatal(err)}
	if _,err:=f.Write([]byte("corrupt"));err!=nil{f.Close();t.Fatal(err)}
	if err:=f.Close();err!=nil{t.Fatal(err)}
	if _,err:=RestoreSQLiteArchive(context.Background(),archive,filepath.Join(dir,"small.sqlite3"),1);err==nil{t.Fatal("oversized archive accepted")}
	if _,err:=RestoreSQLiteArchive(context.Background(),archive,filepath.Join(dir,"bad.sqlite3"),DefaultArchiveRestoreLimit);err==nil{t.Fatal("corrupt archive accepted")}
}

func TestArchiveRecoversPublishedGzipWithoutManifest(t *testing.T) {
	dir := t.TempDir()
	source := unifiedVolumePath(dir, 1)
	db := openTestUnifiedDB(t, source)
	ctx := context.Background()
	if err := db.Seal(ctx, time.Now().UTC().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := archiveSealedVolume(ctx, dir, source); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "archives", filepath.Base(source)+".gz")
	if err := os.Remove(archive + ".manifest.json"); err != nil {
		t.Fatal(err)
	}
	if err := archiveSealedVolume(ctx, dir, source); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreSQLiteArchive(ctx, archive, filepath.Join(dir, "restored.sqlite3"), DefaultArchiveRestoreLimit); err != nil {
		t.Fatal(err)
	}
}


func TestRestoreRejectsOversizedArchiveManifest(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.sqlite3")
	db := openTestUnifiedDB(t, source)
	if err := db.Seal(context.Background(), time.Now().UTC().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "volume.sqlite3.gz")
	if _, err := ArchiveSQLiteVolume(context.Background(), source, archive); err != nil {
		t.Fatal(err)
	}
	manifestPath := archive + ".manifest.json"
	if err := os.WriteFile(manifestPath, make([]byte, (1<<20)+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreSQLiteArchive(context.Background(), archive, filepath.Join(dir, "restored.sqlite3"), DefaultArchiveRestoreLimit); err == nil {
		t.Fatal("oversized archive manifest was accepted")
	}
}
