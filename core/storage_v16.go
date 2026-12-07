package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
	"serial-tool/core/recorder"
)

const UnifiedSchemaVersion = recorder.CurrentSchemaVersion

type DBProfile string

const ProfileDesktop DBProfile = "desktop"

var ErrUnsupportedDatabaseSchema = recorder.ErrUnsupportedSchema

type UnifiedDB struct {
	mu        sync.RWMutex
	writer    *sql.DB
	readers   *sql.DB
	path      string
	profile   DBProfile
	storeUID  string
	volumeID  string
	volumeSeq int64
	closed    bool
}

func init() {
	sqlite.StrictPragmas(true)
}

// OpenUnifiedDB opens a new-format v1.6 event volume. Previous database formats
// are rejected without migration or modification.
func OpenUnifiedDB(ctx context.Context, path string) (*UnifiedDB, error) {
	return OpenUnifiedDBWithIdentity(ctx, path, recorder.VolumeIdentity{})
}

func OpenUnifiedDBWithIdentity(ctx context.Context, path string, identity recorder.VolumeIdentity) (*UnifiedDB, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("SQLite 数据库路径不能为空")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("解析数据库路径失败：%w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据库目录失败：%w", err)
	}
	if info, err := os.Lstat(abs); err == nil {
		if !info.Mode().IsRegular() {
			return nil, errors.New("数据库路径必须是普通文件，不能是符号链接或目录")
		}
		if info.Size() > 0 {
			if err := rejectUnsupportedDatabase(ctx, abs); err != nil {
				return nil, err
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	writer, err := sql.Open("sqlite", unifiedSQLiteURI(abs, "rwc", true))
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 写连接失败：%w", err)
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	writer.SetConnMaxIdleTime(0)
	writer.SetConnMaxLifetime(0)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = writer.PingContext(pingCtx)
	cancel()
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("SQLite 写连接不可用：%w", err)
	}
	var journalMode string
	if err := writer.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("读取 SQLite journal_mode 失败：%w", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		_ = writer.Close()
		return nil, fmt.Errorf("SQLite WAL 未生效，实际模式为 %q", journalMode)
	}
	var foreignKeys int
	if err := writer.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil || foreignKeys != 1 {
		_ = writer.Close()
		if err != nil {
			return nil, fmt.Errorf("读取 foreign_keys 失败：%w", err)
		}
		return nil, errors.New("SQLite 外键约束未启用")
	}
	schemaCtx, schemaCancel := context.WithTimeout(ctx, 30*time.Second)
	err = recorder.MigrateWithIdentity(schemaCtx, writer, identity)
	schemaCancel()
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("初始化 SQLite v1.6 schema 失败：%w", err)
	}

	meta, err := recorder.ReadVolumeMetadata(ctx, writer)
	if err != nil {
		_ = writer.Close()
		return nil, err
	}

	readers, err := sql.Open("sqlite", unifiedSQLiteURI(abs, "ro", false))
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("打开 SQLite 只读连接池失败：%w", err)
	}
	maxReaders := min(4, max(1, runtime.NumCPU()))
	readers.SetMaxOpenConns(maxReaders)
	readers.SetMaxIdleConns(min(2, maxReaders))
	readers.SetConnMaxIdleTime(5 * time.Minute)
	readers.SetConnMaxLifetime(0)
	pingCtx, cancel = context.WithTimeout(ctx, 5*time.Second)
	err = readers.PingContext(pingCtx)
	cancel()
	if err != nil {
		_ = readers.Close()
		_ = writer.Close()
		return nil, fmt.Errorf("SQLite 只读连接池不可用：%w", err)
	}
	var queryOnly int
	if err := readers.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly); err != nil || queryOnly != 1 {
		_ = readers.Close()
		_ = writer.Close()
		if err != nil {
			return nil, fmt.Errorf("验证 query_only 失败：%w", err)
		}
		return nil, errors.New("SQLite 只读连接池未启用 query_only")
	}
	return &UnifiedDB{
		writer: writer, readers: readers, path: abs, profile: ProfileDesktop,
		storeUID: meta.StoreUID, volumeID: meta.VolumeID, volumeSeq: meta.Sequence,
	}, nil
}

