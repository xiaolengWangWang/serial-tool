package core

import (
	"context"
	"database/sql"
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

type sqlExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func ensureDir(dir string) error { return os.MkdirAll(dir, 0o755) }
func joinPath(dir, name string) string { return filepath.Join(dir, name) }

func openSQLite(path string, readOnly bool, maxOpen, maxIdle int) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uriPath := filepath.ToSlash(absolute)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "temp_store(MEMORY)")
	if readOnly {
		q.Set("mode", "ro")
		q.Add("_pragma", "query_only(1)")
		q.Add("_pragma", "cache_size(-8000)")
	} else {
		q.Add("_pragma", "synchronous(NORMAL)")
		q.Add("_pragma", "cache_size(-16000)")
	}
	uri := url.URL{Scheme: "file", Path: uriPath, RawQuery: q.Encode()}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	if maxOpen < 1 {
		maxOpen = 1
	}
	if maxIdle < 0 {
		maxIdle = 0
	}
	if maxIdle > maxOpen {
		maxIdle = maxOpen
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(5 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if !readOnly {
		var mode string
		if err := db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
			_ = db.Close()
			return nil, err
		}
		if !strings.EqualFold(mode, "wal") {
			_ = db.Close()
			return nil, fmt.Errorf("SQLite WAL 初始化失败，实际 journal_mode=%q", mode)
		}
		if _, err := db.ExecContext(ctx, "PRAGMA synchronous=NORMAL; PRAGMA foreign_keys=ON"); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	return db, nil
}

func openVolume(path string) (*sql.DB, *sql.DB, error) {
	if err := prepareVolume(path); err != nil {
		return nil, nil, err
	}
	writer, err := openSQLite(path, false, 1, 1)
	if err != nil {
		return nil, nil, err
	}
	readMax := min(4, runtime.NumCPU())
	if readMax < 1 {
		readMax = 1
	}
	readers, err := openSQLite(path, true, readMax, min(2, readMax))
	if err != nil {
		_ = writer.Close()
		return nil, nil, err
	}
	return writer, readers, nil
}

func prepareVolume(path string) error {
	if err := ensureDir(filepath.Dir(path)); err != nil {
		return err
	}
	_, statErr := os.Stat(path)
	if os.IsNotExist(statErr) {
		db, err := openSQLite(path, false, 1, 1)
		if err != nil {
			return err
		}
		err = createUnifiedSchema(db)
		closeErr := db.Close()
		if err != nil {
			return err
		}
		return closeErr
	}
	if statErr != nil {
		return statErr
	}

	db, err := openSQLite(path, false, 1, 1)
	if err != nil {
		return err
	}
	hasSessions, err := hasTable(db, "sessions")
	if err != nil {
		_ = db.Close()
		return err
	}
	if !hasSessions {
		err = createUnifiedSchema(db)
		closeErr := db.Close()
		if err != nil {
			return err
		}
		return closeErr
	}
	hasUID, err := hasColumn(db, "sessions", "session_uid")
	if err != nil {
		_ = db.Close()
		return err
	}
	if hasUID {
		err = createUnifiedSchema(db)
		closeErr := db.Close()
		if err != nil {
			return err
		}
		return closeErr
	}
	return migrateLegacyVolume(db, path)
}

func hasTable(db *sql.DB, name string) (bool, error) {
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&count)
	return count > 0, err
}

func hasColumn(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query("PRAGMA table_info(" + quoteIdentifier(table) + ")")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notnull, &defaultValue, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, rows.Err()
		}
	}
	return false, rows.Err()
}

func quoteIdentifier(name string) string {
	return "\"" + strings.ReplaceAll(name, "\"", "\"\"") + "\""
}

