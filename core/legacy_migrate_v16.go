package core

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// LegacyImportResult reports an offline, copy-only import. The legacy source is
// never modified; repeated imports of the same fingerprint are idempotent.
type LegacyImportResult struct {
	Source string
	Fingerprint string
	SessionsImported int64
	EventsImported int64
	AlreadyImported bool
}

type sqliteQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func sqliteTableColumns(ctx context.Context, q sqliteQueryer, table string) (map[string]bool, error) {
	if table != "sessions" && table != "received_data" {
		return nil, fmt.Errorf("不允许检查未知表：%s", table)
	}
	rows, err := q.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil { return nil, err }
	defer rows.Close()
	columns := make(map[string]bool)
	for rows.Next() {
		var cid, notnull, primaryKey int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notnull, &defaultValue, &primaryKey); err != nil { return nil, err }
		columns[name] = true
	}
	return columns, rows.Err()
}

func writePayloadDigest(destination interface{ Write([]byte) (int, error) }, payload []byte) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(payload)))
	_, _ = destination.Write(length[:])
	_, _ = destination.Write(payload)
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
	var sourceIntegrity string
	if err := sourceTx.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&sourceIntegrity); err != nil {
		return result, fmt.Errorf("检查旧数据库完整性失败：%w", err)
	}
	if !strings.EqualFold(sourceIntegrity, "ok") {
		return result, fmt.Errorf("旧数据库 integrity_check 失败：%s", sourceIntegrity)
	}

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
			uid = fmt.Sprintf("legacy:%s:%d", fingerprint[:16], oldID)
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
	sourcePayloadHash := sha256.New()
	var payloadBytes int64
	var firstEventID, lastEventID int64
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
		if firstEventID == 0 {
			firstEventID = newEventID
		}
		lastEventID = newEventID
		payload := raw
		if payload == nil {
			payload = []byte{}
		}
		if _, err := dstTx.ExecContext(ctx, "INSERT INTO event_payloads(event_id, raw_bytes) VALUES(?,?)", newEventID, payload); err != nil {
			rows.Close()
			return result, fmt.Errorf("导入旧报文 %d 原始载荷失败：%w", oldEventID, err)
		}
		writePayloadDigest(sourcePayloadHash, payload)
		payloadBytes += int64(len(payload))
		result.EventsImported++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return result, err
	}
	if err := rows.Close(); err != nil {
		return result, err
	}

	if _, err := dstTx.ExecContext(ctx, "INSERT INTO events_fts(events_fts) VALUES ('rebuild')"); err != nil {
		return result, fmt.Errorf("重建 FTS 索引失败：%w", err)
	}
	var targetEventCount, targetPayloadCount, targetPayloadBytes int64
	if result.EventsImported > 0 {
		if err := dstTx.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM events WHERE id BETWEEN ? AND ?", firstEventID, lastEventID).Scan(&targetEventCount); err != nil {
			return result, err
		}
		targetRows, err := dstTx.QueryContext(ctx,
			"SELECT p.raw_bytes FROM event_payloads p JOIN events e ON e.id=p.event_id WHERE e.id BETWEEN ? AND ? ORDER BY e.id",
			firstEventID, lastEventID)
		if err != nil { return result, err }
		targetHash := sha256.New()
		for targetRows.Next() {
			var payload []byte
			if err := targetRows.Scan(&payload); err != nil {
				targetRows.Close()
				return result, err
			}
			writePayloadDigest(targetHash, payload)
			targetPayloadCount++
			targetPayloadBytes += int64(len(payload))
		}
		if err := targetRows.Err(); err != nil {
			targetRows.Close()
			return result, err
		}
		if err := targetRows.Close(); err != nil { return result, err }
		sourceDigest := hex.EncodeToString(sourcePayloadHash.Sum(nil))
		targetDigest := hex.EncodeToString(targetHash.Sum(nil))
		if sourceDigest != targetDigest {
			return result, fmt.Errorf("旧报文载荷 SHA-256 不一致：source=%s target=%s", sourceDigest, targetDigest)
		}
	}
	if targetEventCount != result.EventsImported || targetPayloadCount != result.EventsImported || targetPayloadBytes != payloadBytes {
		return result, fmt.Errorf("迁移数量校验失败：events=%d/%d payloads=%d bytes=%d/%d",
			targetEventCount, result.EventsImported, targetPayloadCount, targetPayloadBytes, payloadBytes)
	}
	fkRows, err := dstTx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil { return result, err }
	if fkRows.Next() {
		fkRows.Close()
		return result, errors.New("迁移后 foreign_key_check 发现外键错误")
	}
	if err := fkRows.Err(); err != nil {
		fkRows.Close()
		return result, err
	}
	if err := fkRows.Close(); err != nil { return result, err }
	var targetIntegrity string
	if err := dstTx.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&targetIntegrity); err != nil {
		return result, err
	}
	if !strings.EqualFold(targetIntegrity, "ok") {
		return result, fmt.Errorf("迁移目标 integrity_check 失败：%s", targetIntegrity)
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
