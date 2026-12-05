package core

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type AIDiagnosticOptions struct {
	IncludeTarget   bool
	IncludePayload  bool
	MaxBytes        int
	MaxPayloadBytes int
}

type aiDiagnosticDocument struct {
	FormatVersion string                `json:"format_version"`
	DatabaseSpec  string                `json:"database_spec"`
	VolumeID      string                `json:"volume_id"`
	GeneratedAt   string                `json:"generated_at"`
	RangeStartMS  int64                 `json:"range_start_ms,omitempty"`
	RangeEndMS    int64                 `json:"range_end_ms,omitempty"`
	Truncated     bool                  `json:"truncated"`
	Sessions      []aiDiagnosticSession `json:"sessions"`
	ErrorGroups   []aiDiagnosticGroup   `json:"error_groups"`
	FaultWindows  []aiDiagnosticWindow  `json:"fault_windows"`
}

type aiDiagnosticSession struct {
	SessionUID string `json:"session_uid"`
	Protocol   string `json:"protocol"`
	Target     string `json:"target,omitempty"`
	StartedAt  int64  `json:"started_at"`
	EndedAt    *int64 `json:"ended_at,omitempty"`
	Total      int64  `json:"total_frames"`
	Errors     int64  `json:"error_frames"`
}

type aiDiagnosticGroup struct {
	Status  string `json:"status"`
	Summary string `json:"summary"`
	Count   int64  `json:"count"`
	FirstAt int64  `json:"first_at"`
	LastAt  int64  `json:"last_at"`
}

type aiDiagnosticWindow struct {
	SessionUID string              `json:"session_uid"`
	ErrorID    int64               `json:"error_event_id"`
	Events     []aiDiagnosticEvent `json:"events"`
}

type aiDiagnosticEvent struct {
	ID         int64  `json:"id"`
	CreatedAt  int64  `json:"created_at"`
	Direction  string `json:"direction"`
	Status     string `json:"status"`
	Summary    string `json:"summary"`
	PayloadLen int64  `json:"payload_len"`
	Target     string `json:"target,omitempty"`
	PayloadHex string `json:"payload_hex,omitempty"`
}

func (s *Store) AIDiagnosticJSON(ctx context.Context) ([]byte, error) {
	return s.AIDiagnosticJSONWithOptions(ctx, AIDiagnosticOptions{})
}