func unifiedSQLiteURI(path, mode string, writer bool) string {
	p := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && len(p) >= 2 && p[1] == ':' {
		p = "/" + p
	}
	q := url.Values{}
	q.Set("mode", mode)
	q.Set("_busy_timeout", "5000")
	q.Set("_foreign_keys", "1")
	q.Add("_pragma", "temp_store(MEMORY)")
	if writer {
		q.Set("_journal_mode", "WAL")
		q.Set("_synchronous", "NORMAL")
		q.Add("_pragma", "cache_size(-16000)")
	} else {
		q.Set("_query_only", "1")
		q.Add("_pragma", "cache_size(-8000)")
	}
	return (&url.URL{Scheme: "file", Path: p, RawQuery: q.Encode()}).String()
}

func rejectUnsupportedDatabase(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", unifiedSQLiteURI(path, "ro", false))
	if err != nil {
		return fmt.Errorf("检查现有数据库失败：%w", err)
	}
	defer db.Close()
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		return fmt.Errorf("现有文件不是可读取的 SQLite 数据库：%w", err)
	}
	kind, version, err := recorder.DetectSchema(pingCtx, db)
	if err != nil {
		return fmt.Errorf("读取现有数据库版本失败：%w", err)
	}
	switch kind {
	case recorder.SchemaUnified:
		if version > UnifiedSchemaVersion {
			return fmt.Errorf("%w: found %d, supported %d", recorder.ErrFutureSchema, version, UnifiedSchemaVersion)
		}
		if version != UnifiedSchemaVersion {
			return fmt.Errorf("%w: found schema %d, required schema %d", recorder.ErrUnsupportedSchema, version, UnifiedSchemaVersion)
		}
		return nil
	case recorder.SchemaIncomplete:
		return errors.New("SQLite schema_migrations 不完整，拒绝自动修复")
	default:
		var objects int
		if err := db.QueryRowContext(pingCtx, "SELECT COUNT(*) FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'").Scan(&objects); err != nil {
			return err
		}
		if objects == 0 {
			return nil
		}
		return ErrUnsupportedDatabaseSchema
	}
}

type BatchWriteError struct {
	Stage string
	Err   error
}

func (e *BatchWriteError) Error() string {
	if e == nil || e.Err == nil { return "SQLite 批量写入失败" }
	return fmt.Sprintf("SQLite 批量写入阶段 %s 失败：%v", e.Stage, e.Err)
}

func (e *BatchWriteError) Unwrap() error {
	if e == nil { return nil }
	return e.Err
}

func ensureUnifiedSchema(ctx context.Context, db *sql.DB) error {
	return recorder.Migrate(ctx, db)
}


func normalizedSessionConfigJSON(value string) string {
	if value == "" {
		return "{}"
	}
	return value
}

type UnifiedSession struct {
	UID        string
	Protocol   string
	Transport  string
	Target     string
	ConfigJSON string
	StartedAt  int64
}

type UnifiedSessionSnapshot struct {
	Session UnifiedSession
	State string
	EndedAt int64
	ownerUID string
}


// EnsureSession creates the per-volume row for a stable cross-volume session UID.
// Reusing a UID with different protocol, target or start time is rejected.
func (u *UnifiedDB) EnsureSession(ctx context.Context, session UnifiedSession) error {
	return u.ensureSession(ctx, session, "")
}

