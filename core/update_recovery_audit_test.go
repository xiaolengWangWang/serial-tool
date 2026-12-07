package core

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditRollbackReportsRestoreFailure(t *testing.T){
	injected:=errors.New("restore blocked")
	calls:=0
	err:=rollbackUpdateFiles([]updateMoved{{target:"program",old:"program.old"}},func(string)error{return nil},func(string,string)error{calls++;return injected})
	if !errors.Is(err,injected)||calls!=1{t.Fatalf("restore failure hidden: %v",err)}
}

func TestAuditNestedBackupDoesNotDeleteRootFile(t *testing.T){
	dir:=t.TempDir()
	writeFiles(t,dir,map[string]string{"a.txt":"live","a.txt.old":"unrelated"})
	sub:=filepath.Join(dir,"sub")
	if err:=os.Mkdir(sub,0700);err!=nil{t.Fatal(err)}
	writeFiles(t,sub,map[string]string{"a.txt.old":"nested recovery"})
	addOldFiles(dir,[]string{filepath.Join(sub,"a.txt.old")})
	cleanupUpdateDir(dir)
	if got:=readFile(t,filepath.Join(dir,"a.txt.old"));got!="unrelated"{t.Fatal("unrelated root backup changed")}
	if got:=readFile(t,filepath.Join(sub,"a.txt.old"));got!="nested recovery"{t.Fatal("nested recovery backup lost")}
}
