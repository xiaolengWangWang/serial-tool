package core

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"modernc.org/sqlite"
)

const UnifiedSchemaVersion = 1

type DBProfile string

const ProfileDesktop DBProfile = "desktop"

var ErrLegacyDatabase = errors.New("目标数据库是旧版 CommBox 格式；请使用独立的 v1.6 数据库文件，不能原位覆盖")

type UnifiedDB struct {
	mu      sync.RWMutex
	writer  *sql.DB
	readers *sql.DB
	path    string
	profile DBProfile
	closed  bool
}

type LegacyImportResult struct {
	Source           string
	Fingerprint      string
	SessionsImported int64
	EventsImported   int64
	AlreadyImported  bool
}

func init() {
	sqlite.StrictPragmas(true)
}

// OpenUnifiedDB opens a v1.6 desktop database. Legacy CommBox files are rejected
// before WAL is enabled; import them into a separate destination to preserve rollback.
func OpenUnifiedDB(ctx context.Context, path string) (*UnifiedDB, error) {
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
			if err := rejectLegacyDatabase(ctx, abs); err != nil {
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
	err = ensureUnifiedSchema(schemaCtx, writer)
	schemaCancel()
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("初始化 SQLite v1.6 schema 失败：%w", err)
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
	return &UnifiedDB{writer: writer, readers: readers, path: abs, profile: ProfileDesktop}, nil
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

func rejectLegacyDatabase(ctx context.Context, path string) error {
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
	var hasSessions int
	if err := db.QueryRowContext(pingCtx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='sessions'").Scan(&hasSessions); err != nil {
		return err
	}
	if hasSessions == 1 {
		columns, err := sqliteTableColumns(pingCtx, db, "sessions")
		if err != nil {
			return err
		}
		if !columns["session_uid"] {
			return ErrLegacyDatabase
		}
	}
	return nil
}

type sqliteQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func sqliteTableColumns(ctx context.Context, q sqliteQueryer, table string) (map[string]bool, error) {
	if table != "sessions" && table != "received_data" {
		return nil, fmt.Errorf("不允许检查未知表：%s", table)
	}
	rows, err := q.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := make(map[string]bool)
	for rows.Next() {
		var cid, notnull, primaryKey int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notnull, &defaultValue, &primaryKey); err != nil {
			return nil, err
		}
		columns[name] = true
	}
	return columns, rows.Err()
}

func ensureUnifiedSchema(ctx context.Context, db *sql.DB) error {
	var hasSessions int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='sessions'").Scan(&hasSessions); err != nil {
		return err
	}
	if hasSessions == 1 {
		columns, err := sqliteTableColumns(ctx, db, "sessions")
		if err != nil {
			return err
		}
		if !columns["session_uid"] {
			return ErrLegacyDatabase
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL) STRICT"); err != nil {
		return err
	}
	var version int
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&version); err != nil {
		return err
	}
	if version > UnifiedSchemaVersion {
		return fmt.Errorf("数据库 schema 版本 %d 高于当前程序支持的版本 %d", version, UnifiedSchemaVersion)
	}
	if version == 0 {
		statements := []string{
			"CREATE TABLE IF NOT EXISTS sessions (id INTEGER PRIMARY KEY, session_uid TEXT NOT NULL UNIQUE, protocol TEXT NOT NULL CHECK (protocol IN ('modbus','s7','opcua','serial','tcp','udp','http')), target TEXT NOT NULL, config_json TEXT NOT NULL DEFAULT '{}', started_at INTEGER NOT NULL, ended_at INTEGER, total_frames INTEGER NOT NULL DEFAULT 0, error_frames INTEGER NOT NULL DEFAULT 0) STRICT",
			"CREATE TABLE IF NOT EXISTS events (id INTEGER PRIMARY KEY, session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE, request_id TEXT NOT NULL DEFAULT '', direction TEXT NOT NULL CHECK (direction IN ('TX','RX','SYS')), status TEXT NOT NULL DEFAULT 'SUCCESS', created_at INTEGER NOT NULL, rtt_us INTEGER CHECK (rtt_us >= 0), payload_len INTEGER NOT NULL DEFAULT 0, summary TEXT NOT NULL DEFAULT '', meta_json TEXT NOT NULL DEFAULT '{}') STRICT",
			"CREATE TABLE IF NOT EXISTS event_payloads (event_id INTEGER PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE, raw_bytes BLOB NOT NULL) STRICT",
			"CREATE TABLE IF NOT EXISTS legacy_imports (source_path TEXT PRIMARY KEY, fingerprint TEXT NOT NULL UNIQUE, imported_at INTEGER NOT NULL, sessions_imported INTEGER NOT NULL, events_imported INTEGER NOT NULL) STRICT",
			"CREATE INDEX IF NOT EXISTS idx_sessions_proto_start ON sessions(protocol, started_at DESC)",
			"CREATE INDEX IF NOT EXISTS idx_events_sess_id ON events(session_id, id DESC)",
			"CREATE INDEX IF NOT EXISTS idx_events_created_id ON events(created_at, id)",
			"CREATE INDEX IF NOT EXISTS idx_events_sess_req ON events(session_id, request_id) WHERE request_id != ''",
			"CREATE INDEX IF NOT EXISTS idx_events_sess_err ON events(session_id, id DESC) WHERE status != 'SUCCESS'",
			"CREATE INDEX IF NOT EXISTS idx_events_sess_dir ON events(session_id, direction, id DESC)",
			"CREATE VIRTUAL TABLE IF NOT EXISTS events_fts USING fts5(summary, content='events', content_rowid='id', tokenize='unicode61')",
			"CREATE TRIGGER IF NOT EXISTS trg_events_fts_ai AFTER INSERT ON events BEGIN INSERT INTO events_fts(rowid, summary) VALUES (new.id, new.summary); END",
			"CREATE TRIGGER IF NOT EXISTS trg_events_fts_ad AFTER DELETE ON events BEGIN INSERT INTO events_fts(events_fts, rowid, summary) VALUES ('delete', old.id, old.summary); END",
			"CREATE TRIGGER IF NOT EXISTS trg_events_fts_au AFTER UPDATE OF summary ON events BEGIN INSERT INTO events_fts(events_fts, rowid, summary) VALUES ('delete', old.id, old.summary); INSERT INTO events_fts(rowid, summary) VALUES (new.id, new.summary); END",
			"CREATE TRIGGER IF NOT EXISTS trg_events_session_cnt AFTER INSERT ON events BEGIN UPDATE sessions SET total_frames = total_frames + 1, error_frames = error_frames + CASE WHEN new.status != 'SUCCESS' THEN 1 ELSE 0 END WHERE id = new.session_id; END",
			"CREATE VIEW IF NOT EXISTS v_events_readable AS SELECT e.id, s.session_uid, s.protocol, s.target, datetime(e.created_at / 1000, 'unixepoch', 'localtime') || '.' || printf('%03d', e.created_at % 1000) AS local_time, e.request_id, e.direction, e.status, e.rtt_us, e.payload_len, e.summary, e.meta_json, COALESCE(hex(p.raw_bytes), '') AS payload_hex FROM events e JOIN sessions s ON s.id = e.session_id LEFT JOIN event_payloads p ON p.event_id = e.id",
			"CREATE VIEW IF NOT EXISTS v_session_stats AS SELECT s.id AS session_id, s.session_uid, s.protocol, s.target, datetime(s.started_at / 1000, 'unixepoch', 'localtime') AS started_time, s.total_frames, s.error_frames, CASE WHEN s.total_frames > 0 THEN round(s.error_frames * 100.0 / s.total_frames, 2) ELSE 0.0 END AS error_rate_pct, round(AVG(e.rtt_us), 2) AS avg_rtt_us, MAX(e.rtt_us) AS max_rtt_us FROM sessions s LEFT JOIN events e ON e.session_id = s.id AND e.direction = 'RX' GROUP BY s.id",
			"CREATE VIEW IF NOT EXISTS v_recent_errors AS SELECT e.id, s.session_uid, s.protocol, s.target, datetime(e.created_at / 1000, 'unixepoch', 'localtime') AS local_time, e.status, e.rtt_us, e.summary FROM events e JOIN sessions s ON s.id = e.session_id WHERE e.status != 'SUCCESS' ORDER BY e.id DESC LIMIT 500",
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("执行 schema migration v1 失败：%w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)", UnifiedSchemaVersion, time.Now().UTC().UnixMilli()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version = 1"); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		var table string
		var rowID sql.NullInt64
		var parent string
		var fkID int
		if err := rows.Scan(&table, &rowID, &parent, &fkID); err != nil {
			return err
		}
		return fmt.Errorf("SQLite foreign_key_check 失败：表 %s 行 %v 引用 %s", table, rowID, parent)
	}
	return rows.Err()
}

func (u *UnifiedDB) Path() string { return u.path }
func (u *UnifiedDB) Profile() DBProfile { return u.profile }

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
	tx, err := u.readers.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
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

func legacyFileFingerprint(path string) (string, error) {
	hash := sha256.New()
	for _, suffix := range []string{"", "-wal"} {
		name := path + suffix
		info, err := os.Lstat(name)
		if os.IsNotExist(err) {
			_, _ = io.WriteString(hash, suffix+":missing\n")
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("旧数据库文件组成员不是普通文件：%s", name)
		}
		f, err := os.Open(name)
		if err != nil {
			return "", err
		}
		_, _ = fmt.Fprintf(hash, "%s:%d\n", suffix, info.Size())
		_, copyErr := io.Copy(hash, f)
		closeErr := f.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if closeErr != nil {
			return "", closeErr
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func openLegacyReadDB(ctx context.Context, path string) (*sql.DB, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("旧数据库必须是普通文件")
	}
	db, err := sql.Open("sqlite", unifiedSQLiteURI(path, "ro", false))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = db.PingContext(pingCtx)
	cancel()
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("打开旧数据库只读连接失败：%w", err)
	}
	return db, nil
}

func legacyTimeMillis(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, errors.New("时间字段为空")
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00"} {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			return parsed.UTC().UnixMilli(), nil
		}
	}
	for _, layout := range []string{"2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05"} {
		parsed, err := time.ParseInLocation(layout, value, time.Local)
		if err == nil {
			return parsed.UTC().UnixMilli(), nil
		}
	}
	return 0, fmt.Errorf("不支持的旧时间格式 %q", value)
}