func (u *UnifiedDB) ensureSession(ctx context.Context, session UnifiedSession, ownerUID string) error {
	if ctx == nil { ctx = context.Background() }
	if strings.TrimSpace(session.UID) == "" { return errors.New("session_uid 不能为空") }
	switch session.Protocol {
	case "modbus", "s7", "opcua", "serial", "tcp", "udp", "http":
	default: return fmt.Errorf("不支持的协议：%q", session.Protocol)
	}
	if session.StartedAt <= 0 { return errors.New("started_at 必须为 UTC Unix 毫秒正数") }
	if session.ConfigJSON == "" { session.ConfigJSON = "{}" }
	if !json.Valid([]byte(session.ConfigJSON)) { return errors.New("config_json 不是有效 JSON") }

	u.mu.RLock()
	defer u.mu.RUnlock()
	if u.closed || u.writer == nil { return errors.New("SQLite 数据库已关闭") }
	tx, err := u.writer.BeginTx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	var volumeState string
	if err := tx.QueryRowContext(ctx, "SELECT state FROM volume_meta WHERE singleton=1").Scan(&volumeState); err != nil { return err }
	if volumeState != "ACTIVE" { return fmt.Errorf("分卷已封存，不能创建新会话：%s", volumeState) }
	result, err := tx.ExecContext(ctx,
		"INSERT INTO sessions(session_uid, protocol, transport, target, config_json, started_at) VALUES(?,?,?,?,?,?) ON CONFLICT(session_uid) DO NOTHING",
		session.UID, session.Protocol, session.Transport, session.Target, session.ConfigJSON, session.StartedAt)
	if err != nil {
		return fmt.Errorf("创建会话 %s 失败：%w", session.UID, err)
	}
	if ownerUID != "" {
		inserted, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if inserted != 1 {
			return fmt.Errorf("session_uid %s 已存在", session.UID)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO session_owners(session_uid, owner_uid) VALUES (?, ?)", session.UID, ownerUID); err != nil {
			return err
		}
	}
	var protocol, transport, target, configJSON string
	var startedAt int64
	if err := tx.QueryRowContext(ctx, "SELECT protocol, transport, target, config_json, started_at FROM sessions WHERE session_uid=?", session.UID).
		Scan(&protocol, &transport, &target, &configJSON, &startedAt); err != nil {
		return err
	}
	if protocol != session.Protocol || transport != session.Transport || target != session.Target ||
		configJSON != session.ConfigJSON || startedAt != session.StartedAt {
		return fmt.Errorf("session_uid %s 已存在，但协议、目标、配置或开始时间不一致", session.UID)
	}
	return tx.Commit()
}

// EndSession marks the session row in this volume as ended. A missing row is
// reported rather than silently treating a failed session creation as success.
// SessionSnapshots returns stable session metadata and lifecycle state for volume rollover.
func (u *UnifiedDB) SessionSnapshots(ctx context.Context) ([]UnifiedSessionSnapshot, error) {
	if ctx == nil { ctx = context.Background() }
	var out []UnifiedSessionSnapshot
	err := u.WithRead(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = readSessionSnapshots(ctx, tx)
		return err
	})
	return out, err
}

type sessionSnapshotReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readSessionSnapshots(ctx context.Context, db sessionSnapshotReader) ([]UnifiedSessionSnapshot, error) {
	var hasOwners bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type='table' AND name='session_owners')").Scan(&hasOwners); err != nil {
		return nil, err
	}
	query := `SELECT s.session_uid,s.protocol,s.transport,s.target,s.config_json,
		s.started_at,COALESCE(s.ended_at,0),s.state,`
	if hasOwners {
		query += `COALESCE(o.owner_uid,'') FROM sessions s LEFT JOIN session_owners o ON o.session_uid=s.session_uid`
	} else {
		query += `'' FROM sessions s`
	}
	rows, err := db.QueryContext(ctx, query+" ORDER BY s.started_at,s.session_uid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var snapshots []UnifiedSessionSnapshot
	for rows.Next() {
		var item UnifiedSessionSnapshot
		if err := rows.Scan(&item.Session.UID, &item.Session.Protocol, &item.Session.Transport,
			&item.Session.Target, &item.Session.ConfigJSON, &item.Session.StartedAt,
			&item.EndedAt, &item.State, &item.ownerUID); err != nil {
			return nil, err
		}
		snapshots = append(snapshots, item)
	}
	return snapshots, rows.Err()
}

