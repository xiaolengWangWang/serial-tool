package recorder

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const CurrentSchemaVersion = 1

type SchemaKind string

const (
	SchemaUnknown   SchemaKind = "unknown"
	SchemaLegacy    SchemaKind = "legacy"
	SchemaUnified   SchemaKind = "unified"
	SchemaIncomplete SchemaKind = "incomplete"
)

var (
	ErrLegacyReadOnly = errors.New("legacy database is read-only; migrate a verified copy")
	ErrFutureSchema   = errors.New("database schema version is newer than this application")
)

var schemaDDL = []string{
	`CREATE TABLE sessions (
		id           INTEGER PRIMARY KEY,
		session_uid  TEXT    NOT NULL UNIQUE,
		protocol     TEXT    NOT NULL CHECK (protocol IN ('modbus','s7','opcua','serial','tcp','udp','http')),
		target       TEXT    NOT NULL,
		config_json  TEXT    NOT NULL DEFAULT '{}',
		started_at   INTEGER NOT NULL,
		ended_at     INTEGER,
		total_frames INTEGER NOT NULL DEFAULT 0,
		error_frames INTEGER NOT NULL DEFAULT 0
	) STRICT`,
	`CREATE TABLE events (
		id          INTEGER PRIMARY KEY,
		session_id  INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
		request_id  TEXT    NOT NULL DEFAULT '',
		direction   TEXT    NOT NULL CHECK (direction IN ('TX','RX','SYS')),
		status      TEXT    NOT NULL DEFAULT 'SUCCESS',
		created_at  INTEGER NOT NULL,
		rtt_us      INTEGER CHECK (rtt_us >= 0),
		payload_len INTEGER NOT NULL DEFAULT 0,
		summary     TEXT    NOT NULL DEFAULT '',
		meta_json   TEXT    NOT NULL DEFAULT '{}'
	) STRICT`,
	`CREATE TABLE legacy_imports (
		source_path TEXT PRIMARY KEY,
		fingerprint TEXT NOT NULL UNIQUE,
		imported_at INTEGER NOT NULL,
		sessions_imported INTEGER NOT NULL,
		events_imported INTEGER NOT NULL
	) STRICT`,
	`CREATE TABLE event_payloads (
		event_id  INTEGER PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE,
		raw_bytes BLOB    NOT NULL
	) STRICT`,
	`CREATE INDEX idx_sessions_proto_start ON sessions(protocol, started_at DESC)`,
	`CREATE INDEX idx_events_sess_id ON events(session_id, id DESC)`,
	`CREATE INDEX idx_events_created_id ON events(created_at, id)`,
	`CREATE INDEX idx_events_sess_req ON events(session_id, request_id) WHERE request_id != ''`,
	`CREATE INDEX idx_events_sess_err ON events(session_id, id DESC) WHERE status != 'SUCCESS'`,
	`CREATE INDEX idx_events_sess_dir ON events(session_id, direction, id DESC)`,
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
	`CREATE TRIGGER trg_events_session_cnt AFTER INSERT ON events BEGIN
		UPDATE sessions
		SET total_frames = total_frames + 1,
			error_frames = error_frames + CASE WHEN new.status != 'SUCCESS' THEN 1 ELSE 0 END
		WHERE id = new.session_id;
	END`,
	`CREATE VIEW v_events_readable AS
		SELECT
			e.id, s.session_uid, s.protocol, s.target,
			datetime(e.created_at / 1000, 'unixepoch', 'localtime') || '.' || printf('%03d', e.created_at % 1000) AS local_time,
			e.request_id, e.direction, e.status, e.rtt_us, e.payload_len, e.summary, e.meta_json,
			COALESCE(hex(p.raw_bytes), '') AS payload_hex
		FROM events e
		JOIN sessions s ON s.id = e.session_id
		LEFT JOIN event_payloads p ON p.event_id = e.id`,
	`CREATE VIEW v_session_stats AS
		SELECT
			s.id AS session_id, s.session_uid, s.protocol, s.target,
			datetime(s.started_at / 1000, 'unixepoch', 'localtime') AS started_time,
			s.total_frames, s.error_frames,
			CASE WHEN s.total_frames > 0 THEN round(s.error_frames * 100.0 / s.total_frames, 2) ELSE 0.0 END AS error_rate_pct,
			round(AVG(e.rtt_us), 2) AS avg_rtt_us,
			MAX(e.rtt_us) AS max_rtt_us
		FROM sessions s
		LEFT JOIN events e ON e.session_id = s.id AND e.direction = 'RX'
		GROUP BY s.id`,
	`CREATE VIEW v_recent_errors AS
		SELECT
			e.id, s.session_uid, s.protocol, s.target,
			datetime(e.created_at / 1000, 'unixepoch', 'localtime') AS local_time,
			e.status, e.rtt_us, e.summary
		FROM events e
		JOIN sessions s ON s.id = e.session_id
		WHERE e.status != 'SUCCESS'
		ORDER BY e.id DESC
		LIMIT 500`,
}