func migrateLegacyVolume(source *sql.DB, path string) error {
	var busy, logFrames, checkpointed int
	if err := source.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed); err != nil {
		_ = source.Close()
		return fmt.Errorf("旧库 WAL 检查点失败，保留原数据库：%w", err)
	}
	if busy != 0 {
		_ = source.Close()
		return fmt.Errorf("旧库仍有外部读者，WAL 检查点受阻(busy=%d)，保留原数据库", busy)
	}
	temp := path + ".v1.6-migrate.tmp"
	_ = os.Remove(temp)
	if _, err := source.Exec("VACUUM INTO ?", temp); err != nil {
		_ = source.Close()
		return fmt.Errorf("旧库一致性快照失败：%w", err)
	}
	if err := source.Close(); err != nil {
		_ = os.Remove(temp)
		return err
	}
	migrated, err := openSQLite(temp, false, 1, 1)
	if err != nil {
		_ = os.Remove(temp)
		return err
	}
	if err := migrateLegacySnapshot(migrated, filepath.Base(path)); err != nil {
		_ = migrated.Close()
		_ = os.Remove(temp)
		return err
	}
	if err := verifyDatabase(migrated); err != nil {
		_ = migrated.Close()
		_ = os.Remove(temp)
		return err
	}
	if _, err := migrated.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		_ = migrated.Close()
		_ = os.Remove(temp)
		return err
	}
	if err := migrated.Close(); err != nil {
		_ = os.Remove(temp)
		return err
	}
	backup := path + ".pre-v1.6-" + time.Now().UTC().Format("20060102T150405.000000000") + ".bak"
	if err := os.Rename(path, backup); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("保留旧库备份失败：%w", err)
	}
	_ = os.Remove(path + "-wal")
	_ = os.Remove(path + "-shm")
	if err := os.Rename(temp, path); err != nil {
		_ = os.Rename(backup, path)
		_ = os.Remove(temp)
		return fmt.Errorf("发布迁移数据库失败，已尝试回滚旧库：%w", err)
	}
	return nil
}

func migrateLegacySnapshot(db *sql.DB, volumeName string) error {
	hasReceived, err := hasTable(db, "received_data")
	if err != nil {
		return err
	}
	if _, err := db.Exec("ALTER TABLE sessions RENAME TO legacy_sessions"); err != nil {
		return fmt.Errorf("保留旧会话表失败：%w", err)
	}
	if hasReceived {
		if _, err := db.Exec("ALTER TABLE received_data RENAME TO legacy_received_data"); err != nil {
			return fmt.Errorf("保留旧报文表失败：%w", err)
		}
	}
	if err := createUnifiedSchema(db); err != nil {
		return err
	}
	hash := shortVolumeHash(volumeName)
	sessionSQL := `INSERT INTO sessions(id, session_uid, protocol, target, config_json, started_at, ended_at, mode, endpoint, parameters)
		SELECT id, 'legacy-` + hash + `-' || id,
			CASE WHEN upper(mode) LIKE '%TCP%' THEN 'tcp'
			     WHEN upper(mode) LIKE '%UDP%' THEN 'udp'
			     WHEN upper(mode) LIKE '%HTTP%' THEN 'http'
			     WHEN upper(mode) LIKE '%OPCUA%' THEN 'opcua'
			     WHEN upper(mode) LIKE '%S7%' THEN 's7'
			     WHEN upper(mode) LIKE '%MODBUS%' THEN 'modbus'
			     ELSE 'serial' END,
			COALESCE(endpoint,''), json_object('mode',COALESCE(mode,''),'endpoint',COALESCE(endpoint,''),'parameters',COALESCE(parameters,'')),
			COALESCE(CAST((julianday(started_at)-2440587.5)*86400000 AS INTEGER),0),
			CASE WHEN ended_at IS NULL OR ended_at='' THEN NULL ELSE CAST((julianday(ended_at)-2440587.5)*86400000 AS INTEGER) END,
			COALESCE(mode,''), COALESCE(endpoint,''), COALESCE(parameters,'')
		FROM legacy_sessions ORDER BY id`
	if _, err := db.Exec(sessionSQL); err != nil {
		return fmt.Errorf("迁移旧会话失败：%w", err)
	}
	if hasReceived {
		columns, err := tableColumns(db, "legacy_received_data")
		if err != nil {
			return err
		}
		expr := func(name, fallback string) string {
			if columns[name] {
				return "COALESCE(" + name + "," + fallback + ")"
			}
			return fallback
		}
		source := expr("source", "''")
		receivedAt := expr("received_at", "''")
		sizeBytes := expr("size_bytes", "length(raw_data)")
		packetID := expr("packet_id", "''")
		direction := expr("direction", "''")
		transport := expr("transport", "''")
		connectionID := expr("connection_id", "''")
		endpoint := expr("endpoint", "''")
		leg := expr("leg", "''")
		sessionKey := expr("session_key", "''")
		textData := expr("text_data", "''")
		isUTF8 := expr("is_utf8", "1")
		eventSQL := `INSERT INTO events(id, session_id, request_id, direction, status, created_at, rtt_us, payload_len, summary, meta_json)
			SELECT id, session_id, ` + packetID + `,
			CASE WHEN ` + direction + ` IN ('TX','RX','SYS') THEN ` + direction + `
			     WHEN ` + source + `='断开' THEN 'SYS'
			     WHEN ` + source + ` IN ('发送','NET→SERIAL','SERIAL→NET') OR ` + source + ` GLOB '虚拟串口 #[0-9]* 发送' THEN 'TX'
			     ELSE 'RX' END,
			CASE WHEN ` + source + `='断开' THEN 'ERROR' ELSE 'SUCCESS' END,
			COALESCE(CAST((julianday(` + receivedAt + `)-2440587.5)*86400000 AS INTEGER),0),
			NULL, COALESCE(` + sizeBytes + `,0), ` + source + `,
			json_object('source',` + source + `,'text_data',` + textData + `,'is_utf8',` + isUTF8 + `,
				'packet_id',` + packetID + `,'direction',` + direction + `,'transport',` + transport + `,
				'connection_id',` + connectionID + `,'endpoint',` + endpoint + `,'leg',` + leg + `,'session_key',` + sessionKey + `)
			FROM legacy_received_data ORDER BY id`
		if _, err := db.Exec(eventSQL); err != nil {
			return fmt.Errorf("迁移旧报文记录失败：%w", err)
		}
		if _, err := db.Exec("INSERT INTO event_payloads(event_id, raw_bytes) SELECT id, COALESCE(raw_data,x'') FROM legacy_received_data"); err != nil {
			return fmt.Errorf("迁移旧报文载荷失败：%w", err)
		}
		if _, err := db.Exec("DROP TABLE legacy_received_data"); err != nil {
			return err
		}
	}
	if _, err := db.Exec("DROP TABLE legacy_sessions"); err != nil {
		return err
	}
	return nil
}