func legacyProtocol(mode, transport string) string {
	m := strings.ToUpper(strings.TrimSpace(mode))
	t := strings.ToUpper(strings.TrimSpace(transport))
	switch {
	case strings.Contains(m, "HTTP") || t == "HTTP":
		return "http"
	case strings.Contains(m, "TCP") || t == "TCP":
		return "tcp"
	case strings.Contains(m, "UDP") || t == "UDP":
		return "udp"
	case strings.Contains(m, "MODBUS"):
		return "modbus"
	case strings.Contains(m, "S7"):
		return "s7"
	case strings.Contains(m, "OPCUA") || strings.Contains(m, "OPC UA"):
		return "opcua"
	default:
		return "serial"
	}
}

func legacyDirection(direction, source string) string {
	if strings.TrimSpace(source) == "断开" {
		return "SYS"
	}
	d := strings.ToUpper(strings.TrimSpace(direction))
	if d == "TX" || d == "RX" || d == "SYS" {
		return d
	}
	if d == "EVENT" {
		return "SYS"
	}
	if strings.TrimSpace(source) == "发送" || strings.Contains(source, "发送") ||
		strings.Contains(source, "NET→SERIAL") || strings.Contains(source, "SERIAL→NET") {
		return "TX"
	}
	return "RX"
}

