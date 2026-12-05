package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	sqlite "modernc.org/sqlite"
)

var (
	databaseSizeLimit int64 = 50_000_000
	retentionDays           = 30
	maxStoreSize      int64 = 1 << 30
	ErrQueueFull            = errors.New("SQLite 写入队列已满")
	ErrClosed               = errors.New("SQLite 记录器已关闭")
	ErrWriteFailed          = errors.New("SQLite 持久化失败")
)

const (
	writeQueueCapacity = 4096
	writeBatchSize     = 100
	writeFlushInterval = 150 * time.Millisecond
	writeRetryLimit    = 3
)

func init() { sqlite.StrictPragmas(true) }

type Store struct {
	sync.Mutex
	db, readDB, settingsDB *sql.DB
	dir, path, date        string
	index                  int
	sessionID              int64
	sessionUID             string
	mode, endpoint         string
	parameters             string
	captureKey             string
	bg                     map[int64]*bgSession
	bgSeq                  int64

	queue       chan queuedRecord
	flush       chan chan error
	workerDone  chan struct{}
	closed      bool
	writeErr    error
	stats       WriteStats
	uncommitted []queuedRecord

	manifestPath string
	pending      []pendingVolume
}

type bgSession struct {
	mode, endpoint, parameters string
	rowID                      int64
	uid                        string
}

type queuedRecord struct {
	sessionUID string
	requestID  string
	direction  string
	status     string
	createdAt  int64
	payload    []byte
	summary    string
	metaJSON   []byte
}

type WriteStats struct {
	Accepted       uint64
	Committed      uint64
	RejectedFull   uint64
	RejectedClosed uint64
	Uncommitted    uint64
	OutcomeUnknown uint64
	QueueDepth     int
	QueueCapacity  int
	QueueHighWater int
	LastCommitMS   int64
	MaxCommitMS    int64
	LastError      string
}

type SessionInfo struct {
	Mode       string
	Endpoint   string
	Parameters string
	StartedAt  string
}

func OpenStore(dir string) (*Store, error) {
	if err := ensureDir(dir); err != nil {
		return nil, err
	}
	settingsPath := joinPath(dir, "commbox-settings.sqlite3")
	settingsDB, err := openSQLite(settingsPath, false, 1, 1)
	if err != nil {
		return nil, err
	}
	if _, err := settingsDB.Exec(`CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL) STRICT`); err != nil {
		_ = settingsDB.Close()
		return nil, err
	}

	s := &Store{
		dir:          dir,
		settingsDB:   settingsDB,
		manifestPath: joinPath(dir, "serial-manifest.json"),
		queue:        make(chan queuedRecord, writeQueueCapacity),
		flush:        make(chan chan error, 8),
		workerDone:   make(chan struct{}),
		bg:           make(map[int64]*bgSession),
	}
	path, manifest, err := chooseActiveVolume(dir, s.manifestPath)
	if err != nil {
		_ = settingsDB.Close()
		return nil, err
	}
	if path == "" {
		path, err = nextVolumePath(dir, time.Now())
		if err != nil {
			_ = settingsDB.Close()
			return nil, err
		}
	}
	s.db, s.readDB, err = openVolume(path)
	if err != nil {
		_ = settingsDB.Close()
		return nil, err
	}
	s.path = path
	s.date = fileDate(path)
	s.index = fileIndex(path)
	s.pending = manifestPendingVolumes(dir, manifest)
	if err := s.writeManifestLocked(path); err != nil {
		_ = s.readDB.Close()
		_ = s.db.Close()
		_ = settingsDB.Close()
		return nil, err
	}
	s.cleanupArchives()
	go s.writerLoop()
	return s, nil
}

func (s *Store) Dir() string { return s.dir }

func (s *Store) GetSetting(key string) string {
	s.Lock()
	defer s.Unlock()
	if s.settingsDB == nil {
		return ""
	}
	var value string
	if err := s.settingsDB.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value); err != nil {
		return ""
	}
	return value
}

