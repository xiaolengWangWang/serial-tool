package core

import (
	"context"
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
	if !strings.HasPrefix(name, unifiedVolumePrefix) || !strings.HasSuffix(name, ".sqlite3") {
		return 0, fmt.Errorf("无效分卷文件名：%s", name)
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(name, unifiedVolumePrefix), ".sqlite3")
	if raw == "" { return 0, fmt.Errorf("无效分卷文件名：%s", name) }
	sequence, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || sequence < 1 { return 0, fmt.Errorf("无效分卷序号：%s", name) }
	return sequence, nil
}

func readUnifiedVolumeFile(ctx context.Context, path string) (unifiedVolumeFile, error) {
	return inspectUnifiedVolume(ctx, path, true)
}

func readUnifiedVolumeMetadata(ctx context.Context, path string) (unifiedVolumeFile, error) {
	return inspectUnifiedVolume(ctx, path, false)
}

func inspectUnifiedVolume(ctx context.Context, path string, includeSessions bool) (unifiedVolumeFile, error) {
	out := unifiedVolumeFile{path: path}
	sequence, err := parseUnifiedVolumeSequence(path)
	if err != nil {
		return out, err
	}
	out.sequence = sequence
	db, err := openAnalysisDatabase(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return out, err
	}
	defer db.Close()
	out.meta, err = recorder.ReadVolumeMetadata(ctx, db)
	if err != nil {
		return out, err
	}
	if out.meta.Sequence != sequence {
		return out, fmt.Errorf("分卷文件序号 %d 与数据库序号 %d 不一致", sequence, out.meta.Sequence)
	}
	switch out.meta.State {
	case "ACTIVE", "SEALED", "ARCHIVED":
	default:
		return out, fmt.Errorf("分卷状态无效：%s", out.meta.State)
	}
	if includeSessions {
		out.sessions, err = readSessionSnapshots(ctx, db)
	}
	return out, err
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
	lock, err := lockStoreFile(ctx, dir, storeArchiveLock)
	if err != nil {
		return err
	}
	defer lock.Close()
	archiveDir := filepath.Join(dir, "archives")
	archivePath := filepath.Join(archiveDir, filepath.Base(source)+".gz")
	manifestPath := archivePath + ".manifest.json"
	manifestInfo, manifestErr := os.Lstat(manifestPath)
	archiveInfo, archiveErr := os.Lstat(archivePath)
	if manifestErr == nil {
		if !manifestInfo.Mode().IsRegular() {
			return errors.New("归档清单必须是普通文件")
		}
		if archiveErr != nil {
			return fmt.Errorf("归档清单存在但 gzip 文件不可用：%w", archiveErr)
		}
		if !archiveInfo.Mode().IsRegular() || archiveInfo.Size() <= 0 {
			return errors.New("gzip 归档必须是非空普通文件")
		}
		manifestBytes, err := readBoundedRegularFile(manifestPath, 1<<20)
		if err != nil {
			return fmt.Errorf("读取归档清单失败：%w", err)
		}
		var manifest ArchiveManifest
		if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
			return fmt.Errorf("归档清单 JSON 无效：%w", err)
		}
		volume, err := readUnifiedVolumeMetadata(ctx, source)
		if err != nil {
			return fmt.Errorf("读取归档源分卷元数据失败：%w", err)
		}
		sourceInfo, err := os.Stat(source)
		if err != nil {
			return fmt.Errorf("读取归档源文件信息失败：%w", err)
		}
		overhead := sourceInfo.Size() / 100
		if overhead < maxArchiveRestoreOverhead {
			overhead = maxArchiveRestoreOverhead
		}
		maxArchiveBytes := maxInt64Value
		if sourceInfo.Size() <= maxInt64Value-overhead {
			maxArchiveBytes = sourceInfo.Size() + overhead
		}
		if archiveInfo.Size() > maxArchiveBytes {
			return fmt.Errorf("gzip 归档超过大小上限 %d 字节", maxArchiveBytes)
		}
		if (volume.meta.State != "SEALED" && volume.meta.State != "ARCHIVED") ||
			manifest.FormatVersion != 2 || manifest.Compression != "gzip" ||
			manifest.SchemaVersion != UnifiedSchemaVersion ||
			manifest.StoreUID != volume.meta.StoreUID || manifest.VolumeID != volume.meta.VolumeID ||
			manifest.VolumeSequence != volume.meta.Sequence || manifest.SourceBytes <= 0 ||
			manifest.SourceBytes != sourceInfo.Size() ||
			!isSHA256Hex(manifest.SourceSHA256) || !isSHA256Hex(manifest.ArchiveSHA256) || manifest.CreatedAt <= 0 {
			return errors.New("归档清单与源分卷元数据不一致或字段无效")
		}
		// Full gzip/hash verification is performed during restore. Avoid
		// rereading every historical 50 MiB volume on each background retry.
		return nil
	}
	if !os.IsNotExist(manifestErr) {
		return manifestErr
	}
	if archiveErr == nil && !archiveInfo.Mode().IsRegular() {
		return errors.New("gzip 归档必须是普通文件")
	}
	if archiveErr != nil && !os.IsNotExist(archiveErr) {
		return archiveErr
	}
	_, err = archiveSQLiteVolume(ctx, source, archivePath, archiveErr == nil)
	return err
}

