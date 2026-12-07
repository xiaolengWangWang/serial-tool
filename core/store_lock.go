package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	storeMutationLock = ".commbox-write.lock"
	storeArchiveLock  = ".commbox-archive.lock"
	storeLeaseDir     = ".commbox-leases"
)

var errStoreLockBusy = errors.New("SQLite 存储锁已被占用")

func tryStoreLock(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := tryPlatformStoreLock(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	// Close (including process exit) releases the lock. Shared lock files
	// must remain on disk so every instance continues to lock the same file.
	return file, nil
}

func lockStoreFile(ctx context.Context, dir, name string) (*os.File, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	path := filepath.Join(dir, name)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		lock, err := tryStoreLock(path)
		if !errors.Is(err, errStoreLockBusy) {
			if err != nil {
				return nil, fmt.Errorf("锁定 %s：%w", name, err)
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				closeErr := lock.Close()
				return nil, fmt.Errorf("等待 %s：%w", name, errors.Join(ctxErr, closeErr))
			}
			return lock, nil
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	return nil, fmt.Errorf("等待 %s：%w", name, errors.Join(errStoreLockBusy, ctx.Err()))
}
