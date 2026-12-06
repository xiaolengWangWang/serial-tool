package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// UnifiedEvent is an append-only v1.6 event. Timestamps are UTC Unix milliseconds;
// RTT is an independently measured duration in microseconds (nil means unmeasured).
type UnifiedEvent struct {
	EventUID     string
	SessionUID   string
	Protocol     string
	Target       string
	ConfigJSON   string
	StartedAt    int64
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
	Payload      []byte
	Summary      string
	MetaJSON     string
}

var unifiedEventUIDState struct {
	mu          sync.Mutex
	initialized bool
	exhausted   bool
	next        [16]byte
}

// newUnifiedEventUID allocates from a process-local 128-bit sequence whose
// starting point is generated once from crypto/rand. This preserves the
// existing 32-character hexadecimal UID format while avoiding one OS random
// syscall per event. A fresh 128-bit random starting point on each process
// start keeps cross-process collision probability negligible.
func newUnifiedEventUID() (string, error) {
	unifiedEventUIDState.mu.Lock()
	defer unifiedEventUIDState.mu.Unlock()

	if unifiedEventUIDState.exhausted {
		return "", errors.New("事件 UID 计数空间已耗尽")
	}
	if !unifiedEventUIDState.initialized {
		if _, err := rand.Read(unifiedEventUIDState.next[:]); err != nil {
			return "", fmt.Errorf("初始化事件 UID 随机起点失败：%w", err)
		}
		unifiedEventUIDState.initialized = true
	}

	raw := unifiedEventUIDState.next
	overflow := true
	for i := len(unifiedEventUIDState.next) - 1; i >= 0; i-- {
		unifiedEventUIDState.next[i]++
		if unifiedEventUIDState.next[i] != 0 {
			overflow = false
			break
		}
	}
	if overflow {
		unifiedEventUIDState.exhausted = true
	}
	return hex.EncodeToString(raw[:]), nil
}

func defaultEventType(direction string) string {
	if direction == "SYS" { return "SYSTEM" }
	return "FRAME"
}

func (e UnifiedEvent) validate() error {
	if strings.TrimSpace(e.EventUID) == "" { return errors.New("event_uid 不能为空") }
	if strings.TrimSpace(e.SessionUID) == "" { return errors.New("session_uid 不能为空") }
	switch e.Protocol {
	case "modbus", "s7", "opcua", "serial", "tcp", "udp", "http":
	default: return fmt.Errorf("不支持的协议：%q", e.Protocol)
	}
	switch e.Direction {
	case "TX", "RX", "SYS":
	default: return fmt.Errorf("不支持的事件方向：%q", e.Direction)
	}
	switch e.EventType {
	case "FRAME", "CONNECT", "DISCONNECT", "ERROR", "TIMEOUT", "HTTP_REQUEST", "HTTP_RESPONSE", "STATE", "SYSTEM":
	default: return fmt.Errorf("不支持的事件类型：%q", e.EventType)
	}
	if e.Status == "" || len(e.Status) > 32 { return errors.New("事件状态长度必须为 1 至 32 字节") }
	if e.RTTUS != nil && *e.RTTUS < 0 { return errors.New("rtt_us 不能为负数") }
	if e.CreatedAt <= 0 || e.StartedAt <= 0 { return errors.New("事件时间和会话开始时间必须为 UTC Unix 毫秒正数") }
	if e.ConfigJSON != "" && !json.Valid([]byte(e.ConfigJSON)) { return errors.New("config_json 不是有效 JSON") }
	if e.MetaJSON != "" && !json.Valid([]byte(e.MetaJSON)) { return errors.New("meta_json 不是有效 JSON") }
	return nil
}

