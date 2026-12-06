package recorder

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// CurrentSchemaVersion is intentionally incompatible with the earlier v1.6
// development schema. No in-place upgrade or legacy import is supported.
const CurrentSchemaVersion = 2

const StoreFormatID = "commbox-event-volume"

type SchemaKind string

const (
	SchemaUnknown    SchemaKind = "unknown"
	SchemaUnified    SchemaKind = "unified"
	SchemaIncomplete SchemaKind = "incomplete"
)

var (
	ErrUnsupportedSchema = errors.New("unsupported SQLite schema; a new v1.6 event volume is required")
	ErrFutureSchema      = errors.New("database schema version is newer than this application")
)

type VolumeIdentity struct {
	StoreUID         string
	VolumeID         string
	Sequence         int64
	PreviousVolumeID string
	AppVersion       string
}

type VolumeMetadata struct {
	StoreUID         string
	VolumeID         string
	Sequence         int64
	PreviousVolumeID string
	State            string
	CreatedAt        int64
	SealedAt         sql.NullInt64
	AppVersion       string
	EventCount       int64
	PayloadBytes     int64
}

var schemaDDL = []string{
	`CREATE TABLE volume_meta (
		singleton          INTEGER PRIMARY KEY CHECK (singleton = 1),
		format_id          TEXT    NOT NULL CHECK (format_id = 'commbox-event-volume'),
		store_uid          TEXT    NOT NULL,
		volume_id          TEXT    NOT NULL UNIQUE,
		sequence_no        INTEGER NOT NULL CHECK (sequence_no >= 1),
		previous_volume_id TEXT,
		state              TEXT    NOT NULL CHECK (state IN ('ACTIVE','SEALED','ARCHIVED')),
		created_at         INTEGER NOT NULL,
		sealed_at          INTEGER,
		app_version        TEXT    NOT NULL DEFAULT '',
		event_count        INTEGER NOT NULL DEFAULT 0 CHECK (event_count >= 0),
		payload_bytes      INTEGER NOT NULL DEFAULT 0 CHECK (payload_bytes >= 0)
	) STRICT`,
	`CREATE TABLE sessions (
		id              INTEGER PRIMARY KEY,
		session_uid     TEXT    NOT NULL UNIQUE,
		protocol        TEXT    NOT NULL CHECK (protocol IN ('modbus','s7','opcua','serial','tcp','udp','http')),
		transport       TEXT    NOT NULL DEFAULT '',
		target          TEXT    NOT NULL,
		config_json     TEXT    NOT NULL DEFAULT '{}',
		started_at      INTEGER NOT NULL,
		ended_at        INTEGER,
		state           TEXT    NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','CLOSED','INTERRUPTED')),
		event_count     INTEGER NOT NULL DEFAULT 0 CHECK (event_count >= 0),
		error_count     INTEGER NOT NULL DEFAULT 0 CHECK (error_count >= 0),
		tx_count        INTEGER NOT NULL DEFAULT 0 CHECK (tx_count >= 0),
		rx_count        INTEGER NOT NULL DEFAULT 0 CHECK (rx_count >= 0),
		tx_bytes        INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
		rx_bytes        INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
		first_event_at  INTEGER,
		last_event_at   INTEGER,
		rtt_count       INTEGER NOT NULL DEFAULT 0 CHECK (rtt_count >= 0),
		rtt_sum_us      INTEGER NOT NULL DEFAULT 0 CHECK (rtt_sum_us >= 0),
		rtt_max_us      INTEGER CHECK (rtt_max_us >= 0)
	) STRICT`,
	`CREATE TABLE events (
		id             INTEGER PRIMARY KEY,
		event_uid      TEXT    NOT NULL UNIQUE,
		session_id     INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
		request_id     TEXT,
		direction      TEXT    NOT NULL CHECK (direction IN ('TX','RX','SYS')),
		event_type     TEXT    NOT NULL CHECK (event_type IN ('FRAME','CONNECT','DISCONNECT','ERROR','TIMEOUT','HTTP_REQUEST','HTTP_RESPONSE','STATE','SYSTEM')),
		status         TEXT    NOT NULL CHECK (length(status) BETWEEN 1 AND 32),
		transport      TEXT    NOT NULL DEFAULT '',
		connection_id  TEXT    NOT NULL DEFAULT '',
		endpoint       TEXT    NOT NULL DEFAULT '',
		leg            TEXT    NOT NULL DEFAULT '',
		created_at     INTEGER NOT NULL,
		rtt_us         INTEGER CHECK (rtt_us >= 0),
		payload_len    INTEGER NOT NULL DEFAULT 0 CHECK (payload_len >= 0),
		summary        TEXT    NOT NULL DEFAULT '',
		meta_json      TEXT    NOT NULL DEFAULT '{}'
	) STRICT`,
	`CREATE TABLE event_payloads (
		event_id  INTEGER PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE,
		raw_bytes BLOB    NOT NULL
	) STRICT`,
	`CREATE INDEX idx_sessions_protocol_start ON sessions(protocol, started_at DESC)`,
	`CREATE INDEX idx_events_session_id ON events(session_id, id DESC)`,
	`CREATE INDEX idx_events_created_id ON events(created_at DESC, id DESC)`,
	`CREATE INDEX idx_events_session_request ON events(session_id, request_id) WHERE request_id IS NOT NULL`,
	`CREATE INDEX idx_events_session_error ON events(session_id, id DESC) WHERE status IN ('ERROR','TIMEOUT','FAILED','REJECTED')`,
	`CREATE INDEX idx_events_session_direction ON events(session_id, direction, id DESC)`,
	`CREATE INDEX idx_events_connection ON events(session_id, connection_id, id DESC) WHERE connection_id != ''`,
	`CREATE VIRTUAL TABLE events_fts USING fts5(
		summary,
		content='events',
		content_rowid='id',
		tokenize='unicode61'
	)`,
	`CREATE TRIGGER trg_events_fts_ai AFTER INSERT ON events BEGIN
		INSERT INTO events_fts(rowid, summary) VALUES (new.id, new.summary);
	END`,
	`CREATE TRIGGER trg_events_fts_ad AFTER DELETE ON events BEGIN
		INSERT INTO events_fts(events_fts, rowid, summary) VALUES ('delete', old.id, old.summary);
	END`,
	`CREATE TRIGGER trg_events_fts_au AFTER UPDATE OF summary ON events BEGIN
		INSERT INTO events_fts(events_fts, rowid, summary) VALUES ('delete', old.id, old.summary);
		INSERT INTO events_fts(rowid, summary) VALUES (new.id, new.summary);
	END`,
	`CREATE TRIGGER trg_events_session_stats AFTER INSERT ON events BEGIN
		UPDATE sessions SET
			event_count = event_count + 1,
			error_count = error_count + CASE WHEN new.status IN ('ERROR','TIMEOUT','FAILED','REJECTED') THEN 1 ELSE 0 END,
			tx_count = tx_count + CASE WHEN new.direction = 'TX' THEN 1 ELSE 0 END,
			rx_count = rx_count + CASE WHEN new.direction = 'RX' THEN 1 ELSE 0 END,
			tx_bytes = tx_bytes + CASE WHEN new.direction = 'TX' THEN new.payload_len ELSE 0 END,
			rx_bytes = rx_bytes + CASE WHEN new.direction = 'RX' THEN new.payload_len ELSE 0 END,
			first_event_at = CASE WHEN first_event_at IS NULL OR new.created_at < first_event_at THEN new.created_at ELSE first_event_at END,
			last_event_at = CASE WHEN last_event_at IS NULL OR new.created_at > last_event_at THEN new.created_at ELSE last_event_at END,
			rtt_count = rtt_count + CASE WHEN new.rtt_us IS NOT NULL THEN 1 ELSE 0 END,
			rtt_sum_us = rtt_sum_us + COALESCE(new.rtt_us, 0),
			rtt_max_us = CASE WHEN new.rtt_us IS NULL THEN rtt_max_us WHEN rtt_max_us IS NULL OR new.rtt_us > rtt_max_us THEN new.rtt_us ELSE rtt_max_us END
		WHERE id = new.session_id;
	END`,
	`CREATE TRIGGER trg_events_volume_stats AFTER INSERT ON events BEGIN
		UPDATE volume_meta SET
			event_count = event_count + 1
		WHERE singleton = 1;
	END`,
	`CREATE TRIGGER trg_payload_volume_stats AFTER INSERT ON event_payloads BEGIN
		UPDATE volume_meta SET
			payload_bytes = payload_bytes + length(new.raw_bytes)
		WHERE singleton = 1;
	END`,
	`CREATE VIEW v_events_readable AS
		SELECT
			e.id, e.event_uid, s.session_uid, s.protocol, s.transport AS session_transport, s.target,
			e.request_id, e.direction, e.event_type, e.status, e.transport, e.connection_id,
			e.endpoint, e.leg, e.created_at, e.rtt_us, e.payload_len, e.summary, e.meta_json,
			CASE WHEN p.event_id IS NULL THEN 0 ELSE 1 END AS payload_available
		FROM events e
		JOIN sessions s ON s.id = e.session_id
		LEFT JOIN event_payloads p ON p.event_id = e.id`,
	`CREATE VIEW v_session_stats AS
		SELECT
			id AS session_id, session_uid, protocol, transport, target, state,
			started_at, ended_at, event_count, error_count, tx_count, rx_count, tx_bytes, rx_bytes,
			CASE WHEN event_count > 0 THEN round(error_count * 100.0 / event_count, 2) ELSE 0.0 END AS error_rate_pct,
			CASE WHEN rtt_count > 0 THEN round(rtt_sum_us * 1.0 / rtt_count, 2) ELSE NULL END AS avg_rtt_us,
			rtt_max_us, first_event_at, last_event_at
		FROM sessions`,
	`CREATE VIEW v_recent_errors AS
		SELECT
			e.id, e.event_uid, s.session_uid, s.protocol, s.target, e.created_at,
			e.direction, e.event_type, e.status, e.rtt_us, e.summary, e.request_id
		FROM events e
		JOIN sessions s ON s.id = e.session_id
		WHERE e.status IN ('ERROR','TIMEOUT','FAILED','REJECTED')
		ORDER BY e.id DESC
		LIMIT 500`,
}