// RestoreSession recreates session identity in a new volume without copying
// previous-volume counters. Event statistics remain local to each volume.
func (u *UnifiedDB) RestoreSession(ctx context.Context, snapshot UnifiedSessionSnapshot) error {
	if ctx == nil { ctx = context.Background() }
	if snapshot.State == "" { snapshot.State = "OPEN" }
	switch snapshot.State {
	case "OPEN":
		if snapshot.EndedAt != 0 { return errors.New("OPEN 会话不能带 ended_at") }
	case "CLOSED", "INTERRUPTED":
		if snapshot.EndedAt <= 0 { return errors.New("已结束会话必须带 ended_at") }
	default:
		return fmt.Errorf("不支持的会话状态：%q",snapshot.State)
	}
	if err := u.ensureSession(ctx,snapshot.Session,snapshot.ownerUID); err != nil { return err }
	if snapshot.State == "OPEN" { return nil }
	u.mu.RLock()
	defer u.mu.RUnlock()
	if u.closed || u.writer == nil { return errors.New("SQLite 数据库已关闭") }
	_,err:=u.writer.ExecContext(ctx,`UPDATE sessions SET state=?,ended_at=?
		WHERE session_uid=?`,snapshot.State,snapshot.EndedAt,snapshot.Session.UID)
	return err
}

// InterruptOpenSessions marks sessions left open by a crashed process as interrupted.
func (u *UnifiedDB) InterruptOpenSessions(ctx context.Context, interruptedAt int64) error {
	if ctx == nil { ctx = context.Background() }
	if interruptedAt <= 0 { interruptedAt = time.Now().UTC().UnixMilli() }
	u.mu.RLock()
	defer u.mu.RUnlock()
	if u.closed || u.writer == nil { return errors.New("SQLite 数据库已关闭") }
	_,err:=u.writer.ExecContext(ctx,`UPDATE sessions SET state='INTERRUPTED',
		ended_at=COALESCE(ended_at,?) WHERE state='OPEN'`,interruptedAt)
	return err
}

func (u *UnifiedDB) EndSession(ctx context.Context, sessionUID string, endedAt int64) error {
	if ctx == nil { ctx = context.Background() }
	if strings.TrimSpace(sessionUID) == "" { return errors.New("session_uid 不能为空") }
	if endedAt <= 0 { return errors.New("ended_at 必须为 UTC Unix 毫秒正数") }
	u.mu.RLock()
	defer u.mu.RUnlock()
	if u.closed || u.writer == nil { return errors.New("SQLite 数据库已关闭") }
	result, err := u.writer.ExecContext(ctx,
		"UPDATE sessions SET ended_at=CASE WHEN ended_at IS NULL OR ended_at<? THEN ? ELSE ended_at END, state='CLOSED' WHERE session_uid=?",
		endedAt, endedAt, sessionUID)
	if err != nil { return err }
	affected, err := result.RowsAffected()
	if err != nil { return err }
	if affected == 0 { return sql.ErrNoRows }
	return nil
}

// RecentSessions returns deduplicated connection profiles from v1.6 session rows.
func (u *UnifiedDB) RecentSessions(ctx context.Context, limit int) ([]SessionInfo, error) {
	if ctx == nil { ctx = context.Background() }
	if limit <= 0 { limit = 20 }
	if limit > 100 { limit = 100 }
	var out []SessionInfo
	err := u.WithRead(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT protocol, target, config_json, MAX(started_at) FROM sessions GROUP BY protocol, target, config_json ORDER BY MAX(started_at) DESC LIMIT ?",
			limit)
		if err != nil { return err }
		defer rows.Close()
		for rows.Next() {
			var protocol, target, configJSON string
			var startedAt int64
			if err := rows.Scan(&protocol, &target, &configJSON, &startedAt); err != nil { return err }
			var config struct {
				Mode       string `json:"mode"`
				Parameters string `json:"parameters"`
			}
			if configJSON != "" { _ = json.Unmarshal([]byte(configJSON), &config) }
			mode := config.Mode
			if mode == "" {
				mode = protocolDisplayMode(protocol)
			}
			parameters := config.Parameters
			out = append(out, SessionInfo{
				Mode: mode, Endpoint: target, Parameters: parameters,
				StartedAt: time.UnixMilli(startedAt).UTC().Format(time.RFC3339Nano),
			})
		}
		return rows.Err()
	})
	return out, err
}