func tableColumns(db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.Query("PRAGMA table_info(" + quoteIdentifier(table) + ")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := make(map[string]bool)
	for rows.Next() {
		var cid, notnull, pk int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notnull, &defaultValue, &pk); err != nil {
			return nil, err
		}
		columns[name] = true
	}
	return columns, rows.Err()
}

func createUnifiedSchema(db sqlExecer) error {
	_, err := db.Exec(`
CREATE TABLE IF NOT EXISTS schema_migrations (
	version INTEGER PRIMARY KEY,
	applied_at INTEGER NOT NULL
) STRICT;

CREATE TABLE IF NOT EXISTS sessions (
	id INTEGER PRIMARY KEY,
	session_uid TEXT NOT NULL UNIQUE,
	protocol TEXT NOT NULL CHECK(protocol IN ('modbus','s7','opcua','serial','tcp','udp','http')),
	target TEXT NOT NULL,
	config_json TEXT NOT NULL DEFAULT '{}',
	started_at INTEGER NOT NULL,
	ended_at INTEGER,
	total_frames INTEGER NOT NULL DEFAULT 0,
	error_frames INTEGER NOT NULL DEFAULT 0,
	mode TEXT NOT NULL DEFAULT '',
	endpoint TEXT NOT NULL DEFAULT '',
	parameters TEXT NOT NULL DEFAULT ''
) STRICT;

CREATE TABLE IF NOT EXISTS events (
	id INTEGER PRIMARY KEY,
	session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	request_id TEXT NOT NULL DEFAULT '',
	direction TEXT NOT NULL CHECK(direction IN ('TX','RX','SYS')),
	status TEXT NOT NULL DEFAULT 'SUCCESS',
	created_at INTEGER NOT NULL,
	rtt_us INTEGER CHECK(rtt_us >= 0),
	payload_len INTEGER NOT NULL DEFAULT 0,
	summary TEXT NOT NULL DEFAULT '',
	meta_json TEXT NOT NULL DEFAULT '{}'
) STRICT;

CREATE TABLE IF NOT EXISTS event_payloads (
	event_id INTEGER PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE,
	raw_bytes BLOB NOT NULL
) STRICT;

CREATE INDEX IF NOT EXISTS idx_sessions_proto_start ON sessions(protocol, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_events_sess_id ON events(session_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_events_created_id ON events(created_at, id);
CREATE INDEX IF NOT EXISTS idx_events_sess_req ON events(session_id, request_id) WHERE request_id <> '';
CREATE INDEX IF NOT EXISTS idx_events_sess_err ON events(session_id, id DESC) WHERE status <> 'SUCCESS';
CREATE INDEX IF NOT EXISTS idx_events_sess_dir ON events(session_id, direction, id DESC);

CREATE VIRTUAL TABLE IF NOT EXISTS events_fts USING fts5(
	summary, content='events', content_rowid='id', tokenize='unicode61'
);

CREATE TRIGGER IF NOT EXISTS trg_events_fts_ai AFTER INSERT ON events BEGIN
	INSERT INTO events_fts(rowid, summary) VALUES(new.id, new.summary);
END;
CREATE TRIGGER IF NOT EXISTS trg_events_fts_ad AFTER DELETE ON events BEGIN
	INSERT INTO events_fts(events_fts, rowid, summary) VALUES('delete', old.id, old.summary);
END;
CREATE TRIGGER IF NOT EXISTS trg_events_fts_au AFTER UPDATE OF summary ON events BEGIN
	INSERT INTO events_fts(events_fts, rowid, summary) VALUES('delete', old.id, old.summary);
	INSERT INTO events_fts(rowid, summary) VALUES(new.id, new.summary);
END;
CREATE TRIGGER IF NOT EXISTS trg_events_session_cnt AFTER INSERT ON events BEGIN
	UPDATE sessions SET total_frames=total_frames+1,
		error_frames=error_frames+CASE WHEN new.status <> 'SUCCESS' THEN 1 ELSE 0 END
	WHERE id=new.session_id;
END;

CREATE VIEW IF NOT EXISTS v_events_readable AS
SELECT e.id, s.session_uid, s.protocol, s.target,
	datetime(e.created_at/1000,'unixepoch','localtime') || '.' || printf('%03d',e.created_at%1000) AS local_time,
	e.request_id, e.direction, e.status, e.rtt_us, e.payload_len, e.summary, e.meta_json,
	COALESCE(hex(p.raw_bytes),'') AS payload_hex
FROM events e JOIN sessions s ON s.id=e.session_id
LEFT JOIN event_payloads p ON p.event_id=e.id;

CREATE VIEW IF NOT EXISTS v_session_stats AS
SELECT s.id AS session_id, s.session_uid, s.protocol, s.target,
	datetime(s.started_at/1000,'unixepoch','localtime') AS started_time,
	s.total_frames, s.error_frames,
	CASE WHEN s.total_frames>0 THEN round(s.error_frames*100.0/s.total_frames,2) ELSE 0.0 END AS error_rate_pct,
	round(AVG(CASE WHEN e.direction='RX' THEN e.rtt_us END),2) AS avg_rtt_us,
	MAX(CASE WHEN e.direction='RX' THEN e.rtt_us END) AS max_rtt_us
FROM sessions s LEFT JOIN events e ON e.session_id=s.id
GROUP BY s.id;

CREATE VIEW IF NOT EXISTS v_recent_errors AS
SELECT e.id, s.session_uid, s.protocol, s.target,
	datetime(e.created_at/1000,'unixepoch','localtime') AS local_time,
	e.status, e.rtt_us, e.summary
FROM events e JOIN sessions s ON s.id=e.session_id
WHERE e.status <> 'SUCCESS'
ORDER BY e.id DESC LIMIT 500;

CREATE VIEW IF NOT EXISTS received_data AS
SELECT e.id, e.session_id,
	strftime('%Y-%m-%dT%H:%M:%fZ',e.created_at/1000.0,'unixepoch') AS received_at,
	COALESCE(json_extract(e.meta_json,'$.source'),'') AS source,
	e.payload_len AS size_bytes, p.raw_bytes AS raw_data,
	COALESCE(json_extract(e.meta_json,'$.text_data'),'') AS text_data,
	COALESCE(json_extract(e.meta_json,'$.is_utf8'),1) AS is_utf8,
	COALESCE(json_extract(e.meta_json,'$.packet_id'),e.request_id,'') AS packet_id,
	e.direction AS direction,
	COALESCE(json_extract(e.meta_json,'$.transport'),'') AS transport,
	COALESCE(json_extract(e.meta_json,'$.connection_id'),'') AS connection_id,
	COALESCE(json_extract(e.meta_json,'$.endpoint'),'') AS endpoint,
	COALESCE(json_extract(e.meta_json,'$.leg'),'') AS leg,
	COALESCE(json_extract(e.meta_json,'$.session_key'),'') AS session_key
FROM events e LEFT JOIN event_payloads p ON p.event_id=e.id;

CREATE TRIGGER IF NOT EXISTS trg_received_data_insert INSTEAD OF INSERT ON received_data BEGIN
	INSERT INTO events(session_id,request_id,direction,status,created_at,rtt_us,payload_len,summary,meta_json)
	VALUES(NEW.session_id,COALESCE(NEW.packet_id,''),
		CASE WHEN NEW.source='断开' THEN 'SYS'
		     WHEN NEW.direction IN ('TX','RX','SYS') THEN NEW.direction
		     WHEN NEW.source IN ('发送','NET→SERIAL','SERIAL→NET') OR NEW.source GLOB '虚拟串口 #[0-9]* 发送' THEN 'TX'
		     ELSE 'RX' END,
		CASE WHEN NEW.source='断开' THEN 'ERROR' ELSE 'SUCCESS' END,
		COALESCE(CAST((julianday(NEW.received_at)-2440587.5)*86400000 AS INTEGER),CAST(strftime('%s','now') AS INTEGER)*1000),
		NULL,COALESCE(NEW.size_bytes,length(NEW.raw_data),0),COALESCE(NEW.source,''),
		json_object('source',COALESCE(NEW.source,''),'text_data',COALESCE(NEW.text_data,''),
			'is_utf8',COALESCE(NEW.is_utf8,1),'packet_id',COALESCE(NEW.packet_id,''),
			'direction',COALESCE(NEW.direction,''),'transport',COALESCE(NEW.transport,''),
			'connection_id',COALESCE(NEW.connection_id,''),'endpoint',COALESCE(NEW.endpoint,''),
			'leg',COALESCE(NEW.leg,''),'session_key',COALESCE(NEW.session_key,'')));
	INSERT INTO event_payloads(event_id,raw_bytes) VALUES(last_insert_rowid(),COALESCE(NEW.raw_data,x''));
END;

CREATE TRIGGER IF NOT EXISTS trg_received_data_update INSTEAD OF UPDATE ON received_data BEGIN
	UPDATE events SET payload_len=COALESCE(NEW.size_bytes,length(NEW.raw_data),payload_len),
		summary=COALESCE(NEW.source,summary),
		meta_json=json_set(meta_json,'$.source',COALESCE(NEW.source,''),'$.text_data',COALESCE(NEW.text_data,''),
			'$.is_utf8',COALESCE(NEW.is_utf8,1))
	WHERE id=OLD.id;
	UPDATE event_payloads SET raw_bytes=COALESCE(NEW.raw_data,x'') WHERE event_id=OLD.id;
END;

CREATE TRIGGER IF NOT EXISTS trg_received_data_delete INSTEAD OF DELETE ON received_data BEGIN
	DELETE FROM events WHERE id=OLD.id;
END;

INSERT OR IGNORE INTO schema_migrations(version,applied_at) VALUES(160,CAST(strftime('%s','now') AS INTEGER)*1000);
`)
	return err
}