func newIdentity() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate SQLite identity: %w", err)
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]), nil
}

func normalizeVolumeIdentity(identity VolumeIdentity) (VolumeIdentity, error) {
	var err error
	if strings.TrimSpace(identity.StoreUID) == "" {
		identity.StoreUID, err = newIdentity()
		if err != nil { return identity, err }
	}
	if strings.TrimSpace(identity.VolumeID) == "" {
		identity.VolumeID, err = newIdentity()
		if err != nil { return identity, err }
	}
	if identity.Sequence == 0 { identity.Sequence = 1 }
	if identity.Sequence < 1 { return identity, errors.New("volume sequence must be positive") }
	if identity.Sequence > 1 && strings.TrimSpace(identity.PreviousVolumeID) == "" {
		return identity, errors.New("non-first volume requires previous_volume_id")
	}
	if identity.Sequence == 1 && strings.TrimSpace(identity.PreviousVolumeID) != "" {
		return identity, errors.New("first volume cannot have previous_volume_id")
	}
	return identity, nil
}

// DetectSchema recognizes only explicitly versioned v1.6 event volumes.
func DetectSchema(ctx context.Context, db *sql.DB) (SchemaKind, int, error) {
	if db == nil { return SchemaUnknown, 0, errors.New("nil database") }
	hasMigrations, err := hasObject(ctx, db, "table", "schema_migrations")
	if err != nil { return SchemaUnknown, 0, err }
	if !hasMigrations { return SchemaUnknown, 0, nil }
	var version int
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&version); err != nil {
		return SchemaIncomplete, 0, err
	}
	if version == 0 { return SchemaIncomplete, 0, nil }
	return SchemaUnified, version, nil
}

