package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type EventCursor struct {
	VolumeID string
	EventID  int64
}

type EventFilter struct {
	SessionUID string
	Direction  string
	ErrorsOnly bool
	FromMS     int64
	ToMS       int64
	Cursor     *EventCursor
	Limit      int
}

type EventRecord struct {
	VolumeID     string
	ID           int64
	EventUID     string
	SessionUID   string
	Protocol     string
	Target       string
	RequestID    string
	Direction    string
	EventType    string
	Status       string
	Transport    string
	ConnectionID string
	Endpoint     string
	Leg          string
	CreatedAt    int64
	RTTUS        *int64
	PayloadLen   int
	Summary      string
	MetaJSON     string
}

func normalizeEventLimit(limit int) int {
	if limit <= 0 { return 100 }
	if limit > 500 { return 500 }
	return limit
}

func scanEventRows(rows *sql.Rows, volumeID string) ([]EventRecord, error) {
	defer rows.Close()
	out := make([]EventRecord, 0)
	for rows.Next() {
		var e EventRecord
		var rtt sql.NullInt64
		var requestID sql.NullString
		e.VolumeID = volumeID
		if err := rows.Scan(&e.ID, &e.EventUID, &e.SessionUID, &e.Protocol, &e.Target,
			&requestID, &e.Direction, &e.EventType, &e.Status, &e.Transport, &e.ConnectionID,
			&e.Endpoint, &e.Leg, &e.CreatedAt, &rtt, &e.PayloadLen, &e.Summary, &e.MetaJSON); err != nil {
			return nil, err
		}
		if requestID.Valid { e.RequestID = requestID.String }
		if rtt.Valid { value := rtt.Int64; e.RTTUS = &value }
		out = append(out, e)
	}
	return out, rows.Err()
}

// QueryEventsCursor reads hot event metadata only. Raw BLOB payloads are never
// fetched by list queries and must be requested explicitly by volume and event ID.
func (u *UnifiedDB) QueryEventsCursor(ctx context.Context, filter EventFilter) ([]EventRecord, *EventCursor, error) {
	if ctx == nil { ctx = context.Background() }
	if filter.Direction != "" && filter.Direction != "TX" && filter.Direction != "RX" && filter.Direction != "SYS" {
		return nil, nil, fmt.Errorf("不支持的事件方向：%q", filter.Direction)
	}
	volumeID := u.VolumeID()
	if filter.Cursor != nil {
		if filter.Cursor.VolumeID != volumeID {
			return nil, nil, errors.New("事件游标所属分卷与当前数据库不一致")
		}
		if filter.Cursor.EventID <= 0 {
			return nil, nil, errors.New("事件游标 event_id 必须为正数")
		}
	}
	if filter.FromMS < 0 || filter.ToMS < 0 {
		return nil, nil, errors.New("事件时间范围不能为负数")
	}
	if filter.FromMS > 0 && filter.ToMS > 0 && filter.FromMS > filter.ToMS {
		return nil, nil, errors.New("事件开始时间不能晚于结束时间")
	}
	query := strings.Builder{}
	query.WriteString("SELECT e.id,e.event_uid,s.session_uid,s.protocol,s.target,e.request_id,e.direction,e.event_type,e.status,e.transport,e.connection_id,e.endpoint,e.leg,e.created_at,e.rtt_us,e.payload_len,e.summary,e.meta_json FROM events e JOIN sessions s ON s.id=e.session_id WHERE 1=1")
	args := make([]any, 0, 8)
	if filter.SessionUID != "" { query.WriteString(" AND s.session_uid=?"); args=append(args,filter.SessionUID) }
	if filter.Direction != "" { query.WriteString(" AND e.direction=?"); args=append(args,filter.Direction) }
	if filter.ErrorsOnly { query.WriteString(" AND e.status IN ('ERROR','TIMEOUT','FAILED','REJECTED')") }
	if filter.FromMS > 0 { query.WriteString(" AND e.created_at>=?"); args=append(args,filter.FromMS) }
	if filter.ToMS > 0 { query.WriteString(" AND e.created_at<=?"); args=append(args,filter.ToMS) }
	if filter.Cursor != nil { query.WriteString(" AND e.id<?"); args=append(args,filter.Cursor.EventID) }
	limit := normalizeEventLimit(filter.Limit)
	query.WriteString(" ORDER BY e.id DESC LIMIT ?")
	args=append(args,limit+1)

	var records []EventRecord
	err := u.WithRead(ctx,func(tx *sql.Tx) error {
		rows,err:=tx.QueryContext(ctx,query.String(),args...)
		if err!=nil{return err}
		var scanErr error
		records,scanErr=scanEventRows(rows,volumeID)
		return scanErr
	})
	if err!=nil{return nil,nil,err}
	var next *EventCursor
	if len(records)>limit {
		records=records[:limit]
		last:=records[len(records)-1]
		next=&EventCursor{VolumeID:volumeID,EventID:last.ID}
	}
	return records,next,nil
}

// GetEventPayload is the cold-data path. A cursor or event ID from another
// volume is rejected before the BLOB lookup to avoid cross-volume ID collisions.
func (u *UnifiedDB) GetEventPayload(ctx context.Context, volumeID string, eventID int64) ([]byte,error) {
	if ctx==nil {ctx=context.Background()}
	if volumeID==""||volumeID!=u.VolumeID(){return nil,errors.New("载荷请求的分卷标识不匹配")}
	if eventID<=0{return nil,errors.New("event_id 必须为正数")}
	var payload []byte
	err:=u.WithRead(ctx,func(tx *sql.Tx)error{
		return tx.QueryRowContext(ctx,"SELECT raw_bytes FROM event_payloads WHERE event_id=?",eventID).Scan(&payload)
	})
	if errors.Is(err,sql.ErrNoRows){return nil,fmt.Errorf("分卷 %s 中不存在事件 %d 的原始载荷",volumeID,eventID)}
	return payload,err
}

// SearchEventsFTS uses a bound FTS5 expression and a hard result limit.
func (u *UnifiedDB) SearchEventsFTS(ctx context.Context, query, sessionUID string, limit int) ([]EventRecord,error) {
	if ctx==nil {ctx=context.Background()}
	query=strings.TrimSpace(query)
	if query=="" {return nil,errors.New("全文检索内容不能为空")}
	if len(query) > 256 { return nil, errors.New("全文检索表达式不能超过 256 字节") }
	limit=normalizeEventLimit(limit)
	var records []EventRecord
	err:=u.WithRead(ctx,func(tx *sql.Tx)error{
		sqlText:="SELECT e.id,e.event_uid,s.session_uid,s.protocol,s.target,e.request_id,e.direction,e.event_type,e.status,e.transport,e.connection_id,e.endpoint,e.leg,e.created_at,e.rtt_us,e.payload_len,e.summary,e.meta_json FROM events_fts f JOIN events e ON e.id=f.rowid JOIN sessions s ON s.id=e.session_id WHERE events_fts MATCH ?"
		args:=[]any{query}
		if sessionUID!="" {sqlText+=" AND s.session_uid=?";args=append(args,sessionUID)}
		sqlText+=" ORDER BY e.id DESC LIMIT ?";args=append(args,limit)
		rows,err:=tx.QueryContext(ctx,sqlText,args...)
		if err!=nil{return err}
		var scanErr error
		records,scanErr=scanEventRows(rows,u.VolumeID())
		return scanErr
	})
	return records,err
}