func verifyDatabase(db *sql.DB) error {
	var result string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("SQLite integrity_check 失败：%s", result)
	}
	rows, err := db.Query("PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		var table string
		var rowID any
		var parent string
		var fk int
		if err := rows.Scan(&table, &rowID, &parent, &fk); err != nil {
			return err
		}
		return fmt.Errorf("SQLite foreign_key_check 失败：table=%s row=%v parent=%s fk=%d", table, rowID, parent, fk)
	}
	return rows.Err()
}

func shortVolumeHash(name string) string {
	sum := sha256.Sum256([]byte(name))
	return fmt.Sprintf("%x", sum[:6])
}

func fileDate(path string) string {
	base := filepath.Base(path)
	if !strings.HasPrefix(base, "serial-data-") {
		return ""
	}
	rest := strings.TrimPrefix(base, "serial-data-")
	if len(rest) < 8 {
		return ""
	}
	return rest[:8]
}

func fileIndex(path string) int {
	base := strings.TrimSuffix(filepath.Base(path), ".sqlite3")
	i := strings.LastIndex(base, "-")
	if i < 0 {
		return 1
	}
	n, err := strconv.Atoi(base[i+1:])
	if err != nil {
		return 1
	}
	return n
}

func listVolumeFiles(dir string) ([]string, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "serial-data-*.sqlite3"))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	return matches, nil
}