func (s *Store) SetSetting(key, value string) error {
	s.Lock()
	defer s.Unlock()
	if s.closed || s.settingsDB == nil {
		return ErrClosed
	}
	_, err := s.settingsDB.Exec(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *Store) StartSession(mode, endpoint, parameters string) error {
	s.Lock()
	defer s.Unlock()
	if s.closed {
		return ErrClosed
	}
	if err := s.finishSessionLocked(time.Now()); err != nil {
		return err
	}
	s.mode, s.endpoint, s.parameters = mode, endpoint, parameters
	id, uid, err := s.insertSessionRowLocked(time.Now(), mode, endpoint, parameters)
	if err != nil {
		return err
	}
	s.sessionID, s.sessionUID = id, uid
	return nil
}

func (s *Store) EndSession() {
	s.Lock()
	defer s.Unlock()
	_ = s.finishSessionLocked(time.Now())
	s.mode, s.endpoint, s.parameters = "", "", ""
}

func (s *Store) finishSessionLocked(now time.Time) error {
	if s.db == nil || s.sessionID == 0 {
		return nil
	}
	_, err := s.db.Exec(`UPDATE sessions SET ended_at = ? WHERE id = ?`, now.UnixMilli(), s.sessionID)
	if err == nil {
		s.sessionID, s.sessionUID = 0, ""
	}
	return err
}

func (s *Store) insertSessionRowLocked(now time.Time, mode, endpoint, parameters string) (int64, string, error) {
	uid := newSessionUID()
	protocol := protocolForMode(mode)
	config, _ := json.Marshal(map[string]string{"mode": mode, "endpoint": endpoint, "parameters": parameters})
	result, err := s.db.Exec(`INSERT INTO sessions(session_uid, protocol, target, config_json, started_at, mode, endpoint, parameters)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, uid, protocol, endpoint, string(config), now.UnixMilli(), mode, endpoint, parameters)
	if err != nil {
		return 0, "", err
	}
	id, err := result.LastInsertId()
	return id, uid, err
}

// NewSession 为后台任务(如虚拟串口)插入独立会话并返回稳定句柄。
func (s *Store) NewSession(mode, endpoint, parameters string) (int64, error) {
	s.Lock()
	defer s.Unlock()
	if s.closed || s.db == nil {
		return 0, ErrClosed
	}
	id, uid, err := s.insertSessionRowLocked(time.Now(), mode, endpoint, parameters)
	if err != nil {
		return 0, err
	}
	s.bgSeq++
	s.bg[s.bgSeq] = &bgSession{mode: mode, endpoint: endpoint, parameters: parameters, rowID: id, uid: uid}
	return s.bgSeq, nil
}

func (s *Store) EndSessionID(handle int64) {
	s.Lock()
	defer s.Unlock()
	b := s.bg[handle]
	if b == nil {
		return
	}
	if s.db != nil {
		_, _ = s.db.Exec(`UPDATE sessions SET ended_at = ? WHERE id = ?`, time.Now().UnixMilli(), b.rowID)
	}
	delete(s.bg, handle)
}

func (s *Store) SetCaptureKey(key string) {
	s.Lock()
	s.captureKey = key
	s.Unlock()
}

// Enqueue returns only after the record is accepted into the bounded in-memory queue.
// A nil error does not mean the transaction has committed; use Flush or WriteStats.
func (s *Store) Enqueue(p Packet) error {
	s.Lock()
	defer s.Unlock()
	if s.closed {
		s.stats.RejectedClosed++
		return ErrClosed
	}
	if s.writeErr != nil {
		s.stats.RejectedClosed++
		return fmt.Errorf("%w: %v", ErrWriteFailed, s.writeErr)
	}
	if s.sessionUID == "" || (p.SessionKey != "" && p.SessionKey != s.captureKey) {
		return nil
	}
	return s.enqueueLocked(s.sessionUID, p)
}

func (s *Store) Record(p Packet) error { return s.Enqueue(p) }

func (s *Store) Received(source string, data []byte) error {
	s.Lock()
	defer s.Unlock()
	if s.closed {
		s.stats.RejectedClosed++
		return ErrClosed
	}
	if s.writeErr != nil {
		return fmt.Errorf("%w: %v", ErrWriteFailed, s.writeErr)
	}
	if s.sessionUID == "" {
		return nil
	}
	p := Packet{Timestamp: time.Now(), Source: source, Data: append([]byte(nil), data...), Direction: directionForSource(source)}
	return s.enqueueLocked(s.sessionUID, p)
}

func (s *Store) ReceivedForSession(handle int64, source string, data []byte) error {
	s.Lock()
	defer s.Unlock()
	if s.closed {
		s.stats.RejectedClosed++
		return ErrClosed
	}
	if s.writeErr != nil {
		return fmt.Errorf("%w: %v", ErrWriteFailed, s.writeErr)
	}
	b := s.bg[handle]
	if b == nil {
		return nil
	}
	p := Packet{Timestamp: time.Now(), Source: source, Data: append([]byte(nil), data...), Direction: directionForSource(source)}
	return s.enqueueLocked(b.uid, p)
}

func (s *Store) enqueueLocked(uid string, p Packet) error {
	if uid == "" {
		return nil
	}
	if p.Timestamp.IsZero() {
		p.Timestamp = time.Now()
	}
	validUTF8 := utf8.Valid(p.Data)
	textData := string(p.Data)
	if !validUTF8 {
		textData = strings.ToValidUTF8(textData, "�")
	}
	direction := strings.ToUpper(strings.TrimSpace(p.Direction))
	if direction != "TX" && direction != "RX" && direction != "SYS" {
		direction = directionForSource(p.Source)
	}
	status := "SUCCESS"
	if direction == "SYS" || p.Source == "断开" {
		direction, status = "SYS", "ERROR"
	}
	meta, _ := json.Marshal(map[string]any{
		"source": p.Source, "text_data": textData, "is_utf8": validUTF8,
		"packet_id": p.ID, "transport": p.Transport, "connection_id": p.ConnectionID,
		"endpoint": p.Endpoint, "leg": p.Leg, "session_key": p.SessionKey,
	})
	item := queuedRecord{
		sessionUID: uid, requestID: p.ID, direction: direction, status: status,
		createdAt: p.Timestamp.UnixMilli(), payload: append([]byte(nil), p.Data...),
		summary: strings.TrimSpace(strings.Join([]string{p.Source, p.Transport, p.Direction}, " ")),
		metaJSON: meta,
	}
	select {
	case s.queue <- item:
		s.stats.Accepted++
		if n := len(s.queue); n > s.stats.QueueHighWater {
			s.stats.QueueHighWater = n
		}
		return nil
	default:
		s.stats.RejectedFull++
		return ErrQueueFull
	}
}

func directionForSource(source string) string {
	if source == "断开" {
		return "SYS"
	}
	if source == "发送" || source == "NET→SERIAL" || source == "SERIAL→NET" ||
		strings.Contains(source, "发送") {
		return "TX"
	}
	return "RX"
}

func protocolForMode(mode string) string {
	m := strings.ToUpper(strings.TrimSpace(mode))
	switch {
	case strings.Contains(m, "TCP"):
		return "tcp"
	case strings.Contains(m, "UDP"):
		return "udp"
	case strings.Contains(m, "HTTP"):
		return "http"
	case strings.Contains(m, "OPCUA"):
		return "opcua"
	case strings.Contains(m, "S7"):
		return "s7"
	case strings.Contains(m, "MODBUS"):
		return "modbus"
	default:
		return "serial"
	}
}

func newSessionUID() string { return fmt.Sprintf("commbox-%s-%d", randomIDPrefix(), time.Now().UnixNano()) }

// Flush waits until all records accepted before the call have been committed or reported failed.
func (s *Store) Flush(ctx context.Context) error {
	s.Lock()
	if s.closed {
		err := s.writeErr
		s.Unlock()
		if err != nil {
			return fmt.Errorf("%w: %v", ErrWriteFailed, err)
		}
		select {
		case <-s.workerDone:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if s.writeErr != nil {
		err := s.writeErr
		s.Unlock()
		return fmt.Errorf("%w: %v", ErrWriteFailed, err)
	}
	ack := make(chan error, 1)
	s.Unlock()
	select {
	case s.flush <- ack:
	case <-ctx.Done():
		return ctx.Err()
	case <-s.workerDone:
		return s.currentWriteError()
	}
	select {
	case err := <-ack:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-s.workerDone:
		return s.currentWriteError()
	}
}

func (s *Store) currentWriteError() error {
	s.Lock()
	defer s.Unlock()
	if s.writeErr != nil {
		return fmt.Errorf("%w: %v", ErrWriteFailed, s.writeErr)
	}
	return nil
}

func (s *Store) WriteStats() WriteStats {
	s.Lock()
	defer s.Unlock()
	stats := s.stats
	stats.QueueDepth = len(s.queue)
	stats.QueueCapacity = cap(s.queue)
	return stats
}

func (s *Store) writerLoop() {
	defer close(s.workerDone)
	ticker := time.NewTicker(writeFlushInterval)
	defer ticker.Stop()
	batch := make([]queuedRecord, 0, writeBatchSize)
	flushBatchNow := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := s.flushBatch(batch)
		batch = batch[:0]
		return err
	}
	for {
		select {
		case item, ok := <-s.queue:
			if !ok {
				if err := flushBatchNow(); err != nil {
					s.drainUncommitted()
					return
				}
				s.retryPendingArchives()
				return
			}
			batch = append(batch, item)
			if len(batch) >= writeBatchSize {
				if err := flushBatchNow(); err != nil {
					s.drainUncommitted()
					return
				}
			}
		case <-ticker.C:
			if err := flushBatchNow(); err != nil {
				s.drainUncommitted()
				return
			}
			s.retryPendingArchives()
		case ack := <-s.flush:
			for {
				select {
				case item, ok := <-s.queue:
					if !ok {
						if err := flushBatchNow(); err != nil {
							ack <- err
							s.drainUncommitted()
							return
						}
						ack <- nil
						s.retryPendingArchives()
						return
					}
					batch = append(batch, item)
					if len(batch) >= writeBatchSize {
						if err := flushBatchNow(); err != nil {
							ack <- err
							s.drainUncommitted()
							return
						}
					}
				default:
					if err := flushBatchNow(); err != nil {
						ack <- err
						s.drainUncommitted()
						return
					}
					ack <- nil
					s.retryPendingArchives()
					goto next
				}
			}
		next:
		}
	}
}

func (s *Store) flushBatch(batch []queuedRecord) error {
	if len(batch) == 0 {
		return nil
	}
	s.Lock()
	defer s.Unlock()
	if s.writeErr != nil {
		return fmt.Errorf("%w: %v", ErrWriteFailed, s.writeErr)
	}
	started := time.Now()
	var lastErr error
	for attempt := 0; attempt < writeRetryLimit; attempt++ {
		tx, err := s.db.BeginTx(context.Background(), nil)
		if err == nil {
			for _, item := range batch {
				var sessionID int64
				if err = tx.QueryRow(`SELECT id FROM sessions WHERE session_uid = ?`, item.sessionUID).Scan(&sessionID); err != nil {
					break
				}
				result, execErr := tx.Exec(`INSERT INTO events(session_id, request_id, direction, status, created_at, rtt_us, payload_len, summary, meta_json)
					VALUES(?, ?, ?, ?, ?, NULL, ?, ?, ?)`, sessionID, item.requestID, item.direction, item.status,
					item.createdAt, len(item.payload), item.summary, string(item.metaJSON))
				if execErr != nil {
					err = execErr
					break
				}
				eventID, idErr := result.LastInsertId()
				if idErr != nil {
					err = idErr
					break
				}
				if _, err = tx.Exec(`INSERT INTO event_payloads(event_id, raw_bytes) VALUES(?, ?)`, eventID, item.payload); err != nil {
					break
				}
			}
			if err == nil {
				err = tx.Commit()
				if err == nil {
					s.stats.Committed += uint64(len(batch))
					elapsed := time.Since(started).Milliseconds()
					s.stats.LastCommitMS = elapsed
					if elapsed > s.stats.MaxCommitMS {
						s.stats.MaxCommitMS = elapsed
					}
					if rotateErr := s.rotateIfNeededLocked(time.UnixMilli(batch[len(batch)-1].createdAt)); rotateErr != nil {
						s.stats.LastError = rotateErr.Error()
					}
					return nil
				}
				s.stats.OutcomeUnknown += uint64(len(batch))
				s.stats.Uncommitted += uint64(len(batch))
				s.uncommitted = append(s.uncommitted, cloneQueuedRecords(batch)...)
				s.writeErr = err
				s.stats.LastError = err.Error()
				return fmt.Errorf("%w: commit outcome unknown: %v", ErrWriteFailed, err)
			}
			_ = tx.Rollback()
		}
		lastErr = err
		if !retryableSQLite(err) || attempt+1 == writeRetryLimit {
			break
		}
		time.Sleep(time.Duration(20*(attempt+1)) * time.Millisecond)
	}
	if lastErr == nil {
		lastErr = errors.New("unknown SQLite write error")
	}
	s.stats.Uncommitted += uint64(len(batch))
	s.uncommitted = append(s.uncommitted, cloneQueuedRecords(batch)...)
	s.writeErr = lastErr
	s.stats.LastError = lastErr.Error()
	return fmt.Errorf("%w: %v", ErrWriteFailed, lastErr)
}

func cloneQueuedRecords(in []queuedRecord) []queuedRecord {
	out := make([]queuedRecord, len(in))
	copy(out, in)
	return out
}

func retryableSQLite(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "sqlite_busy") || strings.Contains(message, "sqlite_locked") ||
		strings.Contains(message, "database is locked") || strings.Contains(message, "database is busy")
}

func (s *Store) drainUncommitted() {
	s.Lock()
	defer s.Unlock()
	for {
		select {
		case item, ok := <-s.queue:
			if !ok {
				return
			}
			s.uncommitted = append(s.uncommitted, item)
			s.stats.Uncommitted++
		default:
			return
		}
	}
}

func (s *Store) Close() error {
	s.Lock()
	if s.closed {
		done := s.workerDone
		s.Unlock()
		<-done
		return s.currentWriteError()
	}
	_ = s.finishSessionLocked(time.Now())
	for _, b := range s.bg {
		_, _ = s.db.Exec(`UPDATE sessions SET ended_at = ? WHERE id = ?`, time.Now().UnixMilli(), b.rowID)
	}
	s.closed = true
	close(s.queue)
	done := s.workerDone
	s.Unlock()
	<-done

	s.Lock()
	var closeErr error
	if s.readDB != nil {
		closeErr = s.readDB.Close()
		s.readDB = nil
	}
	if s.db != nil {
		if err := s.db.Close(); closeErr == nil {
			closeErr = err
		}
		s.db = nil
	}
	if s.settingsDB != nil {
		if err := s.settingsDB.Close(); closeErr == nil {
			closeErr = err
		}
		s.settingsDB = nil
	}
	for i := range s.pending {
		if s.pending[i].db != nil {
			_ = s.pending[i].db.Close()
			s.pending[i].db = nil
		}
	}
	writeErr := s.writeErr
	s.Unlock()
	if writeErr != nil {
		return fmt.Errorf("%w: %v", ErrWriteFailed, writeErr)
	}
	return closeErr
}

// RecentSessions 返回去重后最近使用的连接配置。
func (s *Store) RecentSessions(limit int) ([]SessionInfo, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > 100 {
		limit = 100
	}
	s.Lock()
	db := s.readDB
	closed := s.closed
	s.Unlock()
	if closed || db == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := db.QueryContext(ctx, `SELECT mode, endpoint, parameters,
		strftime('%Y-%m-%dT%H:%M:%fZ', MAX(started_at) / 1000.0, 'unixepoch')
		FROM sessions GROUP BY mode, endpoint, parameters ORDER BY MAX(id) DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SessionInfo
	for rows.Next() {
		var item SessionInfo
		if err := rows.Scan(&item.Mode, &item.Endpoint, &item.Parameters, &item.StartedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
