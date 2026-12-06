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
	// Archiving is retried by the store after startup; the sealed source remains usable.
	_ = archiveSealedVolume(ctx,dir,volume.path)
	return nil
}

func cleanupPendingVolumeFiles(dir string) error {
	paths, err := filepath.Glob(filepath.Join(dir, unifiedVolumePrefix+"*.sqlite3.pending*"))
	if err != nil { return err }
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			if os.IsNotExist(err) { continue }
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("未发布分卷临时文件不是普通文件：%s", filepath.Base(path))
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("清理未发布分卷临时文件 %s 失败：%w", filepath.Base(path), err)
		}
	}
	return nil
}

// openLatestUnifiedVolume opens the sole active volume or creates the next
// linked volume after a sealed one. Older active volumes left by an interrupted
// rollover are sealed before the newest volume is selected.
func openLatestUnifiedVolume(dir string) (*UnifiedDB, recorder.VolumeMetadata, error) {
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
	defer cancel()
	if err:=cleanupPendingVolumeFiles(dir);err!=nil{return nil,recorder.VolumeMetadata{},err}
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

func checkpointUnifiedVolume(ctx context.Context, db *UnifiedDB) error {
	if ctx == nil { ctx = context.Background() }
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed || db.writer == nil { return errors.New("SQLite 候选分卷已关闭") }
	var busy, logFrames, checkpointed int
	if err := db.writer.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed); err != nil {
		return fmt.Errorf("候选分卷 WAL checkpoint 失败：%w", err)
	}
	if busy != 0 || (logFrames >= 0 && checkpointed < logFrames) {
		return fmt.Errorf("候选分卷 WAL checkpoint 未完成：busy=%d log=%d checkpointed=%d", busy, logFrames, checkpointed)
	}
	return nil
}

func removeClosedSQLiteSidecars(path string) error {
	if info, err := os.Stat(path+"-wal"); err == nil {
		if info.Size() > 0 { return fmt.Errorf("SQLite WAL 未清空，拒绝发布候选分卷：%d bytes", info.Size()) }
		if err := os.Remove(path+"-wal"); err != nil && !os.IsNotExist(err) { return err }
	} else if !os.IsNotExist(err) { return err }
	if err := os.Remove(path+"-shm"); err != nil && !os.IsNotExist(err) { return err }
	return nil
}