func hasObject(ctx context.Context, db *sql.DB, objectType, name string) (bool, error) {
	var exists int
	err := db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = ? AND name = ?)`,
		objectType, name,
	).Scan(&exists)
	return exists == 1, err
}

// Migrate creates a new v1.6 event volume. Existing databases are never upgraded.
func Migrate(ctx context.Context, db *sql.DB) error {
	return MigrateWithIdentity(ctx, db, VolumeIdentity{})
}

// MigrateWithIdentity initializes a new volume with a caller-supplied identity.
// Existing schemas are validated only; their identity and data are never rewritten.
func MigrateWithIdentity(ctx context.Context, db *sql.DB, identity VolumeIdentity) error {
	if db == nil { return errors.New("nil database") }
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	kind, version, err := DetectSchema(ctx, db)
	if err != nil { return fmt.Errorf("detect schema: %w", err) }
	switch kind {
	case SchemaUnified:
		if version > CurrentSchemaVersion {
			return fmt.Errorf("%w: found %d, supported %d", ErrFutureSchema, version, CurrentSchemaVersion)
		}
		if version != CurrentSchemaVersion {
			return fmt.Errorf("%w: found schema %d, required schema %d", ErrUnsupportedSchema, version, CurrentSchemaVersion)
		}
		return validateUnifiedSchema(ctx, db)
	case SchemaIncomplete:
		return errors.New("incomplete schema_migrations table; refusing automatic repair")
	case SchemaUnknown:
		var objects int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'").Scan(&objects); err != nil {
			return fmt.Errorf("inspect unversioned database: %w", err)
		}
		if objects != 0 { return ErrUnsupportedSchema }
	}

	identity, err = normalizeVolumeIdentity(identity)
	if err != nil { return err }

	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout=5000"); err != nil {
		return fmt.Errorf("set busy_timeout: %w", err)
	}
	var journalMode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&journalMode); err != nil {
		return fmt.Errorf("enable WAL: %w", err)
	}
	if !strings.EqualFold(journalMode, "wal") { return fmt.Errorf("SQLite refused WAL mode: %q", journalMode) }
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys=ON"); err != nil {
		return fmt.Errorf("enable foreign keys: %w", err)
	}
	var foreignKeys int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		return fmt.Errorf("verify foreign keys: %w", err)
	}
	if foreignKeys != 1 { return errors.New("SQLite foreign_keys pragma did not take effect") }
	if _, err := db.ExecContext(ctx, "PRAGMA synchronous=NORMAL"); err != nil {
		return fmt.Errorf("set synchronous: %w", err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA temp_store=MEMORY"); err != nil {
		return fmt.Errorf("set temp_store: %w", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL) STRICT"); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	for i, statement := range schemaDDL {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("apply event schema object %d: %w", i+1, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO volume_meta(
		singleton, format_id, store_uid, volume_id, sequence_no, previous_volume_id,
		state, created_at, app_version
	) VALUES(1, ?, ?, ?, ?, NULLIF(?, ''), 'ACTIVE', ?, ?)`,
		StoreFormatID, identity.StoreUID, identity.VolumeID, identity.Sequence,
		identity.PreviousVolumeID, time.Now().UTC().UnixMilli(), identity.AppVersion); err != nil {
		return fmt.Errorf("initialize volume metadata: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)",
		CurrentSchemaVersion, time.Now().UTC().UnixMilli(),
	); err != nil {
		return fmt.Errorf("record schema version: %w", err)
	}
	if err := tx.Commit(); err != nil { return fmt.Errorf("commit event schema: %w", err) }
	return validateUnifiedSchema(ctx, db)
}