func sealOrphanedActiveVolume(ctx context.Context, volume unifiedVolumeFile) error {
	db, err := OpenUnifiedDB(ctx, volume.path)
	if err != nil {
		return err
	}
	return errors.Join(db.Seal(ctx, time.Now().UTC().UnixMilli()), db.Close())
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

// openLatestUnifiedVolume repairs interrupted publication under the directory lock.
func openLatestUnifiedVolume(ctx context.Context, dir string) (*UnifiedDB, recorder.VolumeMetadata, error) {
	var empty recorder.VolumeMetadata
	if err := cleanupPendingVolumeFiles(dir); err != nil {
		return nil, empty, err
	}
	paths, err := listUnifiedVolumeFiles(dir)
	if err != nil {
		return nil, empty, err
	}
	volumes := make([]unifiedVolumeFile, 0, len(paths))
	for _, path := range paths {
		volume, err := readUnifiedVolumeMetadata(ctx, path)
		if err != nil {
			return nil, empty, err
		}
		volumes = append(volumes, volume)
	}
	if err := validateUnifiedVolumeChain(volumes); err != nil {
		return nil, empty, err
	}
	var db *UnifiedDB
	if len(volumes) == 0 {
		path := unifiedVolumePath(dir, 1)
		db, err = publishUnifiedVolume(ctx, path, recorder.VolumeIdentity{Sequence: 1}, nil)
	} else {
		latest := volumes[len(volumes)-1]
		for _, volume := range volumes[:len(volumes)-1] {
			if volume.meta.State == "ACTIVE" {
				if err := sealOrphanedActiveVolume(ctx, volume); err != nil {
					return nil, empty, fmt.Errorf("封存未完成的旧分卷 %s 失败：%w", filepath.Base(volume.path), err)
				}
			}
		}
		if latest.meta.State == "ACTIVE" {
			db, err = OpenUnifiedDB(ctx, latest.path)
		} else {
			volume, err := readUnifiedVolumeFile(ctx, latest.path)
			if err != nil {
				return nil, empty, err
			}
			identity := recorder.VolumeIdentity{
				StoreUID: latest.meta.StoreUID, Sequence: latest.sequence + 1,
				PreviousVolumeID: latest.meta.VolumeID,
			}
			db, err = publishUnifiedVolume(ctx, unifiedVolumePath(dir, identity.Sequence), identity, volume.sessions)
			if err != nil {
				return nil, empty, err
			}
		}
	}
	if err != nil {
		return nil, empty, err
	}
	if err := db.enableSessionOwners(ctx); err != nil {
		_ = db.Close()
		return nil, empty, err
	}
	if err := interruptOrphanSessions(ctx, dir, db); err != nil {
		_ = db.Close()
		return nil, empty, err
	}
	meta, err := db.VolumeMetadata(ctx)
	if err != nil {
		_ = db.Close()
		return nil, empty, err
	}
	return db, meta, nil
}

func removeUnifiedVolumeFiles(path string) {
	for _,suffix:=range []string{"","-wal","-shm"}{_ = os.Remove(path+suffix)}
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

func (s *EngineStore) lockActive() (func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for {
		lock, err := lockStoreFile(ctx, s.dir, storeMutationLock)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		unlock := func() {
			s.mu.Unlock()
			_ = lock.Close()
		}
		if s.closed {
			unlock()
			return nil, errors.New("SQLite EngineStore 已关闭")
		}
		if !s.rotating {
			if err := s.refreshVolumeLocked(ctx); err != nil {
				unlock()
				return nil, err
			}
			return unlock, nil
		}
		done := s.rotationDone
		unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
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
		volume, err := readUnifiedVolumeMetadata(ctx, path)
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
	ticker := time.NewTicker(unifiedRotationInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.rotationStop:
			return
		case <-ticker.C:
			s.mu.RLock()
			closed, retryAt, archiveRetryAt := s.closed, s.rotationRetryAt, s.archiveRetryAt
			s.mu.RUnlock()
			if closed {
				return
			}
			if !time.Now().Before(retryAt) {
				if err := s.rotateIfNeeded(context.Background(), false); err != nil {
					s.mu.Lock()
					s.lastRotationError = err
					s.rotationRetryAt = time.Now().Add(5 * time.Second)
					s.mu.Unlock()
				}
			}
			if !time.Now().Before(archiveRetryAt) {
				lockCtx, cancelLock := context.WithTimeout(context.Background(), 10*time.Second)
				err := s.rotationMu.LockContext(lockCtx)
				cancelLock()
				if err == nil {
					archiveCtx, cancelArchive := context.WithTimeout(context.Background(), 2*time.Minute)
					err = archivePendingSealedVolumes(archiveCtx, s.dir)
					cancelArchive()
					s.rotationMu.Unlock()
				}
				s.mu.Lock()
				if err != nil {
					s.lastRotationError = fmt.Errorf("分卷归档重试失败：%w", err)
					s.archiveRetryAt = time.Now().Add(5 * time.Second)
				} else {
					s.archiveRetryAt = time.Now().Add(30 * time.Second)
				}
				s.mu.Unlock()
			}
		}
	}
}

func (s *EngineStore) rotateVolume(ctx context.Context) error {
	return s.rotateIfNeeded(ctx, true)
}

func (s *EngineStore) rotateIfNeeded(ctx context.Context, force bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// Bound background rotation's wait for a diagnostic/recovery operation.
	// A caller deadline, when earlier, remains authoritative.
	lockCtx, cancelLock := context.WithTimeout(ctx, 10*time.Second)
	defer cancelLock()
	if err := s.rotationMu.LockContext(lockCtx); err != nil {
		return err
	}
	defer s.rotationMu.Unlock()
	// Compression runs outside the mutation lock. Already queued events stay
	// with the recorder and follow the active volume at the batch boundary.
	// A production-sized 50 MiB SQLite volume can take longer than a short
	// interactive lock timeout to finish checkpointing and release the
	// directory mutation lock, especially on Windows. Keep the rollover
	// bounded, but allow the full storage operation to complete.
	switchCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	oldPath, err := s.switchVolume(switchCtx, force)
	cancel()
	if err != nil || oldPath == "" {
		return err
	}
	archiveCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := archiveSealedVolume(archiveCtx, s.dir, oldPath); err != nil {
		s.mu.Lock()
		s.lastRotationError = errors.Join(s.lastRotationError, fmt.Errorf("分卷已切换，但旧分卷归档未完成：%w", err))
		s.archiveRetryAt = time.Now().Add(5 * time.Second)
		s.mu.Unlock()
	}
	return nil
}

func (s *EngineStore) switchVolume(ctx context.Context, force bool) (string, error) {
	lock, err := lockStoreFile(ctx, s.dir, storeMutationLock)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", nil
	}
	previousSeq := s.volumeSeq
	err = s.refreshVolumeLocked(ctx)
	oldDB, oldPath, limit, following := s.db, s.path, s.volumeLimit, s.volumeSeq != previousSeq
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	if following || (!force && databaseFamilySize(oldPath) < limit) {
		return "", nil
	}

	meta, err := oldDB.VolumeMetadata(ctx)
	if err != nil {
		return "", err
	}
	identity := recorder.VolumeIdentity{
		StoreUID: meta.StoreUID, Sequence: meta.Sequence + 1, PreviousVolumeID: meta.VolumeID,
	}
	if err := interruptOrphanSessions(ctx, s.dir, oldDB); err != nil {
		return "", err
	}
	snapshots, err := oldDB.SessionSnapshots(ctx)
	if err != nil {
		return "", err
	}
	if err := cleanupPendingVolumeFiles(s.dir); err != nil {
		return "", err
	}
	db, err := publishUnifiedVolume(ctx, unifiedVolumePath(s.dir, identity.Sequence), identity, snapshots)
	if err != nil {
		return "", err
	}
	newMeta, err := db.VolumeMetadata(ctx)
	if err != nil {
		_ = db.Close()
		return "", err
	}
	if err := oldDB.Seal(ctx, time.Now().UTC().UnixMilli()); err != nil {
		// Leave the complete successor published. The next coordinated
		// operation can finish sealing if the result is uncertain.
		_ = db.Close()
		return "", err
	}

	s.mu.Lock()
	s.bindVolume(db, newMeta)
	s.rotationRetryAt = time.Time{}
	s.lastRotationError = nil
	s.mu.Unlock()
	return oldPath, oldDB.Close()
}

func publishUnifiedVolume(ctx context.Context, path string, identity recorder.VolumeIdentity, snapshots []UnifiedSessionSnapshot) (*UnifiedDB, error) {
	if _, err := os.Lstat(path); err == nil {
		return nil, fmt.Errorf("下一分卷文件已存在：%s", filepath.Base(path))
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	pending := path + ".pending"
	if _, err := os.Lstat(pending); err == nil {
		return nil, fmt.Errorf("下一分卷临时文件已存在：%s", filepath.Base(pending))
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	defer removeUnifiedVolumeFiles(pending)
	candidate, err := OpenUnifiedDBWithIdentity(ctx, pending, identity)
	if err != nil {
		return nil, err
	}
	defer candidate.Close()
	if err := candidate.enableSessionOwners(ctx); err != nil {
		return nil, err
	}
	for _, snapshot := range snapshots {
		if err := candidate.RestoreSession(ctx, snapshot); err != nil {
			return nil, fmt.Errorf("复制会话快照 %s 失败：%w", snapshot.Session.UID, err)
		}
	}
	if err := checkpointUnifiedVolume(ctx, candidate); err != nil {
		return nil, err
	}
	if err := candidate.Close(); err != nil {
		return nil, err
	}
	if err := removeClosedSQLiteSidecars(pending); err != nil {
		return nil, err
	}
	// Keep managed SQLite volume publication atomic. Do not use the
	// diagnostic-export copy fallback here: a crash during a copy to the final
	// filename could leave an incomplete volume that blocks store recovery.
	if err := publishFileNoReplace(pending, path); err != nil {
		return nil, fmt.Errorf("发布新分卷失败：%w", err)
	}
	return OpenUnifiedDB(ctx, path)
}
