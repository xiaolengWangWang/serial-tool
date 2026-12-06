package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"serial-tool/core/recorder"
)

const (
	unifiedVolumeSizeLimit = int64(50 << 20)
	unifiedVolumePrefix = "commbox-volume-v2-"
	unifiedRotationInterval = 500 * time.Millisecond
)

type unifiedVolumeFile struct {
	path string
	sequence int64
	meta recorder.VolumeMetadata
	sessions []UnifiedSessionSnapshot
}

func unifiedVolumePath(dir string, sequence int64) string {
	return filepath.Join(dir, fmt.Sprintf("%s%06d.sqlite3", unifiedVolumePrefix, sequence))
}

func parseUnifiedVolumeSequence(path string) (int64, error) {
	name := filepath.Base(path)
	raw := strings.TrimSuffix(strings.TrimPrefix(name, unifiedVolumePrefix), ".sqlite3")
	if raw == name || raw == "" { return 0, fmt.Errorf("无效分卷文件名：%s", name) }
	sequence, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || sequence < 1 { return 0, fmt.Errorf("无效分卷序号：%s", name) }
	return sequence, nil
}

func readUnifiedVolumeFile(ctx context.Context, path string) (unifiedVolumeFile, error) {
	out := unifiedVolumeFile{path:path}
	sequence, err := parseUnifiedVolumeSequence(path)
	if err != nil { return out, err }
	out.sequence = sequence
	db, err := sql.Open("sqlite", unifiedSQLiteURI(path,"ro",false))
	if err != nil { return out, err }
	db.SetMaxOpenConns(1)
	defer db.Close()
	if err := db.PingContext(ctx); err != nil { return out, fmt.Errorf("读取分卷 %s 失败：%w",filepath.Base(path),err) }
	kind, version, err := recorder.DetectSchema(ctx,db)
	if err != nil { return out, err }
	if kind != recorder.SchemaUnified || version != UnifiedSchemaVersion {
		return out, fmt.Errorf("分卷 %s 格式不受支持：%s schema=%d",filepath.Base(path),kind,version)
	}
	out.meta, err = recorder.ReadVolumeMetadata(ctx,db)
	if err != nil { return out, err }
	if out.meta.Sequence != sequence {
		return out, fmt.Errorf("分卷文件序号 %d 与数据库序号 %d 不一致",sequence,out.meta.Sequence)
	}
	switch out.meta.State {
	case "ACTIVE", "SEALED", "ARCHIVED":
	default:
		return out, fmt.Errorf("分卷状态无效：%s",out.meta.State)
	}
	rows, err := db.QueryContext(ctx,`SELECT session_uid,protocol,transport,target,config_json,
		started_at,COALESCE(ended_at,0),state FROM sessions ORDER BY started_at,session_uid`)
	if err != nil { return out, err }
	defer rows.Close()
	for rows.Next() {
		var item UnifiedSessionSnapshot
		if err := rows.Scan(&item.Session.UID,&item.Session.Protocol,&item.Session.Transport,
			&item.Session.Target,&item.Session.ConfigJSON,&item.Session.StartedAt,
			&item.EndedAt,&item.State); err != nil { return out, err }
		out.sessions = append(out.sessions,item)
	}
	if err := rows.Err(); err != nil { return out, err }
	return out,nil
}

func listUnifiedVolumeFiles(dir string) ([]string,error) {
	paths,err:=filepath.Glob(filepath.Join(dir,unifiedVolumePrefix+"*.sqlite3"))
	if err!=nil{return nil,err}
	sort.Slice(paths,func(i,j int)bool{
		a,_:=parseUnifiedVolumeSequence(paths[i]);b,_:=parseUnifiedVolumeSequence(paths[j])
		return a<b
	})
	return paths,nil
}

func validateUnifiedVolumeChain(volumes []unifiedVolumeFile) error {
	if len(volumes)==0{return nil}
	for i,v:=range volumes {
		if i==0 {
			if v.sequence!=1 || v.meta.PreviousVolumeID!="" {
				return fmt.Errorf("首个分卷链路不合法：%s",filepath.Base(v.path))
			}
			continue
		}
		prev:=volumes[i-1]
		if v.sequence!=prev.sequence+1 || v.meta.StoreUID!=prev.meta.StoreUID ||
			v.meta.PreviousVolumeID!=prev.meta.VolumeID {
			return fmt.Errorf("分卷链路断裂：%s -> %s",filepath.Base(prev.path),filepath.Base(v.path))
		}
	}
	return nil
}