// DetectSchema distinguishes immutable legacy capture files from v1.6 volumes.
// It never changes the database.
func DetectSchema(ctx context.Context, db *sql.DB) (SchemaKind, int, error) {
	if db == nil {
		return SchemaUnknown, 0, errors.New("nil database")
	}
	hasMigrations, err := hasObject(ctx, db, "table", "schema_migrations")
	if err != nil {
		return SchemaUnknown, 0, err
	}
	if hasMigrations {
		var version int
		if err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version); err != nil {
			return SchemaIncomplete, 0, err
		}
		if version == 0 {
			return SchemaIncomplete, 0, nil
		}
		return SchemaUnified, version, nil
	}
	hasSessions, err := hasObject(ctx, db, "table", "sessions")
	if err != nil {
		return SchemaUnknown, 0, err
	}
	hasReceived, err := hasObject(ctx, db, "table", "received_data")
	if err != nil {
		return SchemaUnknown, 0, err
	}
	if hasSessions && hasReceived {
		return SchemaLegacy, 0, nil
	}
	return SchemaUnknown, 0, nil
}

func hasObject(ctx context.Context, db *sql.DB, objectType, name string) (bool, error) {
	var exists int
	err := db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = ? AND name = ?)`,
		objectType, name,
	).Scan(&exists)
	return exists == 1, err
}

// Migrate initializes a new v1.6 volume. Legacy databases are deliberately
// rejected here: conversion must happen in a separate, verified copy.
func Migrate(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errors.New("nil database")
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if _, err := db.ExecContext(ctx, `PRAGMA busy_timeout=5000`); err != nil {
		return fmt.Errorf("set busy_timeout: %w", err)
	}
	var journalMode string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode=WAL`).Scan(&journalMode); err != nil {
		return fmt.Errorf("enable WAL: %w", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		return fmt.Errorf("SQLite refused WAL mode: %q", journalMode)
	}
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys=ON`); err != nil {
		return fmt.Errorf("enable foreign keys: %w", err)
	}
	var foreignKeys int
	if err := db.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&foreignKeys); err != nil {
		return fmt.Errorf("verify foreign keys: %w", err)
	}
	if foreignKeys != 1 {
		return errors.New("SQLite foreign_keys pragma did not take effect")
	}
	if _, err := db.ExecContext(ctx, `PRAGMA synchronous=NORMAL`); err != nil {
		return fmt.Errorf("set synchronous: %w", err)
	}
	if _, err := db.ExecContext(ctx, `PRAGMA temp_store=MEMORY`); err != nil {
		return fmt.Errorf("set temp_store: %w", err)
	}

	kind, version, err := DetectSchema(ctx, db)
	if err != nil {
		return fmt.Errorf("detect schema: %w", err)
	}
	switch kind {
	case SchemaLegacy:
		return ErrLegacyReadOnly
	case SchemaUnified:
		if version > CurrentSchemaVersion {
			return fmt.Errorf("%w: found %d, supported %d", ErrFutureSchema, version, CurrentSchemaVersion)
		}
		if version != CurrentSchemaVersion {
			return fmt.Errorf("unsupported schema migration path: %d -> %d", version, CurrentSchemaVersion)
		}
		return validateUnifiedSchema(ctx, db)
	case SchemaIncomplete:
		return errors.New("incomplete schema_migrations table; refusing automatic repair")
	}

	hasSessions, err := hasObject(ctx, db, "table", "sessions")
	if err != nil {
		return err
	}
	if hasSessions {
		return errors.New("unversioned sessions table found; refusing to modify an unknown database")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at INTEGER NOT NULL
	) STRICT`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	for i, statement := range schemaDDL {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("apply schema object %d: %w", i+1, err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)`,
		CurrentSchemaVersion, time.Now().UTC().UnixMilli(),
	); err != nil {
		return fmt.Errorf("record schema migration: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit schema migration: %w", err)
	}
	return validateUnifiedSchema(ctx, db)
}

func validateUnifiedSchema(ctx context.Context, db *sql.DB) error {
	for _, name := range []string{"schema_migrations", "sessions", "events", "event_payloads", "legacy_imports", "events_fts"} {
		objectType := "table"
		if name == "events_fts" {
			objectType = "table"
		}
		ok, err := hasObject(ctx, db, objectType, name)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("unified schema object missing: %s", name)
		}
	}
	rows, err := db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("foreign_key_check: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("foreign_key_check reported a violation")
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return nil
}
