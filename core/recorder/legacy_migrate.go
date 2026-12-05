package recorder

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type MigrationReport struct {
	VolumeID       string
	Sessions       int64
	Events         int64
	PayloadBytes   int64
	PayloadSHA256  string
	PublishedPath  string
}

type legacySession struct {
	id         int64
	startedAt  string
	endedAt    sql.NullString
	mode       string
	endpoint   string
	parameters string
}

// MigrateLegacyFile converts a closed legacy capture file into a new v1.6
// volume. The source is opened read-only and never modified. The target is
// built beside its final path, verified, checkpointed, closed, then published.
func MigrateLegacyFile(ctx context.Context, sourcePath, targetPath, volumeID string) (report MigrationReport, err error) {
	if strings.TrimSpace(volumeID) == "" {
		return report, errors.New("volumeID is required")
	}
	sourceAbs, err := filepath.Abs(sourcePath)
	if err != nil {
		return report, err
	}
	targetAbs, err := filepath.Abs(targetPath)
	if err != nil {
		return report, err
	}
	if filepath.Clean(sourceAbs) == filepath.Clean(targetAbs) {
		return report, errors.New("source and target paths must differ")
	}
	if _, err := os.Lstat(targetAbs); err == nil {
		return report, fmt.Errorf("target already exists: %s", targetAbs)
	} else if !os.IsNotExist(err) {
		return report, err
	}
	sourceInfo, err := os.Lstat(sourceAbs)
	if err != nil {
		return report, err
	}
	if !sourceInfo.Mode().IsRegular() {
		return report, errors.New("legacy source must be a regular file")
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if info, statErr := os.Stat(sourceAbs + suffix); statErr == nil && info.Size() > 0 {
			return report, fmt.Errorf("legacy source has a non-empty %s file; close and checkpoint it before migration", suffix)
		}
	}

	sourceURI := (&url.URL{Scheme: "file", Path: filepath.ToSlash(sourceAbs), RawQuery: "mode=ro"}).String()
	sourceDB, err := sql.Open("sqlite", sourceURI)
	if err != nil {
		return report, err
	}
	defer sourceDB.Close()
	sourceDB.SetMaxOpenConns(1)
	if _, err := sourceDB.ExecContext(ctx, "PRAGMA query_only=ON"); err != nil {
		return report, fmt.Errorf("set legacy source read-only: %w", err)
	}
	kind, _, err := DetectSchema(ctx, sourceDB)
	if err != nil {
		return report, err
	}
	if kind != SchemaLegacy {
		return report, fmt.Errorf("source schema is %q, want legacy", kind)
	}

	targetDir := filepath.Dir(targetAbs)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return report, err
	}
	tempFile, err := os.CreateTemp(targetDir, "."+filepath.Base(targetAbs)+".migrate-*")
	if err != nil {
		return report, err
	}
	tempPath := tempFile.Name()
	if err := tempFile.Close(); err != nil {
		_ = os.Remove(tempPath)
		return report, err
	}
	if err := os.Remove(tempPath); err != nil {
		return report, err
	}
	published := false
	defer func() {
		if !published {
			_ = os.Remove(tempPath)
			_ = os.Remove(tempPath + "-wal")
			_ = os.Remove(tempPath + "-shm")
		}
	}()

	targetDB, err := sql.Open("sqlite", tempPath)
	if err != nil {
		return report, err
	}
	targetDB.SetMaxOpenConns(1)
	if err := Migrate(ctx, targetDB); err != nil {
		_ = targetDB.Close()
		return report, fmt.Errorf("initialize target volume: %w", err)
	}

	sourceTx, err := sourceDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		_ = targetDB.Close()
		return report, err
	}
	defer sourceTx.Rollback()
	targetTx, err := targetDB.BeginTx(ctx, nil)
	if err != nil {
		_ = targetDB.Close()
		return report, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = targetTx.Rollback()
		}
	}()

	report.VolumeID = volumeID
	sessionMap := make(map[int64]int64)
	sessionRows, err := sourceTx.QueryContext(ctx, `SELECT id, started_at, ended_at, mode, endpoint, parameters FROM sessions ORDER BY id`)
	if err != nil {
		_ = targetDB.Close()
		return report, fmt.Errorf("read legacy sessions: %w", err)
	}
	sessionStmt, err := targetTx.PrepareContext(ctx, `INSERT INTO sessions(session_uid, protocol, target, config_json, started_at, ended_at) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		sessionRows.Close()
		_ = targetDB.Close()
		return report, err
	}
	for sessionRows.Next() {
		var old legacySession
		if err := sessionRows.Scan(&old.id, &old.startedAt, &old.endedAt, &old.mode, &old.endpoint, &old.parameters); err != nil {
			sessionRows.Close()
			sessionStmt.Close()
			_ = targetDB.Close()
			return report, err
		}
		startedAt, err := parseLegacyTimestamp(old.startedAt)
		if err != nil {
			sessionRows.Close()
			sessionStmt.Close()
			_ = targetDB.Close()
			return report, fmt.Errorf("legacy session %d started_at: %w", old.id, err)
		}
		var endedAt any
		if old.endedAt.Valid && old.endedAt.String != "" {
			parsed, parseErr := parseLegacyTimestamp(old.endedAt.String)
			if parseErr != nil {
				sessionRows.Close()
				sessionStmt.Close()
				_ = targetDB.Close()
				return report, fmt.Errorf("legacy session %d ended_at: %w", old.id, parseErr)
			}
			endedAt = parsed
		}
		configJSON, err := json.Marshal(map[string]string{
			"legacy_mode": old.mode,
			"parameters":  old.parameters,
		})
		if err != nil {
			sessionRows.Close()
			sessionStmt.Close()
			_ = targetDB.Close()
			return report, err
		}
		result, err := sessionStmt.ExecContext(ctx,
			legacySessionUID(volumeID, old.id),
			legacyProtocol(old.mode),
			old.endpoint,
			string(configJSON),
			startedAt,
			endedAt,
		)
		if err != nil {
			sessionRows.Close()
			sessionStmt.Close()
			_ = targetDB.Close()
			return report, fmt.Errorf("copy legacy session %d: %w", old.id, err)
		}
		newID, err := result.LastInsertId()
		if err != nil {
			sessionRows.Close()
			sessionStmt.Close()
			_ = targetDB.Close()
			return report, err
		}
		sessionMap[old.id] = newID
		report.Sessions++
	}
	if err := sessionRows.Err(); err != nil {
		sessionRows.Close()
		sessionStmt.Close()
		_ = targetDB.Close()
		return report, err
	}
	if err := sessionRows.Close(); err != nil {
		sessionStmt.Close()
		_ = targetDB.Close()
		return report, err
	}
	if err := sessionStmt.Close(); err != nil {
		_ = targetDB.Close()
		return report, err
	}

	columns, err := legacyReceivedColumns(ctx, sourceTx)
	if err != nil {
		_ = targetDB.Close()
		return report, err
	}
	for _, required := range []string{"id", "session_id", "received_at", "source", "size_bytes", "raw_data"} {
		if !columns[required] {
			_ = targetDB.Close()
			return report, fmt.Errorf("legacy received_data is missing required column %q", required)
		}
	}
	optional := func(name, fallback string) string {
		if columns[name] {
			return "COALESCE(" + name + ", " + fallback + ")"
		}
		return fallback
	}
	query := fmt.Sprintf(`SELECT id, session_id, received_at, source, size_bytes, raw_data,
		%s, %s, %s, %s, %s, %s, %s, %s
		FROM received_data ORDER BY id`,
		optional("text_data", "''"),
		optional("is_utf8", "1"),
		optional("packet_id", "''"),
		optional("direction", "''"),
		optional("transport", "''"),
		optional("connection_id", "''"),
		optional("endpoint", "''"),
		optional("leg", "''"),
	)
	// session_key is stored separately because it identifies the old in-memory capture epoch.
	query = strings.Replace(query, "FROM received_data ORDER BY id", ", "+optional("session_key", "''")+" FROM received_data ORDER BY id", 1)
	eventRows, err := sourceTx.QueryContext(ctx, query)
	if err != nil {
		_ = targetDB.Close()
		return report, fmt.Errorf("read legacy events: %w", err)
	}
	eventStmt, err := targetTx.PrepareContext(ctx, `INSERT INTO events(session_id, request_id, direction, status, created_at, rtt_us, payload_len, summary, meta_json) VALUES (?, ?, ?, ?, ?, NULL, ?, ?, ?)`)
	if err != nil {
		eventRows.Close()
		_ = targetDB.Close()
		return report, err
	}
	payloadStmt, err := targetTx.PrepareContext(ctx, `INSERT INTO event_payloads(event_id, raw_bytes) VALUES (?, ?)`)
	if err != nil {
		eventRows.Close()
		eventStmt.Close()
		_ = targetDB.Close()
		return report, err
	}
	sourceHash := sha256.New()
	for eventRows.Next() {
		var oldID, oldSessionID, sizeBytes int64
		var receivedAt, source, textData, packetID, direction, transport, connectionID, endpoint, leg, sessionKey string
		var raw []byte
		var isUTF8 int
		if err := eventRows.Scan(&oldID, &oldSessionID, &receivedAt, &source, &sizeBytes, &raw,
			&textData, &isUTF8, &packetID, &direction, &transport, &connectionID, &endpoint, &leg, &sessionKey); err != nil {
			eventRows.Close()
			eventStmt.Close()
			payloadStmt.Close()
			_ = targetDB.Close()
			return report, err
		}
		sessionID, ok := sessionMap[oldSessionID]
		if !ok {
			eventRows.Close()
			eventStmt.Close()
			payloadStmt.Close()
			_ = targetDB.Close()
			return report, fmt.Errorf("legacy event %d references missing session %d", oldID, oldSessionID)
		}
		createdAt, err := parseLegacyTimestamp(receivedAt)
		if err != nil {
			eventRows.Close()
			eventStmt.Close()
			payloadStmt.Close()
			_ = targetDB.Close()
			return report, fmt.Errorf("legacy event %d timestamp: %w", oldID, err)
		}
		if sizeBytes != int64(len(raw)) {
			eventRows.Close()
			eventStmt.Close()
			payloadStmt.Close()
			_ = targetDB.Close()
			return report, fmt.Errorf("legacy event %d size_bytes=%d but raw_data has %d bytes", oldID, sizeBytes, len(raw))
		}
		eventDirection := legacyDirection(direction, source)
		status := "SUCCESS"
		if eventDirection == "SYS" {
			status = "ERROR"
		}
		meta, err := json.Marshal(map[string]any{
			"legacy_source": source,
			"transport": transport,
			"connection_id": connectionID,
			"endpoint": endpoint,
			"leg": leg,
			"session_key": sessionKey,
			"is_utf8": isUTF8 == 1,
		})
		if err != nil {
			eventRows.Close()
			eventStmt.Close()
			payloadStmt.Close()
			_ = targetDB.Close()
			return report, err
		}
		if textData == "" && isUTF8 == 1 {
			textData = string(raw)
		}
		result, err := eventStmt.ExecContext(ctx, sessionID, packetID, eventDirection, status, createdAt, len(raw), textData, string(meta))
		if err != nil {
			eventRows.Close()
			eventStmt.Close()
			payloadStmt.Close()
			_ = targetDB.Close()
			return report, fmt.Errorf("copy legacy event %d: %w", oldID, err)
		}
		newEventID, err := result.LastInsertId()
		if err != nil {
			eventRows.Close()
			eventStmt.Close()
			payloadStmt.Close()
			_ = targetDB.Close()
			return report, err
		}
		if _, err := payloadStmt.ExecContext(ctx, newEventID, raw); err != nil {
			eventRows.Close()
			eventStmt.Close()
			payloadStmt.Close()
			_ = targetDB.Close()
			return report, fmt.Errorf("copy legacy payload %d: %w", oldID, err)
		}
		writePayloadDigest(sourceHash, raw)
		report.Events++
		report.PayloadBytes += int64(len(raw))
	}
	if err := eventRows.Err(); err != nil {
		eventRows.Close()
		eventStmt.Close()
		payloadStmt.Close()
		_ = targetDB.Close()
		return report, err
	}
	if err := eventRows.Close(); err != nil {
		eventStmt.Close()
		payloadStmt.Close()
		_ = targetDB.Close()
		return report, err
	}
	if err := eventStmt.Close(); err != nil {
		payloadStmt.Close()
		_ = targetDB.Close()
		return report, err
	}
	if err := payloadStmt.Close(); err != nil {
		_ = targetDB.Close()
		return report, err
	}
	if _, err := targetTx.ExecContext(ctx, `INSERT INTO events_fts(events_fts) VALUES ('rebuild')`); err != nil {
		_ = targetDB.Close()
		return report, fmt.Errorf("rebuild FTS index: %w", err)
	}
	if err := targetTx.Commit(); err != nil {
		_ = targetDB.Close()
		return report, fmt.Errorf("commit migrated volume: %w", err)
	}
	committed = true

	var targetEvents, targetPayloads, targetPayloadBytes int64
	if err := targetDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM events`).Scan(&targetEvents); err != nil {
		_ = targetDB.Close()
		return report, err
	}
	if err := targetDB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(length(raw_bytes)), 0) FROM event_payloads`).Scan(&targetPayloads, &targetPayloadBytes); err != nil {
		_ = targetDB.Close()
		return report, err
	}
	if targetEvents != report.Events || targetPayloads != report.Events || targetPayloadBytes != report.PayloadBytes {
		_ = targetDB.Close()
		return report, fmt.Errorf("migration count mismatch: events=%d/%d payloads=%d bytes=%d/%d",
			targetEvents, report.Events, targetPayloads, targetPayloadBytes, report.PayloadBytes)
	}
	var targetHash hash.Hash = sha256.New()
	payloadRows, err := targetDB.QueryContext(ctx, `SELECT raw_bytes FROM event_payloads ORDER BY event_id`)
	if err != nil {
		_ = targetDB.Close()
		return report, err
	}
	for payloadRows.Next() {
		var raw []byte
		if err := payloadRows.Scan(&raw); err != nil {
			payloadRows.Close()
			_ = targetDB.Close()
			return report, err
		}
		writePayloadDigest(targetHash, raw)
	}
	if err := payloadRows.Err(); err != nil {
		payloadRows.Close()
		_ = targetDB.Close()
		return report, err
	}
	if err := payloadRows.Close(); err != nil {
		_ = targetDB.Close()
		return report, err
	}
	sourceDigest := hex.EncodeToString(sourceHash.Sum(nil))
	targetDigest := hex.EncodeToString(targetHash.Sum(nil))
	if sourceDigest != targetDigest {
		_ = targetDB.Close()
		return report, fmt.Errorf("payload SHA-256 mismatch: source=%s target=%s", sourceDigest, targetDigest)
	}
	report.PayloadSHA256 = sourceDigest

	var integrity string
	if err := targetDB.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		_ = targetDB.Close()
		return report, err
	}
	if !strings.EqualFold(integrity, "ok") {
		_ = targetDB.Close()
		return report, fmt.Errorf("target integrity_check: %s", integrity)
	}
	if err := validateUnifiedSchema(ctx, targetDB); err != nil {
		_ = targetDB.Close()
		return report, err
	}
	var busy, logFrames, checkpointed int
	if err := targetDB.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logFrames, &checkpointed); err != nil {
		_ = targetDB.Close()
		return report, fmt.Errorf("checkpoint migrated volume: %w", err)
	}
	if busy != 0 {
		_ = targetDB.Close()
		return report, fmt.Errorf("checkpoint migrated volume is busy: busy=%d log=%d checkpointed=%d", busy, logFrames, checkpointed)
	}
	if err := targetDB.Close(); err != nil {
		return report, fmt.Errorf("close migrated volume: %w", err)
	}
	if info, statErr := os.Stat(tempPath + "-wal"); statErr == nil && info.Size() > 0 {
		return report, errors.New("target WAL is not empty after checkpoint")
	}
	_ = os.Remove(tempPath + "-wal")
	_ = os.Remove(tempPath + "-shm")
	if err := os.Link(tempPath, targetAbs); err != nil {
		return report, fmt.Errorf("publish migrated volume without overwriting an existing file: %w", err)
	}
	if err := os.Remove(tempPath); err != nil {
		_ = os.Remove(targetAbs)
		return report, err
	}
	published = true
	report.PublishedPath = targetAbs
	return report, nil
}

func legacyReceivedColumns(ctx context.Context, tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(received_data)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := make(map[string]bool)
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primaryKey); err != nil {
			return nil, err
		}
		columns[name] = true
	}
	return columns, rows.Err()
}

func parseLegacyTimestamp(value string) (int64, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return 0, fmt.Errorf("unsupported timestamp %q: %w", value, err)
	}
	return parsed.UTC().UnixMilli(), nil
}

func legacySessionUID(volumeID string, oldSessionID int64) string {
	sum := sha256.Sum256([]byte(volumeID + "\x00" + strconv.FormatInt(oldSessionID, 10)))
	return "legacy-" + hex.EncodeToString(sum[:16])
}

func legacyProtocol(mode string) string {
	upper := strings.ToUpper(mode)
	switch {
	case strings.Contains(upper, "HTTP"):
		return "http"
	case strings.Contains(upper, "UDP"):
		return "udp"
	case strings.Contains(upper, "TCP"):
		return "tcp"
	case strings.Contains(upper, "OPC"):
		return "opcua"
	case strings.Contains(upper, "S7"):
		return "s7"
	case strings.Contains(upper, "MODBUS"):
		return "modbus"
	default:
		return "serial"
	}
}

func legacyDirection(direction, source string) string {
	switch strings.ToUpper(strings.TrimSpace(direction)) {
	case "TX":
		return "TX"
	case "RX":
		return "RX"
	case "SYS", "EVENT":
		return "SYS"
	}
	if source == "断开" {
		return "SYS"
	}
	if source == "发送" || strings.Contains(source, "发送") || source == "NET→SERIAL" || source == "SERIAL→NET" {
		return "TX"
	}
	return "RX"
}

func writePayloadDigest(destination hash.Hash, raw []byte) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(raw)))
	_, _ = destination.Write(length[:])
	_, _ = destination.Write(raw)
}