func archiveSealedVolume(ctx context.Context, dir, source string) error {
	archiveDir:=filepath.Join(dir,"archives")
	archivePath:=filepath.Join(archiveDir,filepath.Base(source)+".gz")
	if _,err:=os.Stat(archivePath);err==nil {
		if _,manifestErr:=os.Stat(archivePath+".manifest.json");manifestErr==nil{return nil}
		return fmt.Errorf("归档 %s 已存在但清单缺失",filepath.Base(archivePath))
	}else if !os.IsNotExist(err){return err}
	_,err:=ArchiveSQLiteVolume(ctx,source,archivePath)
	return err
}

func sealOrphanedActiveVolume(ctx context.Context, dir string, volume unifiedVolumeFile) error {
	db,err:=OpenUnifiedDB(ctx,volume.path)
	if err!=nil{return err}
	sealErr:=db.Seal(ctx,time.Now().UTC().UnixMilli())
	closeErr:=db.Close()
	if sealErr!=nil{return sealErr}
	if closeErr!=nil{return closeErr}
	return archiveSealedVolume(ctx,dir,volume.path)
}

// openLatestUnifiedVolume opens the sole active volume or creates the next
// linked volume after a sealed one. Older active volumes left by an interrupted
// rollover are sealed before the newest volume is selected.
func openLatestUnifiedVolume(dir string) (*UnifiedDB, recorder.VolumeMetadata, error) {
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
	defer cancel()
	paths,err:=listUnifiedVolumeFiles(dir)
	if err!=nil{return nil,recorder.VolumeMetadata{},err}
	if len(paths)==0 {
		path:=unifiedVolumePath(dir,1)
		db,err:=OpenUnifiedDBWithIdentity(ctx,path,recorder.VolumeIdentity{Sequence:1})
		if err!=nil{return nil,recorder.VolumeMetadata{},err}
		meta,err:=db.VolumeMetadata(ctx)
		if err!=nil{db.Close();return nil,recorder.VolumeMetadata{},err}
		return db,meta,nil
	}
	volumes:=make([]unifiedVolumeFile,0,len(paths))
	for _,path:=range paths {
		volume,err:=readUnifiedVolumeFile(ctx,path)
		if err!=nil{return nil,recorder.VolumeMetadata{},err}
		volumes=append(volumes,volume)
	}
	if err:=validateUnifiedVolumeChain(volumes);err!=nil{return nil,recorder.VolumeMetadata{},err}
	latest:=volumes[len(volumes)-1]
	for i:=0;i<len(volumes)-1;i++ {
		if volumes[i].meta.State=="ACTIVE" {
			if err:=sealOrphanedActiveVolume(ctx,dir,volumes[i]);err!=nil {
				return nil,recorder.VolumeMetadata{},fmt.Errorf("封存未完成的旧分卷 %s 失败：%w",filepath.Base(volumes[i].path),err)
			}
		} else if volumes[i].meta.State=="SEALED" {
			_ = archiveSealedVolume(ctx,dir,volumes[i].path)
		}
	}
	switch latest.meta.State {
	case "ACTIVE":
		db,err:=OpenUnifiedDB(ctx,latest.path)
		if err!=nil{return nil,recorder.VolumeMetadata{},err}
		if err:=db.InterruptOpenSessions(ctx,time.Now().UTC().UnixMilli());err!=nil{db.Close();return nil,recorder.VolumeMetadata{},err}
		meta,err:=db.VolumeMetadata(ctx)
		if err!=nil{db.Close();return nil,recorder.VolumeMetadata{},err}
		return db,meta,nil
	case "SEALED","ARCHIVED":
		identity:=recorder.VolumeIdentity{
			StoreUID:latest.meta.StoreUID,Sequence:latest.meta.Sequence+1,
			PreviousVolumeID:latest.meta.VolumeID,
		}
		path:=unifiedVolumePath(dir,identity.Sequence)
		db,err:=OpenUnifiedDBWithIdentity(ctx,path,identity)
		if err!=nil{return nil,recorder.VolumeMetadata{},err}
		now:=time.Now().UTC().UnixMilli()
		for _,snapshot:=range latest.sessions {
			if snapshot.State=="OPEN" {
				snapshot.State="INTERRUPTED"
				snapshot.EndedAt=now
			}
			if err:=db.RestoreSession(ctx,snapshot);err!=nil{db.Close();removeUnifiedVolumeFiles(path);return nil,recorder.VolumeMetadata{},err}
		}
		meta,err:=db.VolumeMetadata(ctx)
		if err!=nil{db.Close();return nil,recorder.VolumeMetadata{},err}
		_ = archiveSealedVolume(ctx,dir,latest.path)
		return db,meta,nil
	default:
		return nil,recorder.VolumeMetadata{},fmt.Errorf("未知分卷状态：%s",latest.meta.State)
	}
}