// InsertEventsBatch commits session metadata, hot event rows and cold BLOB rows
// in one transaction. It returns only after Commit succeeds.
func (u *UnifiedDB) InsertEventsBatch(ctx context.Context, batch []UnifiedEvent) error {
	if len(batch) == 0 {
		return nil
	}
	if len(batch) > 100 {
		return &BatchWriteError{Stage: "validate", Err: fmt.Errorf("单批最多 100 条事件，实际 %d 条", len(batch))}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	seenUIDs := make(map[string]struct{}, len(batch))
	for i := range batch {
		if batch[i].EventUID == "" {
			uid, err := newUnifiedEventUID()
			if err != nil { return &BatchWriteError{Stage: "validate", Err: err} }
			batch[i].EventUID = uid
		}
		if batch[i].EventType == "" { batch[i].EventType = defaultEventType(batch[i].Direction) }
		if _, exists := seenUIDs[batch[i].EventUID]; exists {
			return &BatchWriteError{Stage: "validate", Err: fmt.Errorf("批次内 event_uid 重复：%s", batch[i].EventUID)}
		}
		seenUIDs[batch[i].EventUID] = struct{}{}
		if err := batch[i].validate(); err != nil {
			return &BatchWriteError{Stage: "validate", Err: fmt.Errorf("第 %d 条事件无效：%w", i+1, err)}
		}
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	if u.closed || u.writer == nil {
		return errors.New("SQLite 数据库已关闭")
	}
	tx, err := u.writer.BeginTx(ctx, nil)
	if err != nil {
		return &BatchWriteError{Stage: "begin", Err: err}
	}
	defer tx.Rollback()
	var volumeState string
	if err := tx.QueryRowContext(ctx, "SELECT state FROM volume_meta WHERE singleton=1").Scan(&volumeState); err != nil {
		return &BatchWriteError{Stage: "validate", Err: err}
	}
	if volumeState != "ACTIVE" {
		return &BatchWriteError{Stage: "validate", Err: fmt.Errorf("分卷已封存，拒绝写入：%s", volumeState)}
	}

	// Prepare session statements once per transaction. Event and payload rows are
	// inserted in two multi-row statements to avoid per-event database/sql dispatch.
	sessionInsertStmt, err := tx.PrepareContext(ctx,
		"INSERT INTO sessions(session_uid, protocol, transport, target, config_json, started_at) VALUES(?,?,?,?,?,?) ON CONFLICT(session_uid) DO NOTHING")
	if err != nil {
		return &BatchWriteError{Stage: "write", Err: fmt.Errorf("准备会话写入语句失败：%w", err)}
	}
	defer sessionInsertStmt.Close()
	sessionSelectStmt, err := tx.PrepareContext(ctx,
		"SELECT id, protocol, transport, target, config_json, started_at FROM sessions WHERE session_uid = ?")
	if err != nil {
		return &BatchWriteError{Stage: "write", Err: fmt.Errorf("准备会话查询语句失败：%w", err)}
	}
	defer sessionSelectStmt.Close()

	sessionIDs := make(map[string]int64)
	sessionMetadata := make(map[string]UnifiedEvent)
	for _, event := range batch {
		if prior, ok := sessionMetadata[event.SessionUID]; ok {
			if prior.Protocol != event.Protocol || prior.Transport != event.Transport ||
				prior.Target != event.Target || normalizedSessionConfigJSON(prior.ConfigJSON) != normalizedSessionConfigJSON(event.ConfigJSON) ||
				prior.StartedAt != event.StartedAt {
				return &BatchWriteError{Stage: "validate", Err: fmt.Errorf("同一 session_uid %s 携带了不一致的会话元数据", event.SessionUID)}
			}
		} else {
			sessionMetadata[event.SessionUID] = event
		}

		if _, ok := sessionIDs[event.SessionUID]; ok {
			continue
		}
		config := event.ConfigJSON
		if config == "" {
			config = "{}"
		}
		if _, err = sessionInsertStmt.ExecContext(ctx,
			event.SessionUID, event.Protocol, event.Transport, event.Target, config, event.StartedAt); err != nil {
			return &BatchWriteError{Stage: "write", Err: fmt.Errorf("创建会话 %s 失败：%w", event.SessionUID, err)}
		}
		var sessionID int64
		var existingProtocol, existingTransport, existingTarget, existingConfigJSON string
		var existingStartedAt int64
		if err = sessionSelectStmt.QueryRowContext(ctx, event.SessionUID).
			Scan(&sessionID, &existingProtocol, &existingTransport, &existingTarget, &existingConfigJSON, &existingStartedAt); err != nil {
			return &BatchWriteError{Stage: "write", Err: fmt.Errorf("查询会话 %s 失败：%w", event.SessionUID, err)}
		}
		if existingProtocol != event.Protocol || existingTransport != event.Transport ||
			existingTarget != event.Target || existingConfigJSON != config || existingStartedAt != event.StartedAt {
			return &BatchWriteError{Stage: "validate", Err: fmt.Errorf("session_uid %s 已存在，但协议、目标、配置或开始时间不一致", event.SessionUID)}
		}
		sessionIDs[event.SessionUID] = sessionID
	}

	eventArgs := make([]any, 0, len(batch)*15)
	for _, event := range batch {
		var rtt any
		if event.RTTUS != nil {
			rtt = *event.RTTUS
		}
		meta := event.MetaJSON
		if meta == "" {
			meta = "{}"
		}
		eventArgs = append(eventArgs,
			event.EventUID, sessionIDs[event.SessionUID], event.RequestID, event.Direction, event.EventType,
			event.Status, event.Transport, event.ConnectionID, event.Endpoint, event.Leg, event.CreatedAt,
			rtt, len(event.Payload), event.Summary, meta,
		)
	}
	eventSQL := "INSERT INTO events(event_uid, session_id, request_id, direction, event_type, status, transport, connection_id, endpoint, leg, created_at, rtt_us, payload_len, summary, meta_json) VALUES " +
		sqliteMultiRowPlaceholders(len(batch), 15) + " RETURNING id, event_uid"
	eventRows, err := tx.QueryContext(ctx, eventSQL, eventArgs...)
	if err != nil {
		return &BatchWriteError{Stage: "write", Err: fmt.Errorf("批量写入事件失败：%w", err)}
	}
	eventIDs := make(map[string]int64, len(batch))
	for eventRows.Next() {
		var eventID int64
		var eventUID string
		if err := eventRows.Scan(&eventID, &eventUID); err != nil {
			_ = eventRows.Close()
			return &BatchWriteError{Stage: "write", Err: fmt.Errorf("读取批量事件 ID 失败：%w", err)}
		}
		eventIDs[eventUID] = eventID
	}
	if err := eventRows.Err(); err != nil {
		_ = eventRows.Close()
		return &BatchWriteError{Stage: "write", Err: fmt.Errorf("读取批量事件结果失败：%w", err)}
	}
	if err := eventRows.Close(); err != nil {
		return &BatchWriteError{Stage: "write", Err: fmt.Errorf("关闭批量事件结果集失败：%w", err)}
	}
	if len(eventIDs) != len(batch) {
		return &BatchWriteError{Stage: "write", Err: fmt.Errorf("批量事件 ID 数量不匹配：得到 %d，预期 %d", len(eventIDs), len(batch))}
	}

	payloadArgs := make([]any, 0, len(batch)*2)
	for _, event := range batch {
		eventID, ok := eventIDs[event.EventUID]
		if !ok {
			return &BatchWriteError{Stage: "write", Err: fmt.Errorf("批量事件缺少 event_uid 对应 ID：%s", event.EventUID)}
		}
		payload := event.Payload
		if payload == nil {
			payload = []byte{}
		}
		payloadArgs = append(payloadArgs, eventID, payload)
	}
	payloadSQL := "INSERT INTO event_payloads(event_id, raw_bytes) VALUES " + sqliteMultiRowPlaceholders(len(batch), 2)
	if _, err := tx.ExecContext(ctx, payloadSQL, payloadArgs...); err != nil {
		return &BatchWriteError{Stage: "write", Err: fmt.Errorf("批量写入原始报文载荷失败：%w", err)}
	}
	if err := tx.Commit(); err != nil {
		// The caller must not blindly replay this batch: SQLite may have committed
		// before the connection reported an error.
		return &BatchWriteError{Stage: "commit", Err: fmt.Errorf("提交 SQLite 事件批次失败：%w", err)}
	}
	return nil
}


func sqliteMultiRowPlaceholders(rows, columns int) string {
	if rows <= 0 || columns <= 0 {
		return ""
	}
	var builder strings.Builder
	builder.Grow(rows * (columns*2 + 3))
	for row := 0; row < rows; row++ {
		if row > 0 {
			builder.WriteByte(',')
		}
		builder.WriteByte('(')
		for column := 0; column < columns; column++ {
			if column > 0 {
				builder.WriteByte(',')
			}
			builder.WriteByte('?')
		}
		builder.WriteByte(')')
	}
	return builder.String()
}

// UnifiedRecorder accepts events without blocking serial I/O. Accepted means
// queued in process memory, not durable; only committed metrics indicate durability.
type UnifiedRecorder struct {
	db *UnifiedDB
	writeBatch func(context.Context, []UnifiedEvent) error
	queue chan UnifiedEvent
	batchSize int
	flush time.Duration
	mu sync.Mutex
	closed bool
	fatalErr error
	failedBatch []UnifiedEvent
	outcomeUnknown int64
	done chan struct{}
	accepted atomic.Int64
	rejectedFull atomic.Int64
	rejectedClose atomic.Int64
	committed atomic.Int64
}

func NewUnifiedRecorder(db *UnifiedDB) (*UnifiedRecorder, error) {
	if db == nil { return nil, errors.New("UnifiedDB 不能为空") }
	return newUnifiedRecorder(db.InsertEventsBatch), nil
}

func newUnifiedRecorder(writeBatch func(context.Context, []UnifiedEvent) error) *UnifiedRecorder {
	r := &UnifiedRecorder{
		writeBatch: writeBatch, queue: make(chan UnifiedEvent, 4096),
		batchSize: 100, flush: 150 * time.Millisecond, done: make(chan struct{}),
	}
	go r.run()
	return r
}

type EnqueueResult string
const (
	EnqueueAccepted EnqueueResult = "accepted"
	EnqueueFull EnqueueResult = "rejected_full"
	EnqueueClosed EnqueueResult = "rejected_closed"
)

func (r *UnifiedRecorder) Enqueue(event UnifiedEvent) EnqueueResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.fatalErr != nil { r.rejectedClose.Add(1); return EnqueueClosed }
	// Enqueue transfers ownership to the recorder. Callers may immediately reuse
	// their receive buffer, so the queued payload must be an immutable copy.
	if event.EventUID == "" {
		uid, err := newUnifiedEventUID()
		if err != nil {
			r.fatalErr = err
			r.rejectedClose.Add(1)
			return EnqueueClosed
		}
		event.EventUID = uid
	}
	if event.EventType == "" { event.EventType = defaultEventType(event.Direction) }
	event.Payload = append([]byte(nil), event.Payload...)
	if event.RTTUS != nil {
		value := *event.RTTUS
		event.RTTUS = &value
	}
	select {
	case r.queue <- event: r.accepted.Add(1); return EnqueueAccepted
	default: r.rejectedFull.Add(1); return EnqueueFull
	}
}

type RecorderStats struct {
	Accepted int64
	RejectedFull int64
	RejectedClose int64
	Committed int64
	Uncommitted int64
	FailedBatch int64
	OutcomeUnknown int64
	QueueDepth int
	QueueCapacity int
}

func (r *UnifiedRecorder) Stats() RecorderStats {
	r.mu.Lock()
	failed := int64(len(r.failedBatch))
	unknown := r.outcomeUnknown
	r.mu.Unlock()
	accepted, committed := r.accepted.Load(), r.committed.Load()
	return RecorderStats{
		Accepted: accepted, RejectedFull: r.rejectedFull.Load(), RejectedClose: r.rejectedClose.Load(),
		Committed: committed, Uncommitted: accepted - committed, FailedBatch: failed,
		OutcomeUnknown: unknown, QueueDepth: len(r.queue), QueueCapacity: cap(r.queue),
	}
}

func (r *UnifiedRecorder) fatalError() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fatalErr
}