// AIDiagnosticJSONWithOptions defaults to redacting target addresses and raw payloads.
// Sensitive evidence is included only when the caller explicitly opts in.
func (s *Store) AIDiagnosticJSONWithOptions(ctx context.Context, options AIDiagnosticOptions) ([]byte, error) {
	if options.MaxBytes <= 0 || options.MaxBytes > 1<<20 {
		options.MaxBytes = 256 << 10
	}
	if options.MaxPayloadBytes <= 0 || options.MaxPayloadBytes > 4096 {
		options.MaxPayloadBytes = 1024
	}
	s.Lock()
	db, volumeID, closed := s.readDB, filepath.Base(s.path), s.closed
	s.Unlock()
	if closed || db == nil {
		return nil, ErrClosed
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	doc := aiDiagnosticDocument{
		FormatVersion: "1",
		DatabaseSpec:  "1.6.0",
		VolumeID:      volumeID,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339Nano),
	}
	targetExpr := "''"
	if options.IncludeTarget {
		targetExpr = "target"
	}
	rows, err := db.QueryContext(ctx, `SELECT session_uid,protocol,`+targetExpr+`,started_at,ended_at,total_frames,error_frames
		FROM sessions ORDER BY started_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item aiDiagnosticSession
		var ended sql.NullInt64
		if err := rows.Scan(&item.SessionUID, &item.Protocol, &item.Target, &item.StartedAt, &ended, &item.Total, &item.Errors); err != nil {
			rows.Close()
			return nil, err
		}
		if ended.Valid {
			value := ended.Int64
			item.EndedAt = &value
		}
		doc.Sessions = append(doc.Sessions, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	rows, err = db.QueryContext(ctx, `SELECT status,summary,COUNT(*),MIN(created_at),MAX(created_at)
		FROM events WHERE status<>'SUCCESS' GROUP BY status,summary ORDER BY COUNT(*) DESC,MAX(created_at) DESC LIMIT 20`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item aiDiagnosticGroup
		if err := rows.Scan(&item.Status, &item.Summary, &item.Count, &item.FirstAt, &item.LastAt); err != nil {
			rows.Close()
			return nil, err
		}
		doc.ErrorGroups = append(doc.ErrorGroups, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	errorRows, err := db.QueryContext(ctx, `SELECT e.id,e.session_id,s.session_uid
		FROM events e JOIN sessions s ON s.id=e.session_id
		WHERE e.status<>'SUCCESS' ORDER BY e.created_at DESC,e.id DESC LIMIT 10`)
	if err != nil {
		return nil, err
	}
	type errorRef struct{ id, sessionID int64; uid string }
	var refs []errorRef
	for errorRows.Next() {
		var ref errorRef
		if err := errorRows.Scan(&ref.id, &ref.sessionID, &ref.uid); err != nil {
			errorRows.Close()
			return nil, err
		}
		refs = append(refs, ref)
	}
	if err := errorRows.Err(); err != nil {
		errorRows.Close()
		return nil, err
	}
	errorRows.Close()

	for _, ref := range refs {
		window := aiDiagnosticWindow{SessionUID: ref.uid, ErrorID: ref.id}
		windowRows, err := db.QueryContext(ctx, `SELECT e.id,e.created_at,e.direction,e.status,e.summary,e.payload_len,s.target
			FROM events e JOIN sessions s ON s.id=e.session_id
			WHERE e.session_id=? AND e.id BETWEEN ? AND ? ORDER BY e.id LIMIT 7`,
			ref.sessionID, max64(1, ref.id-3), ref.id+3)
		if err != nil {
			return nil, err
		}
		for windowRows.Next() {
			var event aiDiagnosticEvent
			if err := windowRows.Scan(&event.ID, &event.CreatedAt, &event.Direction, &event.Status, &event.Summary, &event.PayloadLen, &event.Target); err != nil {
				windowRows.Close()
				return nil, err
			}
			if !options.IncludeTarget {
				event.Target = ""
			}
			if options.IncludePayload {
				var payload []byte
				err := db.QueryRowContext(ctx, `SELECT raw_bytes FROM event_payloads WHERE event_id=?`, event.ID).Scan(&payload)
				if err == nil {
					if len(payload) > options.MaxPayloadBytes {
						payload = payload[:options.MaxPayloadBytes]
					}
					event.PayloadHex = hex.EncodeToString(payload)
				} else if err != sql.ErrNoRows {
					windowRows.Close()
					return nil, err
				}
			}
			window.Events = append(window.Events, event)
		}
		if err := windowRows.Err(); err != nil {
			windowRows.Close()
			return nil, err
		}
		windowRows.Close()
		doc.FaultWindows = append(doc.FaultWindows, window)
	}
	if len(doc.Sessions) > 0 {
		minStart, maxEnd := doc.Sessions[0].StartedAt, int64(0)
		for _, session := range doc.Sessions {
			if session.StartedAt < minStart {
				minStart = session.StartedAt
			}
			end := session.StartedAt
			if session.EndedAt != nil {
				end = *session.EndedAt
			}
			if end > maxEnd {
				maxEnd = end
			}
		}
		doc.RangeStartMS, doc.RangeEndMS = minStart, maxEnd
	}
	for {
		data, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return nil, err
		}
		if len(data) <= options.MaxBytes {
			return data, nil
		}
		doc.Truncated = true
		if len(doc.FaultWindows) > 0 {
			doc.FaultWindows = doc.FaultWindows[:len(doc.FaultWindows)-1]
			continue
		}
		if len(doc.ErrorGroups) > 0 {
			doc.ErrorGroups = doc.ErrorGroups[:len(doc.ErrorGroups)-1]
			continue
		}
		if len(doc.Sessions) > 0 {
			doc.Sessions = doc.Sessions[:len(doc.Sessions)-1]
			continue
		}
		return nil, fmt.Errorf("AI 诊断包基础信息超过大小上限 %d 字节", options.MaxBytes)
	}
}

func (s *Store) ExportAIDiagnosticJSON(ctx context.Context, destination string, options AIDiagnosticOptions) error {
	data, err := s.AIDiagnosticJSONWithOptions(ctx, options)
	if err != nil {
		return err
	}
	if destination == "" {
		return fmt.Errorf("诊断包目标路径不能为空")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return err
	}
	temp := destination + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	if f, err := os.OpenFile(temp, os.O_RDWR, 0); err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
	if err := os.Rename(temp, destination); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return syncDirectory(filepath.Dir(destination))
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