func removeUnifiedVolumeFiles(path string) {
	for _,suffix:=range []string{"","-wal","-shm"}{_ = os.Remove(path+suffix)}
}

func protocolDisplayMode(protocol string) string {
	switch protocol {
	case "serial": return "串口"
	case "tcp": return "TCP"
	case "udp": return "UDP"
	case "http": return "HTTP"
	default: return protocol
	}
}

func engineSessionFromSnapshot(snapshot UnifiedSessionSnapshot) engineSession {
	var config struct {
		Mode string `json:"mode"`
		Parameters string `json:"parameters"`
	}
	_ = json.Unmarshal([]byte(snapshot.Session.ConfigJSON),&config)
	if config.Mode==""{config.Mode=protocolDisplayMode(snapshot.Session.Protocol)}
	return engineSession{
		uid:snapshot.Session.UID,mode:config.Mode,protocol:snapshot.Session.Protocol,
		transport:snapshot.Session.Transport,target:snapshot.Session.Target,
		configJSON:snapshot.Session.ConfigJSON,startedAt:snapshot.Session.StartedAt,
		state:snapshot.State,endedAt:snapshot.EndedAt,
	}
}

func (s *EngineStore) loadSessionSnapshots(ctx context.Context) error {
	snapshots,err:=s.db.SessionSnapshots(ctx)
	if err!=nil{return err}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _,snapshot:=range snapshots {
		session:=engineSessionFromSnapshot(snapshot)
		s.sessions[session.uid]=session
	}
	return nil
}

func (s *EngineStore) SetVolumeLimit(bytes int64) {
	if bytes<=0{return}
	s.mu.Lock()
	s.volumeLimit=bytes
	s.mu.Unlock()
}

func (s *EngineStore) VolumeSequence() int64 {
	s.mu.RLock();defer s.mu.RUnlock()
	return s.volumeSeq
}

func (s *EngineStore) VolumeID() string {
	s.mu.RLock();defer s.mu.RUnlock()
	return s.volumeID
}

func (s *EngineStore) StoreUID() string {
	s.mu.RLock();defer s.mu.RUnlock()
	return s.storeUID
}

func (s *EngineStore) LastRotationError() error {
	s.mu.RLock();defer s.mu.RUnlock()
	return s.lastRotationError
}

func (s *EngineStore) lockActive() error {
	for {
		s.mu.Lock()
		if s.closed { s.mu.Unlock();return errors.New("SQLite EngineStore 已关闭") }
		if s.rotationErr!=nil { err:=s.rotationErr;s.mu.Unlock();return fmt.Errorf("SQLite 分卷切换失败，已暂停写入：%w",err) }
		if !s.rotating { return nil }
		done:=s.rotationDone
		s.mu.Unlock()
		if done==nil{return errors.New("SQLite 分卷切换状态无效")}
		<-done
	}
}

func (s *EngineStore) rotationLoop() {
	defer close(s.rotationLoopDone)
	ticker:=time.NewTicker(unifiedRotationInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.rotationStop:
			return
		case <-ticker.C:
			s.mu.RLock()
			closed,blocked:=s.closed,s.rotationErr!=nil
			path,limit,retryAt:=s.path,s.volumeLimit,s.rotationRetryAt
			s.mu.RUnlock()
			if closed{return}
			if blocked||limit<=0||time.Now().Before(retryAt)||databaseFamilySize(path)<limit{continue}
			if err:=s.rotateVolume(context.Background());err!=nil {
				s.mu.Lock()
				s.lastRotationError=err
				s.rotationRetryAt=time.Now().Add(5*time.Second)
				s.mu.Unlock()
			}
		}
	}
}