func (r *UnifiedRecorder) run() {
	defer close(r.done)
	ticker:=time.NewTicker(r.flush)
	defer ticker.Stop()
	batch:=make([]UnifiedEvent,0,r.batchSize)
	flush:=func() bool {
		if len(batch)==0 { return true }
		var err error
		outcomeUnknown := false
		for attempt := 0; attempt < 3; attempt++ {
			ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second)
			if r.writeBatch != nil {
				err = r.writeBatch(ctx, batch)
			} else {
				err = r.db.InsertEventsBatch(ctx, batch)
			}
			cancel()
			if err==nil { break }
			var batchErr *BatchWriteError
			if errors.As(err,&batchErr) && batchErr.Stage=="commit" {
				outcomeUnknown=true
				break // Never replay a batch whose commit outcome cannot be established.
			}
			if attempt==2 || !isRetryableSQLiteError(err) { break }
			time.Sleep(time.Duration(50*(1<<attempt))*time.Millisecond)
		}
		if err!=nil {
			r.mu.Lock()
			r.fatalErr=fmt.Errorf("SQLite 批量写入失败（%d 条待核对）：%w",len(batch),err)
			r.failedBatch=append(r.failedBatch,batch...)
			if outcomeUnknown { r.outcomeUnknown += int64(len(batch)) }
			r.mu.Unlock()
			return false
		}
		r.committed.Add(int64(len(batch)))
		batch=batch[:0]
		return true
	}
	for {
		select {
		case event,ok:=<-r.queue:
			if !ok {
				if r.fatalError()==nil { _=flush() }
				return
			}
			if r.fatalError()!=nil {
				r.mu.Lock(); r.failedBatch=append(r.failedBatch,event); r.mu.Unlock()
				continue
			}
			batch=append(batch,event)
			if len(batch)>=r.batchSize { _=flush() }
		case <-ticker.C:
			if r.fatalError()==nil { _=flush() }
		}
	}
}