func truncateUTF8(value string, maxBytes int) string {
	runes := []rune(value)
	for len(string(runes)) > maxBytes && len(runes) > 0 {
		runes = runes[:len(runes)-1]
	}
	return string(runes)
}

// MigrateLegacyVolume imports one closed legacy serial-data file without altering
// it. An unchanged source is idempotent; a changed source at the same path is
// rejected to prevent accidental duplicate or partial imports.
func (u *UnifiedDB) MigrateLegacyVolume(ctx context.Context, sourcePath string) (LegacyImportResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	abs, err := filepath.Abs(sourcePath)
	if err != nil {
		return LegacyImportResult{}, err
	}
	if abs == u.path {
		return LegacyImportResult{}, errors.New("不能将数据库导入到自身")
	}
	fingerprint, err := legacyFileFingerprint(abs)
	if err != nil {
		return LegacyImportResult{}, fmt.Errorf("计算旧数据库指纹失败：%w", err)
	}
	result := LegacyImportResult{Source: abs, Fingerprint: fingerprint}
	sourceDB, err := openLegacyReadDB(ctx, abs)
	if err != nil {
		return result, err
	}
	defer sourceDB.Close()
	sourceTx, err := sourceDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer sourceTx.Rollback()

	sessionColumns, err := sqliteTableColumns(ctx, sourceTx, "sessions")
	if err != nil {
		return result, fmt.Errorf("旧数据库缺少 sessions 表：%w", err)
	}
	for _, required := range []string{"id", "started_at", "mode", "endpoint", "parameters"} {
		if !sessionColumns[required] {
			return result, fmt.Errorf("旧 sessions 表缺少必要字段 %s", required)
		}
	}
	packetColumns, err := sqliteTableColumns(ctx, sourceTx, "received_data")
	if err != nil {
		return result, fmt.Errorf("旧数据库缺少 received_data 表：%w", err)
	}
	for _, required := range []string{"id", "session_id", "received_at", "source", "size_bytes", "raw_data"} {
		if !packetColumns[required] {
			return result, fmt.Errorf("旧 received_data 表缺少必要字段 %s", required)
		}
	}

	u.mu.RLock()
	defer u.mu.RUnlock()
	if u.closed || u.writer == nil {
		return result, errors.New("SQLite 数据库已关闭")
	}
	dstTx, err := u.writer.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer dstTx.Rollback()

	var priorFingerprint string
	var priorSessions, priorEvents int64
	err = dstTx.QueryRowContext(ctx, "SELECT fingerprint, sessions_imported, events_imported FROM legacy_imports WHERE source_path = ?", abs).
		Scan(&priorFingerprint, &priorSessions, &priorEvents)
	if err == nil {
		if priorFingerprint != fingerprint {
			return result, errors.New("该旧数据库在首次导入后发生变化；为避免重复或遗漏，请使用新的 v1.6 迁移目标")
		}
		result.SessionsImported, result.EventsImported, result.AlreadyImported = priorSessions, priorEvents, true
		return result, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	var priorSource string
	err = dstTx.QueryRowContext(ctx, "SELECT source_path FROM legacy_imports WHERE fingerprint = ?", fingerprint).Scan(&priorSource)
	if err == nil {
		var sessions, events int64
		if err := dstTx.QueryRowContext(ctx, "SELECT sessions_imported, events_imported FROM legacy_imports WHERE source_path = ?", priorSource).Scan(&sessions, &events); err != nil {
			return result, err
		}
		result.SessionsImported, result.EventsImported, result.AlreadyImported = sessions, events, true
		return result, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}

	sessionKeys := map[int64]string{}
	if packetColumns["session_key"] {
		rows, err := sourceTx.QueryContext(ctx, "SELECT session_id, MIN(session_key) FROM received_data WHERE session_key IS NOT NULL AND session_key != '' GROUP BY session_id")
		if err != nil {
			return result, err
		}
		for rows.Next() {
			var id int64
			var key string
			if err := rows.Scan(&id, &key); err != nil {
				rows.Close()
				return result, err
			}
			sessionKeys[id] = key
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return result, err
		}
		if err := rows.Close(); err != nil {
			return result, err
		}
	}

	sessionIDs := make(map[int64]int64)
	sessionRows, err := sourceTx.QueryContext(ctx, "SELECT id, started_at, COALESCE(ended_at, ''), mode, endpoint, parameters FROM sessions ORDER BY id")
	if err != nil {
		return result, err
	}
	for sessionRows.Next() {
		var oldID int64
		var started, ended, mode, endpoint, parameters string
		if err := sessionRows.Scan(&oldID, &started, &ended, &mode, &endpoint, &parameters); err != nil {
			sessionRows.Close()
			return result, err
		}
		startedAt, err := legacyTimeMillis(started)
		if err != nil {
			sessionRows.Close()
			return result, fmt.Errorf("旧会话 %d 开始时间无效：%w", oldID, err)
		}
		var endedAt any
		if strings.TrimSpace(ended) != "" {
			value, err := legacyTimeMillis(ended)
			if err != nil {
				sessionRows.Close()
				return result, fmt.Errorf("旧会话 %d 结束时间无效：%w", oldID, err)
			}
			endedAt = value
		}
		uid := sessionKeys[oldID]
		if uid == "" {
			uid = fmt.Sprintf("legacy:%s:%d", filepath.Base(abs), oldID)
		}
		configJSON, err := json.Marshal(map[string]string{"legacy_mode": mode, "legacy_parameters": parameters})
		if err != nil {
			sessionRows.Close()
			return result, err
		}
		_, err = dstTx.ExecContext(ctx,
			"INSERT INTO sessions(session_uid, protocol, target, config_json, started_at, ended_at) VALUES(?,?,?,?,?,?) ON CONFLICT(session_uid) DO UPDATE SET started_at=MIN(sessions.started_at, excluded.started_at), ended_at=CASE WHEN excluded.started_at >= sessions.started_at THEN excluded.ended_at ELSE sessions.ended_at END, protocol=CASE WHEN excluded.started_at >= sessions.started_at THEN excluded.protocol ELSE sessions.protocol END, target=CASE WHEN excluded.started_at >= sessions.started_at THEN excluded.target ELSE sessions.target END, config_json=CASE WHEN excluded.started_at >= sessions.started_at THEN excluded.config_json ELSE sessions.config_json END",
			uid, legacyProtocol(mode, ""), endpoint, string(configJSON), startedAt, endedAt)
		if err != nil {
			sessionRows.Close()
			return result, fmt.Errorf("导入旧会话 %d 失败：%w", oldID, err)
		}
		var newID int64
		if err := dstTx.QueryRowContext(ctx, "SELECT id FROM sessions WHERE session_uid = ?", uid).Scan(&newID); err != nil {
			sessionRows.Close()
			return result, err
		}
		sessionIDs[oldID] = newID
		result.SessionsImported++
	}
	if err := sessionRows.Err(); err != nil {
		sessionRows.Close()
		return result, err
	}
	if err := sessionRows.Close(); err != nil {
		return result, err
	}

	optional := func(name string) string {
		if packetColumns[name] {
			return "COALESCE(" + name + ", '')"
		}
		return "''"
	}
	query := "SELECT id, session_id, received_at, source, size_bytes, raw_data, " +
		optional("packet_id") + ", " + optional("direction") + ", " + optional("transport") + ", " +
		optional("connection_id") + ", " + optional("endpoint") + ", " + optional("leg") + ", " + optional("text_data") +
		" FROM received_data ORDER BY id"
	rows, err := sourceTx.QueryContext(ctx, query)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var oldEventID, oldSessionID, size int64
		var receivedAt, source, packetID, direction, transport, connectionID, endpoint, leg, textData string
		var raw []byte
		if err := rows.Scan(&oldEventID, &oldSessionID, &receivedAt, &source, &size, &raw, &packetID, &direction, &transport, &connectionID, &endpoint, &leg, &textData); err != nil {
			rows.Close()
			return result, err
		}
		sessionID, ok := sessionIDs[oldSessionID]
		if !ok {
			rows.Close()
			return result, fmt.Errorf("旧报文 %d 引用了不存在的会话 %d", oldEventID, oldSessionID)
		}
		if size < 0 || int64(len(raw)) != size {
			rows.Close()
			return result, fmt.Errorf("旧报文 %d 的 size_bytes 与 BLOB 长度不一致", oldEventID)
		}
		createdAt, err := legacyTimeMillis(receivedAt)
		if err != nil {
			rows.Close()
			return result, fmt.Errorf("旧报文 %d 时间无效：%w", oldEventID, err)
		}
		eventDirection := legacyDirection(direction, source)
		status := "SUCCESS"
		if eventDirection == "SYS" || ModbusException(analysisTransport(transport), raw) != "" {
			status = "ERROR"
		}
		summary := fmt.Sprintf("%s %s %d bytes", eventDirection, strings.ToUpper(transport), size)
		if eventDirection == "SYS" {
			summary = strings.TrimSpace(textData)
			if summary == "" {
				summary = strings.ToValidUTF8(string(raw), "�")
			}
			summary = truncateUTF8(summary, 512)
			if summary == "" {
				summary = "System event"
			}
		}
		meta, err := json.Marshal(map[string]any{
			"legacy_source": source, "transport": transport, "connection_id": connectionID,
			"endpoint": endpoint, "leg": leg, "is_utf8": utf8.Valid(raw),
		})
		if err != nil {
			rows.Close()
			return result, err
		}
		insert, err := dstTx.ExecContext(ctx,
			"INSERT INTO events(session_id, request_id, direction, status, created_at, rtt_us, payload_len, summary, meta_json) VALUES(?,?,?,?,?,NULL,?,?,?)",
			sessionID, packetID, eventDirection, status, createdAt, size, summary, string(meta))
		if err != nil {
			rows.Close()
			return result, fmt.Errorf("导入旧报文 %d 元数据失败：%w", oldEventID, err)
		}
		newEventID, err := insert.LastInsertId()
		if err != nil {
			rows.Close()
			return result, err
		}
		payload := raw
		if payload == nil {
			payload = []byte{}
		}
		if _, err := dstTx.ExecContext(ctx, "INSERT INTO event_payloads(event_id, raw_bytes) VALUES(?,?)", newEventID, payload); err != nil {
			rows.Close()
			return result, fmt.Errorf("导入旧报文 %d 原始载荷失败：%w", oldEventID, err)
		}
		result.EventsImported++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return result, err
	}
	if err := rows.Close(); err != nil {
		return result, err
	}

	currentFingerprint, err := legacyFileFingerprint(abs)
	if err != nil {
		return result, err
	}
	if currentFingerprint != fingerprint {
		return result, errors.New("迁移期间旧数据库文件发生变化；已回滚本次导入，请关闭旧程序后重试")
	}
	if _, err := dstTx.ExecContext(ctx,
		"INSERT INTO legacy_imports(source_path, fingerprint, imported_at, sessions_imported, events_imported) VALUES(?,?,?,?,?)",
		abs, fingerprint, time.Now().UTC().UnixMilli(), result.SessionsImported, result.EventsImported); err != nil {
		return result, err
	}
	if err := dstTx.Commit(); err != nil {
		return result, fmt.Errorf("提交旧数据库迁移失败：%w", err)
	}
	return result, nil
}