func (s *EngineStore) rotateVolume(ctx context.Context) error {
	s.rotationMu.Lock()
	defer s.rotationMu.Unlock()
	s.mu.Lock()
	if s.closed { s.mu.Unlock();return errors.New("SQLite EngineStore 已关闭") }
	if s.rotationErr!=nil { err:=s.rotationErr;s.mu.Unlock();return err }
	if s.rotating { s.mu.Unlock();return nil }
	s.rotating=true
	s.rotationDone=make(chan struct{})
	done:=s.rotationDone
	oldDB,oldRecorder,oldPath:=s.db,s.recorder,s.path
	sessions:=make([]engineSession,0,len(s.sessions))
	for _,session:=range s.sessions{sessions=append(sessions,session)}
	s.mu.Unlock()
	finish:=func(fatal error){
		s.mu.Lock()
		s.rotating=false
		if fatal!=nil{s.rotationErr=fatal}
		close(done)
		s.mu.Unlock()
	}
	meta,err:=oldDB.VolumeMetadata(ctx)
	if err!=nil{finish(nil);return err}
	identity:=recorder.VolumeIdentity{
		StoreUID:meta.StoreUID,Sequence:meta.Sequence+1,PreviousVolumeID:meta.VolumeID,
	}
	newPath:=unifiedVolumePath(s.dir,identity.Sequence)
	if _,err:=os.Stat(newPath);err==nil{
		err=fmt.Errorf("下一分卷文件已存在：%s",filepath.Base(newPath));finish(nil);return err
	}else if !os.IsNotExist(err){finish(nil);return err}
	newDB,err:=OpenUnifiedDBWithIdentity(ctx,newPath,identity)
	if err!=nil{finish(nil);return err}
	var newRecorder *UnifiedRecorder
	cleanupCandidate:=func(){
		if newRecorder!=nil{_ = newRecorder.Close(context.Background())}
		_ = newDB.Seal(context.Background(),time.Now().UTC().UnixMilli())
		_ = newDB.Close()
		removeUnifiedVolumeFiles(newPath)
	}
	for _,session:=range sessions {
		snapshot:=UnifiedSessionSnapshot{
			Session:UnifiedSession{UID:session.uid,Protocol:session.protocol,Transport:session.transport,
				Target:session.target,ConfigJSON:session.configJSON,StartedAt:session.startedAt},
			State:session.state,EndedAt:session.endedAt,
		}
		if snapshot.State==""{snapshot.State="OPEN"}
		if err:=newDB.RestoreSession(ctx,snapshot);err!=nil{
			_ = newDB.Close();removeUnifiedVolumeFiles(newPath);finish(nil);return err
		}
	}
	newRecorder,err=NewUnifiedRecorder(newDB)
	if err!=nil{_ = newDB.Close();removeUnifiedVolumeFiles(newPath);finish(nil);return err}

	closeCtx,cancel:=context.WithTimeout(ctx,5*time.Minute)
	closeErr:=oldRecorder.Close(closeCtx)
	closeCtxErr:=closeCtx.Err()
	cancel()
	if closeErr!=nil {
		if closeCtxErr!=nil {
			cleanupCandidate()
			finish(closeErr)
			return closeErr
		}
		sidecarPath,sidecarErr:=writeFailedBatchSidecar(s.dir,oldDB,oldRecorder.FailedEvents())
		if sidecarErr!=nil {
			cleanupCandidate()
			fatal:=errors.Join(closeErr,sidecarErr)
			finish(fatal)
			return fatal
		}
		s.mu.Lock();s.lastRotationError=fmt.Errorf("旧分卷存在未提交批次，已保存在 %s：%w",sidecarPath,closeErr);s.mu.Unlock()
	}
	if err:=oldDB.Seal(ctx,time.Now().UTC().UnixMilli());err!=nil {
		cleanupCandidate()
		resumed,resumeErr:=NewUnifiedRecorder(oldDB)
		if resumeErr==nil {
			s.mu.Lock();s.recorder=resumed;s.mu.Unlock()
			finish(nil)
			return err
		}
		fatal:=errors.Join(err,resumeErr)
		finish(fatal)
		return fatal
	}
	_ = oldDB.Close()
	s.mu.Lock()
	s.db=newDB
	s.recorder=newRecorder
	s.path=newPath
	s.storeUID=identity.StoreUID
	s.volumeID=newDB.VolumeID()
	s.volumeSeq=identity.Sequence
	s.previousVolumeID=meta.VolumeID
	s.rotationErr=nil
	s.rotationRetryAt=time.Time{}
	s.rotating=false
	close(done)
	s.mu.Unlock()

	archivePath:=filepath.Join(s.dir,"archives",filepath.Base(oldPath)+".gz")
	if _,err:=ArchiveSQLiteVolume(ctx,oldPath,archivePath);err!=nil{
		s.mu.Lock();s.lastRotationError=fmt.Errorf("分卷已切换，但旧分卷归档未完成：%w",err);s.mu.Unlock()
	}
	return nil
}
