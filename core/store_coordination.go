package core

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"serial-tool/core/recorder"
)

func createStoreLease(dir string) (string, *os.File, error) {
	leases := filepath.Join(dir, storeLeaseDir)
	if err := os.MkdirAll(leases, 0o700); err != nil {
		return "", nil, err
	}
	uid, err := newUnifiedEventUID()
	if err != nil {
		return "", nil, err
	}
	lock, err := tryStoreLock(filepath.Join(leases, uid))
	return uid, lock, err
}

func (u *UnifiedDB) enableSessionOwners(ctx context.Context) error {
	_, err := u.writer.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS session_owners (
		session_uid TEXT PRIMARY KEY REFERENCES sessions(session_uid) ON DELETE CASCADE,
		owner_uid TEXT NOT NULL
	) STRICT`)
	return err
}

// The data-directory lock serializes ownership changes and lease cleanup.
// Volumes from before instance leases have ownerless sessions.
func interruptOrphanSessions(ctx context.Context, dir string, db *UnifiedDB) error {
	leaseDir := filepath.Join(dir, storeLeaseDir)
	entries, err := os.ReadDir(leaseDir)
	if err != nil {
		return err
	}
	live := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if len(name) != 32 || !entry.Type().IsRegular() {
			continue
		}
		if _, err := hex.DecodeString(name); err != nil {
			continue
		}
		path := filepath.Join(leaseDir, name)
		lease, err := tryStoreLock(path)
		switch {
		case errors.Is(err, errStoreLockBusy):
			live = append(live, name)
		case err != nil:
			return err
		default:
			if err := lease.Close(); err != nil {
				return err
			}
			if err := os.Remove(path); err != nil {
				return err
			}
		}
	}
	owners, err := json.Marshal(live)
	if err != nil {
		return err
	}
	_, err = db.writer.ExecContext(ctx, `UPDATE sessions SET state='INTERRUPTED', ended_at=?
		WHERE state='OPEN' AND NOT EXISTS (
			SELECT 1 FROM session_owners o JOIN json_each(?) live ON live.value=o.owner_uid
			WHERE o.session_uid=sessions.session_uid
		)`, time.Now().UTC().UnixMilli(), string(owners))
	return err
}

func (s *EngineStore) bindVolume(db *UnifiedDB, meta recorder.VolumeMetadata) {
	s.db, s.path = db, db.Path()
	s.storeUID, s.volumeID, s.volumeSeq = meta.StoreUID, meta.VolumeID, meta.Sequence
}

// Caller holds the directory lock and s.mu. The cheap path is one stat per
// batch. A successor can be published before its predecessor is sealed if the
// process exits mid-rotation, so checking only the local SQL state is insufficient.
func (s *EngineStore) refreshVolumeLocked(ctx context.Context) error {
	next := unifiedVolumePath(s.dir, s.volumeSeq+1)
	_, err := os.Stat(next)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := readUnifiedVolumeMetadata(ctx, next); err != nil {
		meta, stateErr := s.db.VolumeMetadata(ctx)
		if stateErr == nil && meta.State == "ACTIVE" {
			// An invalid file at the next sequence blocks rotation, but the
			// existing active writer can still safely commit.
			return nil
		}
		return errors.Join(err, stateErr)
	}
	db, meta, err := openLatestUnifiedVolume(ctx, s.dir)
	if err != nil {
		return err
	}
	old := s.db
	s.bindVolume(db, meta)
	return old.Close()
}

func (s *EngineStore) writeActiveBatch(ctx context.Context, events []UnifiedEvent) error {
	lock, err := lockStoreFile(ctx, s.dir, storeMutationLock)
	if err != nil {
		return err
	}
	defer lock.Close()
	s.mu.Lock()
	err = s.refreshVolumeLocked(ctx)
	db := s.db
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return db.InsertEventsBatch(ctx, events)
}
