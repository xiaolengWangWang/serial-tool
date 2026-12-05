package core

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type DBProfile string

const ProfileDesktop DBProfile = "desktop"

type EventCursor struct {
	VolumeID string
	EventID  int64
}

type EventFilter struct {
	SessionUID string
	Direction  string
	Status     string
	FromMS     int64
	ToMS       int64
	Cursor     *EventCursor
	Limit      int
}

type EventRecord struct {
	VolumeID   string
	ID         int64
	SessionUID string
	RequestID  string
	Direction  string
	Status     string
	CreatedAt  int64
	RTTUS      sql.NullInt64
	PayloadLen int64
	Summary    string
	MetaJSON   string
}

func (s *Store) WithRead(ctx context.Context, fn func(*sql.Tx) error) error {
	if fn == nil {
		return errors.New("读回调不能为空")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	s.Lock()
	db := s.readDB
	closed := s.closed
	s.Unlock()
	if closed || db == nil {
		return ErrClosed
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	callbackErr := fn(tx)
	rollbackErr := tx.Rollback()
	if callbackErr != nil {
		return callbackErr
	}
	if rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
		return rollbackErr
	}
	return ctx.Err()
}

func (s *Store) QueryEventsCursor(ctx context.Context, filter EventFilter) ([]EventRecord, *EventCursor, error) {
	if filter.Limit < 1 {
		filter.Limit = 100
	}
	if filter.Limit > 200 {
		filter.Limit = 200
	}
	if filter.Direction != "" && filter.Direction != "TX" && filter.Direction != "RX" && filter.Direction != "SYS" {
		return nil, nil, fmt.Errorf("direction 必须为 TX、RX 或 SYS")
	}
	s.Lock()
	db, volumeID, closed := s.readDB, filepath.Base(s.path), s.closed
	s.Unlock()
	if closed || db == nil {
		return nil, nil, ErrClosed
	}
	if filter.Cursor != nil && filter.Cursor.VolumeID != volumeID {
		return nil, nil, fmt.Errorf("游标卷 ID 与当前数据库不匹配")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	query := `SELECT e.id,s.session_uid,e.request_id,e.direction,e.status,e.created_at,e.rtt_us,e.payload_len,e.summary,e.meta_json
		FROM events e JOIN sessions s ON s.id=e.session_id WHERE 1=1`
	args := make([]any, 0, 8)
	if filter.SessionUID != "" {
		query += " AND s.session_uid=?"
		args = append(args, filter.SessionUID)
	}
	if filter.Direction != "" {
		query += " AND e.direction=?"
		args = append(args, filter.Direction)
	}
	if filter.Status != "" {
		query += " AND e.status=?"
		args = append(args, filter.Status)
	}
	if filter.FromMS > 0 {
		query += " AND e.created_at>=?"
		args = append(args, filter.FromMS)
	}
	if filter.ToMS > 0 {
		query += " AND e.created_at<=?"
		args = append(args, filter.ToMS)
	}
	if filter.Cursor != nil {
		query += " AND e.id<?"
		args = append(args, filter.Cursor.EventID)
	}
	query += " ORDER BY e.id DESC LIMIT ?"
	args = append(args, filter.Limit+1)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := make([]EventRecord, 0, filter.Limit)
	for rows.Next() {
		var item EventRecord
		item.VolumeID = volumeID
		if err := rows.Scan(&item.ID, &item.SessionUID, &item.RequestID, &item.Direction, &item.Status,
			&item.CreatedAt, &item.RTTUS, &item.PayloadLen, &item.Summary, &item.MetaJSON); err != nil {
			return nil, nil, err
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var next *EventCursor
	if len(out) > filter.Limit {
		out = out[:filter.Limit]
		last := out[len(out)-1]
		next = &EventCursor{VolumeID: volumeID, EventID: last.ID}
	}
	return out, next, nil
}

func (s *Store) SearchEventsFTS(ctx context.Context, query string, limit int) ([]EventRecord, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if len(query) > 256 {
		return nil, fmt.Errorf("全文检索关键词最多 256 字节")
	}
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	s.Lock()
	db, volumeID, closed := s.readDB, filepath.Base(s.path), s.closed
	s.Unlock()
	if closed || db == nil {
		return nil, ErrClosed
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := db.QueryContext(ctx, `SELECT e.id,s.session_uid,e.request_id,e.direction,e.status,e.created_at,e.rtt_us,e.payload_len,e.summary,e.meta_json
		FROM events_fts f JOIN events e ON e.id=f.rowid JOIN sessions s ON s.id=e.session_id
		WHERE events_fts MATCH ? ORDER BY e.id DESC LIMIT ?`, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EventRecord
	for rows.Next() {
		var item EventRecord
		item.VolumeID = volumeID
		if err := rows.Scan(&item.ID, &item.SessionUID, &item.RequestID, &item.Direction, &item.Status,
			&item.CreatedAt, &item.RTTUS, &item.PayloadLen, &item.Summary, &item.MetaJSON); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) GetEventPayload(ctx context.Context, volumeID string, eventID int64) ([]byte, error) {
	s.Lock()
	db, currentVolume, closed := s.readDB, filepath.Base(s.path), s.closed
	s.Unlock()
	if closed || db == nil {
		return nil, ErrClosed
	}
	if volumeID != currentVolume {
		return nil, fmt.Errorf("事件所属卷 %q 不在当前活动卷中", volumeID)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var payload []byte
	err := db.QueryRowContext(ctx, `SELECT raw_bytes FROM event_payloads WHERE event_id=?`, eventID).Scan(&payload)
	return payload, err
}

func (s *Store) ExportSnapshot(ctx context.Context, destination string) error {
	if destination == "" {
		return fmt.Errorf("快照目标路径不能为空")
	}
	s.Lock()
	defer s.Unlock()
	if s.closed || s.db == nil {
		return ErrClosed
	}
	destination, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	if _, err := os.Stat(destination); err == nil {
		return fmt.Errorf("快照目标已存在")
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return err
	}
	temp := destination + ".tmp"
	_ = os.Remove(temp)
	maintenance, err := openSQLite(s.path, false, 1, 1)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, err = maintenance.ExecContext(ctx, "VACUUM INTO ?", temp)
	closeErr := maintenance.Close()
	if err != nil {
		_ = os.Remove(temp)
		return err
	}
	if closeErr != nil {
		_ = os.Remove(temp)
		return closeErr
	}
	check, err := openSQLite(temp, true, 1, 1)
	if err != nil {
		_ = os.Remove(temp)
		return err
	}
	verifyErr := verifyDatabase(check)
	_ = check.Close()
	if verifyErr != nil {
		_ = os.Remove(temp)
		return verifyErr
	}
	if err := os.Rename(temp, destination); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return syncDirectory(filepath.Dir(destination))
}

type archiveCacheEntry struct {
	path     string
	refs     int
	lastUsed time.Time
}

var archiveCache = struct {
	sync.Mutex
	entries map[string]*archiveCacheEntry
}{entries: make(map[string]*archiveCacheEntry)}

func acquireArchive(dir, filename string) (string, func(), error) {
	if filepath.Base(filename) != filename || !strings.HasPrefix(filename, "serial-data-") || !strings.HasSuffix(filename, ".sqlite3.gz") {
		return "", nil, fmt.Errorf("归档文件名无效")
	}
	archivePath := filepath.Join(dir, filename)
	info, err := os.Lstat(archivePath)
	if err != nil {
		return "", nil, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("归档必须是普通文件")
	}
	key, err := filepath.Abs(archivePath)
	if err != nil {
		return "", nil, err
	}
	archiveCache.Lock()
	if entry := archiveCache.entries[key]; entry != nil {
		if _, err := os.Stat(entry.path); err == nil {
			entry.refs++
			entry.lastUsed = time.Now()
			path := entry.path
			archiveCache.Unlock()
			return path, func() { releaseArchive(key) }, nil
		}
		delete(archiveCache.entries, key)
	}
	cacheDir := filepath.Join(dir, ".serial-cache")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		archiveCache.Unlock()
		return "", nil, err
	}
	if len(archiveCache.entries) >= 3 {
		var oldestKey string
		var oldest time.Time
		for k, entry := range archiveCache.entries {
			if entry.refs == 0 && (oldestKey == "" || entry.lastUsed.Before(oldest)) {
				oldestKey, oldest = k, entry.lastUsed
			}
		}
		if oldestKey == "" {
			archiveCache.Unlock()
			return "", nil, fmt.Errorf("三个归档缓存均正在使用，暂不能解压新归档")
		}
		_ = os.Remove(archiveCache.entries[oldestKey].path)
		delete(archiveCache.entries, oldestKey)
	}
	cachePath := filepath.Join(cacheDir, strings.TrimSuffix(filename, ".gz"))
	temp := cachePath + ".tmp"
	_ = os.Remove(temp)
	archiveCache.Unlock()

	source, err := os.Open(archivePath)
	if err != nil {
		return "", nil, err
	}
	gz, err := gzip.NewReader(source)
	if err != nil {
		_ = source.Close()
		return "", nil, err
	}
	out, err := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		_ = gz.Close()
		_ = source.Close()
		return "", nil, err
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(out, hash), io.LimitReader(gz, maxStoreSize*4+1))
	closeGZErr := gz.Close()
	closeSrcErr := source.Close()
	syncErr := out.Sync()
	closeOutErr := out.Close()
	for _, e := range []error{copyErr, closeGZErr, closeSrcErr, syncErr, closeOutErr} {
		if e != nil {
			_ = os.Remove(temp)
			return "", nil, e
		}
	}
	if written > maxStoreSize*4 {
		_ = os.Remove(temp)
		return "", nil, fmt.Errorf("归档解压超过大小上限")
	}
	expectedBytes, err := os.ReadFile(archivePath + ".sha256")
	if err != nil {
		_ = os.Remove(temp)
		return "", nil, fmt.Errorf("归档缺少 SHA-256 清单：%w", err)
	}
	expected := strings.Fields(string(expectedBytes))
	if len(expected) < 1 || !strings.EqualFold(expected[0], hex.EncodeToString(hash.Sum(nil))) {
		_ = os.Remove(temp)
		return "", nil, fmt.Errorf("归档 SHA-256 校验失败")
	}
	if err := os.Rename(temp, cachePath); err != nil {
		_ = os.Remove(temp)
		return "", nil, err
	}
	archiveCache.Lock()
	archiveCache.entries[key] = &archiveCacheEntry{path: cachePath, refs: 1, lastUsed: time.Now()}
	archiveCache.Unlock()
	return cachePath, func() { releaseArchive(key) }, nil
}

func releaseArchive(key string) {
	archiveCache.Lock()
	if entry := archiveCache.entries[key]; entry != nil {
		if entry.refs > 0 {
			entry.refs--
		}
		entry.lastUsed = time.Now()
	}
	archiveCache.Unlock()
}

func OpenArchiveReadOnly(dir, filename string) (*sql.DB, func(), error) {
	path, release, err := acquireArchive(dir, filename)
	if err != nil {
		return nil, nil, err
	}
	db, err := openSQLite(path, true, 1, 1)
	if err != nil {
		release()
		return nil, nil, err
	}
	return db, func() {
		_ = db.Close()
		release()
	}, nil
}

func parseSHA256Sidecar(data []byte) (string, error) {
	fields := strings.Fields(string(data))
	if len(fields) == 0 || len(fields[0]) != 64 {
		return "", fmt.Errorf("SHA-256 清单格式无效")
	}
	if _, err := strconv.ParseUint(fields[0][:16], 16, 64); err != nil {
		return "", err
	}
	return strings.ToLower(fields[0]), nil
}