// Close stops intake, drains every accepted queue item and commits the final batch.
// A failed batch is retained in memory and reported; it is never silently dropped.
func (r *UnifiedRecorder) Close(ctx context.Context) error {
	if ctx==nil { ctx=context.Background() }
	r.mu.Lock()
	if !r.closed { r.closed=true; close(r.queue) }
	r.mu.Unlock()
	select {
	case <-r.done:
		r.mu.Lock(); defer r.mu.Unlock()
		if r.fatalErr!=nil { return fmt.Errorf("%w; 未提交 %d 条",r.fatalErr,len(r.failedBatch)) }
		if got:=r.accepted.Load()-r.committed.Load(); got!=0 { return fmt.Errorf("关闭对账失败：已接收 %d，已提交 %d，差额 %d",r.accepted.Load(),r.committed.Load(),got) }
		return nil
	case <-ctx.Done():
		return fmt.Errorf("等待 SQLite 写入队列排空超时：%w；队列中仍有 %d 条",ctx.Err(),len(r.queue))
	}
}


// FailedEvents returns a defensive copy of the batch retained after a fatal
// write failure. The caller can persist it to a recovery sidecar before exit.
func (r *UnifiedRecorder) FailedEvents() []UnifiedEvent {
	if r == nil { return nil }
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]UnifiedEvent, len(r.failedBatch))
	for i, event := range r.failedBatch {
		out[i] = event
		out[i].Payload = append([]byte(nil), event.Payload...)
		if event.RTTUS != nil {
			value := *event.RTTUS
			out[i].RTTUS = &value
		}
	}
	return out
}

func isRetryableSQLiteError(err error) bool {
	if err == nil { return false }
	if errors.Is(err, errStoreLockBusy) { return true }
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "database is locked") ||
		strings.Contains(message, "database is busy") ||
		strings.Contains(message, "sqlite_busy") ||
		strings.Contains(message, "sqlite_locked")
}