func ReadVolumeMetadata(ctx context.Context, db *sql.DB) (VolumeMetadata, error) {
	var meta VolumeMetadata
	if db == nil { return meta, errors.New("nil database") }
	err := db.QueryRowContext(ctx, `SELECT store_uid, volume_id, sequence_no,
		COALESCE(previous_volume_id, ''), state, created_at, sealed_at, app_version,
		event_count, payload_bytes
		FROM volume_meta WHERE singleton=1 AND format_id=?`, StoreFormatID).Scan(
		&meta.StoreUID, &meta.VolumeID, &meta.Sequence, &meta.PreviousVolumeID,
		&meta.State, &meta.CreatedAt, &meta.SealedAt, &meta.AppVersion,
		&meta.EventCount, &meta.PayloadBytes)
	if err != nil { return meta, fmt.Errorf("read event volume metadata: %w", err) }
	return meta, nil
}

func validateUnifiedSchema(ctx context.Context, db *sql.DB) error {
	for _, name := range []string{"schema_migrations", "volume_meta", "sessions", "events", "event_payloads", "events_fts"} {
		ok, err := hasObject(ctx, db, "table", name)
		if err != nil { return err }
		if !ok { return fmt.Errorf("v1.6 event schema object missing: %s", name) }
	}
	legacy, err := hasObject(ctx, db, "table", "legacy_imports")
	if err != nil { return err }
	if legacy { return errors.New("legacy import schema is forbidden in the v1.6 event store") }

	var formatID string
	var volumeCount int
	if err := db.QueryRowContext(ctx, "SELECT format_id, COUNT(*) OVER() FROM volume_meta WHERE singleton=1").Scan(&formatID, &volumeCount); err != nil {
		return fmt.Errorf("validate volume metadata: %w", err)
	}
	if formatID != StoreFormatID || volumeCount != 1 { return errors.New("invalid v1.6 event volume identity") }

	rows, err := db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil { return fmt.Errorf("foreign_key_check: %w", err) }
	defer rows.Close()
	if rows.Next() { return errors.New("foreign_key_check reported a violation") }
	if err := rows.Err(); err != nil { return err }
	return nil
}