func protocolDisplayMode(protocol string) string {
	switch protocol {
	case "serial": return "串口"
	case "tcp": return "TCP"
	case "udp": return "UDP"
	case "http": return "HTTP"
	case "modbus": return "Modbus"
	case "s7": return "S7"
	case "opcua": return "OPC UA"
	default: return protocol
	}
}

func (u *UnifiedDB) Path() string { return u.path }
func (u *UnifiedDB) Profile() DBProfile { return u.profile }
func (u *UnifiedDB) VolumeID() string { return u.volumeID }
func (u *UnifiedDB) StoreUID() string { return u.storeUID }
func (u *UnifiedDB) VolumeSequence() int64 { return u.volumeSeq }

func (u *UnifiedDB) VolumeMetadata(ctx context.Context) (recorder.VolumeMetadata, error) {
	if ctx == nil { ctx = context.Background() }
	u.mu.RLock()
	defer u.mu.RUnlock()
	if u.closed || u.readers == nil { return recorder.VolumeMetadata{}, errors.New("SQLite 数据库已关闭") }
	return recorder.ReadVolumeMetadata(ctx, u.readers)
}

// Seal prevents further event/session creation after the recorder has drained.
// It is idempotent for an already sealed volume.
func (u *UnifiedDB) Seal(ctx context.Context, sealedAt int64) error {
	if ctx == nil { ctx = context.Background() }
	if sealedAt <= 0 { sealedAt = time.Now().UTC().UnixMilli() }
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed || u.writer == nil { return errors.New("SQLite 数据库已关闭") }
	result, err := u.writer.ExecContext(ctx,
		"UPDATE volume_meta SET state='SEALED', sealed_at=COALESCE(sealed_at, ?) WHERE singleton=1 AND state='ACTIVE'",
		sealedAt)
	if err != nil { return fmt.Errorf("封存 SQLite 分卷失败：%w", err) }
	affected, err := result.RowsAffected()
	if err != nil { return err }
	if affected > 0 { return nil }
	var state string
	if err := u.writer.QueryRowContext(ctx, "SELECT state FROM volume_meta WHERE singleton=1").Scan(&state); err != nil { return err }
	if state == "SEALED" { return nil }
	return fmt.Errorf("不能封存当前状态为 %s 的分卷", state)
}

func (u *UnifiedDB) SchemaVersion(ctx context.Context) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	if u.closed || u.readers == nil {
		return 0, errors.New("SQLite 数据库已关闭")
	}
	var version int
	err := u.readers.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&version)
	return version, err
}

// WithRead holds the database read lock for the full read transaction.
// Rows must be consumed and closed inside fn; no row or transaction may escape.
func (u *UnifiedDB) WithRead(ctx context.Context, fn func(*sql.Tx) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if fn == nil {
		return errors.New("只读回调不能为空")
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	if u.closed || u.readers == nil {
		return errors.New("SQLite 数据库已关闭")
	}
	readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := u.readers.BeginTx(readCtx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (u *UnifiedDB) Close() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed {
		return nil
	}
	u.closed = true
	var errs []error
	if u.readers != nil {
		if err := u.readers.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭只读连接池失败：%w", err))
		}
		u.readers = nil
	}
	if u.writer != nil {
		if err := u.writer.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭写连接池失败：%w", err))
		}
		u.writer = nil
	}
	return errors.Join(errs...)
}