func archivePendingSealedVolumes(ctx context.Context, dir string) error {
	paths, err := listUnifiedVolumeFiles(dir)
	if err != nil { return err }
	for _, path := range paths {
		volume, err := readUnifiedVolumeFile(ctx, path)
		if err != nil { return fmt.Errorf("检查待归档分卷 %s 失败：%w", filepath.Base(path), err) }
		if volume.meta.State != "SEALED" { continue }
		if err := archiveSealedVolume(ctx, dir, path); err != nil {
			return fmt.Errorf("归档分卷 %s 失败：%w", filepath.Base(path), err)
		}
	}
	return nil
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
			path,limit,retryAt,archiveRetryAt:=s.path,s.volumeLimit,s.rotationRetryAt,s.archiveRetryAt
			s.mu.RUnlock()
			if closed{return}

			// Retry sealed-volume archives independently from the active-volume size threshold.
			if !archiveRetryAt.IsZero() && !time.Now().Before(archiveRetryAt) {
				s.rotationMu.Lock()
				archiveCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				archiveErr := archivePendingSealedVolumes(archiveCtx, s.dir)
				cancel()
				s.rotationMu.Unlock()
				s.mu.Lock()
				if archiveErr != nil {
					s.lastRotationError = fmt.Errorf("分卷归档重试失败：%w", archiveErr)
					s.archiveRetryAt = time.Now().Add(5*time.Second)
				} else {
					s.archiveRetryAt = time.Now().Add(30*time.Second)
				}
				s.mu.Unlock()
			}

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
	if ctx == nil { ctx = context.Background() }
	s.rotationMu.Lock()
	defer s.rotationMu.Unlock()

	s.mu.Lock()
	if s.closed { s.mu.Unlock(); return errors.New("SQLite EngineStore 已关闭") }
	if s.rotationErr != nil { err := s.rotationErr; s.mu.Unlock(); return err }
	if s.rotating { s.mu.Unlock(); return nil }
	s.rotating = true
	s.rotationDone = make(chan struct{})
	done := s.rotationDone
	oldDB, oldRecorder, oldPath := s.db, s.recorder, s.path
	s.mu.Unlock()

	finish := func(fatal error) {
		s.mu.Lock()
		s.rotating = false
		if fatal != nil {
			s.rotationErr = fatal
			s.lastRotationError = fatal
		}
		close(done)
		s.mu.Unlock()
	}
	resumeOld := func(cause error) error {
		resumed, resumeErr := NewUnifiedRecorder(oldDB)
		if resumeErr != nil {
			fatal := errors.Join(cause, fmt.Errorf("恢复旧分卷 Recorder 失败：%w", resumeErr))
			finish(fatal)
			return fatal
		}
		s.mu.Lock()
		s.recorder = resumed
		s.mu.Unlock()
		finish(nil)
		return cause
	}

	meta, err := oldDB.VolumeMetadata(ctx)
	if err != nil { finish(nil); return err }
	identity := recorder.VolumeIdentity{
		StoreUID: meta.StoreUID, Sequence: meta.Sequence + 1, PreviousVolumeID: meta.VolumeID,
	}
	newPath := unifiedVolumePath(s.dir, identity.Sequence)
	pendingPath := newPath + ".pending"
	if _, err := os.Stat(newPath); err == nil {
		err = fmt.Errorf("下一分卷文件已存在：%s", filepath.Base(newPath))
		finish(nil)
		return err
	} else if !os.IsNotExist(err) {
		finish(nil)
		return err
	}
	if _, err := os.Stat(pendingPath); err == nil {
		err = fmt.Errorf("下一分卷临时文件已存在：%s", filepath.Base(pendingPath))
		finish(nil)
		return err
	} else if !os.IsNotExist(err) {
		finish(nil)
		return err
	}

	// Stop accepting writes and drain every accepted event before taking the snapshot.
	closeCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	closeErr := oldRecorder.Close(closeCtx)
	closeCtxErr := closeCtx.Err()
	cancel()
	var warning error
	if closeErr != nil {
		if closeCtxErr != nil {
			finish(closeErr)
			return closeErr
		}
		failed := oldRecorder.FailedEvents()
		if len(failed) == 0 {
			finish(closeErr)
			return closeErr
		}
		sidecarPath, sidecarErr := writeFailedBatchSidecar(s.dir, oldDB, failed)
		if sidecarErr != nil {
			fatal := errors.Join(closeErr, fmt.Errorf("写入失败批次 sidecar 失败：%w", sidecarErr))
			finish(fatal)
			return fatal
		}
		warning = fmt.Errorf("旧分卷存在 %d 条未提交事件，已保存在 %s：%w", len(failed), sidecarPath, closeErr)
	}

	snapshots, err := oldDB.SessionSnapshots(ctx)
	if err != nil { return resumeOld(fmt.Errorf("读取会话快照失败：%w", err)) }

	// Build the next volume under an unpublished name. A crash during creation
	// leaves the old ACTIVE volume as the only published volume.
	candidate, err := OpenUnifiedDBWithIdentity(ctx, pendingPath, identity)
	if err != nil { return resumeOld(fmt.Errorf("创建候选分卷失败：%w", err)) }
	candidateOpen := true
	cleanupCandidate := func() {
		if candidateOpen {
			_ = candidate.Close()
			candidateOpen = false
		}
		removeUnifiedVolumeFiles(pendingPath)
	}
	for _, snapshot := range snapshots {
		if snapshot.State == "" { snapshot.State = "OPEN" }
		if err := candidate.RestoreSession(ctx, snapshot); err != nil {
			cleanupCandidate()
			return resumeOld(fmt.Errorf("复制会话快照 %s 失败：%w", snapshot.Session.UID, err))
		}
	}
	if err := checkpointUnifiedVolume(ctx, candidate); err != nil {
		cleanupCandidate()
		return resumeOld(err)
	}
	if err := candidate.Close(); err != nil {
		candidateOpen = false
		removeUnifiedVolumeFiles(pendingPath)
		return resumeOld(fmt.Errorf("关闭候选分卷失败：%w", err))
	}
	candidateOpen = false
	if err := removeClosedSQLiteSidecars(pendingPath); err != nil {
		removeUnifiedVolumeFiles(pendingPath)
		return resumeOld(err)
	}
	if err := os.Rename(pendingPath, newPath); err != nil {
		removeUnifiedVolumeFiles(pendingPath)
		return resumeOld(fmt.Errorf("发布新分卷失败：%w", err))
	}

	newDB, err := OpenUnifiedDB(ctx, newPath)
	if err != nil {
		removeUnifiedVolumeFiles(newPath)
		return resumeOld(fmt.Errorf("重新打开已发布分卷失败：%w", err))
	}
	newRecorder, err := NewUnifiedRecorder(newDB)
	if err != nil {
		_ = newDB.Close()
		removeUnifiedVolumeFiles(newPath)
		return resumeOld(fmt.Errorf("启动新分卷 Recorder 失败：%w", err))
	}

	// The new volume is complete and published. Only now seal the old volume.
	if sealErr := oldDB.Seal(ctx, time.Now().UTC().UnixMilli()); sealErr != nil {
		afterSeal, metadataErr := oldDB.VolumeMetadata(ctx)
		if metadataErr != nil || afterSeal.State != "SEALED" {
			_ = newRecorder.Close(context.Background())
			_ = newDB.Close()
			removeUnifiedVolumeFiles(newPath)
			if metadataErr != nil { sealErr = errors.Join(sealErr, metadataErr) }
			return resumeOld(fmt.Errorf("封存旧分卷失败：%w", sealErr))
		}
		warning = errors.Join(warning, fmt.Errorf("旧分卷已封存，但封存操作返回异常：%w", sealErr))
	}
	oldCloseErr := oldDB.Close()
	if oldCloseErr != nil {
		warning = errors.Join(warning, fmt.Errorf("旧分卷已封存，但关闭连接失败：%w", oldCloseErr))
	}

	s.mu.Lock()
	s.db = newDB
	s.recorder = newRecorder
	s.path = newPath
	s.storeUID = identity.StoreUID
	s.volumeID = newDB.VolumeID()
	s.volumeSeq = identity.Sequence
	s.previousVolumeID = meta.VolumeID
	s.rotationErr = nil
	s.rotationRetryAt = time.Time{}
	s.rotating = false
	s.lastRotationError = warning
	close(done)
	s.mu.Unlock()

	archiveCtx, archiveCancel := context.WithTimeout(context.Background(), 2*time.Minute)
	archiveErr := archiveSealedVolume(archiveCtx, s.dir, oldPath)
	archiveCancel()
	if archiveErr != nil {
		s.mu.Lock()
		s.lastRotationError = errors.Join(s.lastRotationError, fmt.Errorf("分卷已切换，但旧分卷归档未完成：%w", archiveErr))
		s.archiveRetryAt = time.Now().Add(5*time.Second)
		s.mu.Unlock()
	} else {
		s.mu.Lock()
		s.archiveRetryAt = time.Now().Add(30*time.Second)
		s.mu.Unlock()
	}
	return nil
}
