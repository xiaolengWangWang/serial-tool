package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	engineVolumeFilename = "commbox-volume-v2-000001.sqlite3"
	engineSettingsName   = "commbox-settings-v2.json"
	engineSettingsMaxBytes int64 = 1 << 20
)

type engineSession struct {
	uid, protocol, transport, target, configJSON string
	startedAt int64
}

type contextMutex struct {
	once sync.Once
	token chan struct{}
}

func (m *contextMutex) init() {
	m.once.Do(func() {
		m.token = make(chan struct{}, 1)
		m.token <- struct{}{}
	})
}

func (m *contextMutex) Lock() {
	m.init()
	<-m.token
}

func (m *contextMutex) TryLock() bool {
	m.init()
	select {
	case <-m.token:
		return true
	default:
		return false
	}
}

func (m *contextMutex) LockContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	m.init()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-m.token:
		if err := ctx.Err(); err != nil {
			m.token <- struct{}{}
			return err
		}
		return nil
	}
}

func (m *contextMutex) Unlock() {
	m.init()
	m.token <- struct{}{}
}

type EngineStore struct {
	mu sync.RWMutex
	rotationMu contextMutex
	// closeMu serializes Close retries and allows a waiting caller to honor its
	// own deadline instead of blocking behind another shutdown attempt.
	closeMu contextMutex
	closeComplete bool
	closeErr error
	rotationStopped bool
	leaseClosed bool
	failedBatchSidecarPath string
	failedBatchSidecarStoreUID string
	failedBatchSidecarVolumeID string
	failedBatchSidecarEvents int64
	failedBatchSidecarSHA256 string
	db *UnifiedDB
	recorder *UnifiedRecorder
	dir, path string
	storeUID, volumeID string
	ownerUID string
	lease *os.File
	volumeSeq int64
	volumeLimit int64
	captureKey, currentSession string
	sessions map[string]engineSession
	background map[int64]engineSession
	nextBackground int64
	settings map[string]string
	settingsPath string
	rotating bool
	rotationDone chan struct{}
	lastRotationError error
	rotationRetryAt time.Time
	archiveRetryAt time.Time
	rotationStop chan struct{}
	rotationLoopDone chan struct{}
	closed bool
}

func OpenEngineStore(dir string) (*EngineStore, error) {
	if strings.TrimSpace(dir) == "" { return nil, errors.New("数据目录不能为空") }
	if err := os.MkdirAll(dir, 0o755); err != nil { return nil, fmt.Errorf("创建数据目录失败：%w", err) }
	abs, err := filepath.Abs(dir)
	if err != nil { return nil, fmt.Errorf("解析数据目录失败：%w", err) }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	lock, err := lockStoreFile(ctx, abs, storeMutationLock)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	ownerUID, lease, err := createStoreLease(abs)
	if err != nil {
		return nil, err
	}
	opened := false
	defer func() {
		if !opened {
			_ = lease.Close()
			_ = os.Remove(lease.Name())
		}
	}()
	db, meta, err := openLatestUnifiedVolume(ctx, abs)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite v1.6 事件分卷失败：%w", err)
	}

	s := &EngineStore{
		dir: abs, volumeLimit: unifiedVolumeSizeLimit, ownerUID: ownerUID, lease: lease,
		sessions: make(map[string]engineSession), background: make(map[int64]engineSession),
		settings: make(map[string]string), settingsPath: filepath.Join(abs, engineSettingsName),
		rotationStop: make(chan struct{}), rotationLoopDone: make(chan struct{}),
		archiveRetryAt: time.Now().Add(2 * time.Second),
	}
	s.bindVolume(db, meta)
	if err := s.loadSettings(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("读取新版设置文件失败：%w", err)
	}
	s.recorder = newUnifiedRecorder(s.writeActiveBatch)
	opened = true
	go s.rotationLoop()
	return s, nil
}

func (s *EngineStore) Dir() string { return s.dir }
func (s *EngineStore) Path() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.path
}
func (s *EngineStore) CurrentSessionUID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currentSession
}

func (s *EngineStore) SetCaptureKey(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed { s.captureKey = strings.TrimSpace(key) }
}

func protocolForEngineMode(mode, parameters string) (string, string) {
	switch Mode(mode) {
	case ModeSerial:
		return "serial", "SERIAL"
	case ModeTCPClient, ModeTCPServer:
		return "tcp", "TCP"
	case ModeUDPClient, ModeUDPServer:
		return "udp", "UDP"
	case ModeHTTPClient:
		return "http", "HTTP"
	case Mode("虚拟串口"):
		return "tcp", "TCP"
	case ModeSerialServer:
		if strings.Contains(strings.ToUpper(parameters), "PROTOCOL=UDP") { return "udp", "BRIDGE" }
		return "tcp", "BRIDGE"
	default:
		return "serial", "SERIAL"
	}
}

func makeEngineSession(mode, endpoint, parameters, uid string, startedAt int64) (engineSession, error) {
	protocol, transport := protocolForEngineMode(mode, parameters)
	config, err := json.Marshal(struct {
		Mode string `json:"mode"`
		Parameters string `json:"parameters"`
	}{Mode: mode, Parameters: parameters})
	if err != nil { return engineSession{}, fmt.Errorf("序列化会话配置失败：%w", err) }
	if uid == "" {
		uid, err = newUnifiedEventUID()
		if err != nil { return engineSession{}, err }
	}
	if startedAt <= 0 { startedAt = time.Now().UTC().UnixMilli() }
	return engineSession{
		uid: uid, protocol: protocol, transport: transport,
		target: endpoint, configJSON: string(config), startedAt: startedAt,
	}, nil
}

func (s *EngineStore) StartSession(mode, endpoint, parameters string) error {
	unlock, err := s.lockActive()
	if err != nil { return err }
	uid := s.captureKey
	s.captureKey = ""
	session, err := makeEngineSession(mode, endpoint, parameters, uid, time.Now().UTC().UnixMilli())
	if err != nil { unlock(); return err }
	if err := s.db.ensureSession(context.Background(), UnifiedSession{
		UID: session.uid, Protocol: session.protocol, Transport: session.transport,
		Target: session.target, ConfigJSON: session.configJSON, StartedAt: session.startedAt,
	}, s.ownerUID); err != nil {
		unlock()
		return fmt.Errorf("创建通信会话失败：%w", err)
	}
	s.sessions[session.uid] = session
	s.currentSession = session.uid
	unlock()

	_ = s.enqueueEvent(UnifiedEvent{
		SessionUID: session.uid, Protocol: session.protocol, Transport: session.transport,
		Target: session.target, ConfigJSON: session.configJSON, StartedAt: session.startedAt,
		Direction: "SYS", EventType: "CONNECT", Status: "INFO",
		CreatedAt: session.startedAt, Summary: "连接建立",
		MetaJSON: `{"source":"engine.connect"}`,
	})
	return nil
}

func (s *EngineStore) EndSession() {
	unlock, err := s.lockActive()
	if err != nil { return }
	defer unlock()
	_ = s.endSessionLocked(s.currentSession)
}

// EndSessionUID closes the specified session instead of whichever session
// happens to be current when an asynchronous disconnect finishes.
func (s *EngineStore) EndSessionUID(uid string) error {
	if strings.TrimSpace(uid) == "" {
		return nil
	}
	unlock, err := s.lockActive()
	if err != nil {
		return err
	}
	defer unlock()
	return s.endSessionLocked(uid)
}

// Caller must hold the EngineStore mutex and directory mutation lock.
func (s *EngineStore) endSessionLocked(uid string) error {
	if uid == "" {
		return nil
	}
	if _, exists := s.sessions[uid]; !exists {
		if s.currentSession == uid {
			s.currentSession = ""
		}
		return nil
	}
	if err := s.db.EndSession(context.Background(), uid, time.Now().UTC().UnixMilli()); err != nil {
		return err
	}
	delete(s.sessions, uid)
	if s.currentSession == uid {
		s.currentSession = ""
	}
	return nil
}

func (s *EngineStore) sessionForKey(key string) (engineSession, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if key != "" {
		session, ok := s.sessions[key]
		return session, ok
	}
	if s.currentSession != "" {
		session, ok := s.sessions[s.currentSession]
		return session, ok
	}
	return engineSession{}, false
}

func eventSummary(source, direction string, data []byte) string {
	if direction == "SYS" {
		message := strings.TrimSpace(string(data))
		if len(message) > 512 { message = message[:512] }
		if message != "" { return message }
	}
	if source == "" { source = direction }
	return fmt.Sprintf("%s %s %d bytes", source, direction, len(data))
}

func statusForSystemEvent(message string) (string, string) {
	lower := strings.ToLower(message)
	for _, marker := range []string{"错误", "失败", "超时", "异常", "拒绝", "error", "failed", "timeout"} {
		if strings.Contains(lower, marker) { return "ERROR", "ERROR" }
	}
	return "INFO", "DISCONNECT"
}

func (s *EngineStore) Record(packet Packet) error {
	session, ok := s.sessionForKey(packet.SessionKey)
	if !ok { return errors.New("未找到报文所属会话，拒绝写入孤立事件") }

	direction := packet.Direction
	if direction == "EVENT" { direction = "SYS" }
	eventType, status := "FRAME", "SUCCESS"
	if direction == "SYS" {
		status, eventType = statusForSystemEvent(string(packet.Data))
		if eventType == "DISCONNECT" && packet.Source != "断开" { eventType = "SYSTEM" }
	} else if session.protocol == "http" {
		if direction == "TX" { eventType = "HTTP_REQUEST" } else if direction == "RX" { eventType = "HTTP_RESPONSE" }
	}
	if packet.EventType != "" { eventType = packet.EventType }
	if packet.Status != "" { status = packet.Status }
	transport := packet.Transport
	if transport == "" { transport = session.transport }
	endpoint := packet.Endpoint
	if endpoint == "" { endpoint = session.target }
	createdAt := packet.Timestamp.UTC().UnixMilli()
	if packet.Timestamp.IsZero() { createdAt = time.Now().UTC().UnixMilli() }
	eventUID := packet.ID
	if eventUID == "" {
		var err error
		eventUID, err = newUnifiedEventUID()
		if err != nil { return err }
	}
	meta, err := json.Marshal(struct {
		Source string `json:"source"`
		PacketID string `json:"packet_id"`
	}{Source: packet.Source, PacketID: packet.ID})
	if err != nil { return err }
	return s.enqueueEvent(UnifiedEvent{
		EventUID: eventUID, SessionUID: session.uid, Protocol: session.protocol,
		Target: session.target, ConfigJSON: session.configJSON, StartedAt: session.startedAt,
		RequestID: packet.RequestID, Direction: direction, EventType: eventType, Status: status, Transport: transport,
		ConnectionID: packet.ConnectionID, Endpoint: endpoint, Leg: packet.Leg,
		CreatedAt: createdAt, RTTUS: packet.RTTUS, Payload: packet.Data, Summary: eventSummary(packet.Source, direction, packet.Data),
		MetaJSON: string(meta),
	})
}

func (s *EngineStore) enqueueEvent(event UnifiedEvent) error {
	for {
		s.mu.RLock()
		if s.closed { s.mu.RUnlock(); return errors.New("SQLite Recorder 已关闭") }
		if s.rotating {
			done:=s.rotationDone
			s.mu.RUnlock()
			if done==nil{return errors.New("SQLite 分卷切换状态无效")}
			<-done
			continue
		}
		rec:=s.recorder
		if rec==nil{s.mu.RUnlock();return errors.New("SQLite Recorder 已关闭")}
		result:=rec.Enqueue(event)
		s.mu.RUnlock()
		switch result {
		case EnqueueAccepted:
			return nil
		case EnqueueFull:
			return errors.New("SQLite 写入队列已满（4096），本条事件未入队")
		default:
			return errors.New("SQLite Recorder 已关闭或写入已停止")
		}
	}
}

func (s *EngineStore) RecentSessions(limit int) ([]SessionInfo, error) {
	unlock, err := s.lockActive()
	if err != nil {
		return nil, err
	}
	defer unlock()
	return s.db.RecentSessions(context.Background(), limit)
}

func (s *EngineStore) NewSession(mode, endpoint, parameters string) (int64, error) {
	unlock, err := s.lockActive()
	if err != nil { return 0, err }
	defer unlock()
	session, err := makeEngineSession(mode, endpoint, parameters, "", time.Now().UTC().UnixMilli())
	if err != nil { return 0, err }
	if err := s.db.ensureSession(context.Background(), UnifiedSession{
		UID: session.uid, Protocol: session.protocol, Transport: session.transport,
		Target: session.target, ConfigJSON: session.configJSON, StartedAt: session.startedAt,
	}, s.ownerUID); err != nil {
		return 0, fmt.Errorf("创建后台会话失败：%w", err)
	}
	s.nextBackground++
	handle := s.nextBackground
	s.background[handle] = session
	return handle, nil
}

func (s *EngineStore) ReceivedForSession(handle int64, source string, data []byte) error {
	s.mu.RLock()
	session, ok := s.background[handle]
	s.mu.RUnlock()
	if !ok { return nil }
	direction := "RX"
	if strings.Contains(source, "发送") { direction = "TX" }
	meta, err := json.Marshal(struct {
		Source string `json:"source"`
		BackgroundSession int64 `json:"background_session"`
	}{Source: source, BackgroundSession: handle})
	if err != nil { return err }
	return s.enqueueEvent(UnifiedEvent{
		SessionUID: session.uid, Protocol: session.protocol, Transport: session.transport,
		Target: session.target, ConfigJSON: session.configJSON, StartedAt: session.startedAt,
		Direction: direction, EventType: "FRAME", Status: "SUCCESS",
		ConnectionID: "vserial-" + session.uid, Endpoint: session.target,
		Leg: "network", CreatedAt: time.Now().UTC().UnixMilli(), Payload: data,
		Summary: eventSummary(source, direction, data), MetaJSON: string(meta),
	})
}

func (s *EngineStore) EndSessionID(handle int64) {
	unlock, err := s.lockActive()
	if err != nil { return }
	defer unlock()
	session, ok := s.background[handle]
	delete(s.background, handle)
	if ok {
		_ = s.db.EndSession(context.Background(), session.uid, time.Now().UTC().UnixMilli())
		delete(s.sessions, session.uid)
	}
}

func (s *EngineStore) loadSettings() error {
	data, err := readBoundedRegularFile(s.settingsPath, engineSettingsMaxBytes)
	if os.IsNotExist(err) || (err == nil && len(data) == 0) {
		s.settings = make(map[string]string)
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取新版设置文件失败：%w", err)
	}
	var settings map[string]string
	if err := json.Unmarshal(data, &settings); err != nil {
		return fmt.Errorf("解析 %s：%w", filepath.Base(s.settingsPath), err)
	}
	if settings == nil {
		settings = make(map[string]string)
	}
	s.settings = settings
	return nil
}

func (s *EngineStore) GetSetting(key string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	lock, err := lockStoreFile(ctx, s.dir, storeMutationLock)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		defer lock.Close()
		_ = s.loadSettings()
	}
	return s.settings[key]
}

func (s *EngineStore) SetSetting(key, value string) error {
	if strings.TrimSpace(key) == "" { return errors.New("设置键不能为空") }
	if int64(len(key)) > engineSettingsMaxBytes || int64(len(value)) > engineSettingsMaxBytes {
		return fmt.Errorf("设置键或设置值超过 %d 字节上限", engineSettingsMaxBytes)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	lock, err := lockStoreFile(ctx, s.dir, storeMutationLock)
	if err != nil { return err }
	defer lock.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed { return errors.New("SQLite EngineStore 已关闭") }
	if err := s.loadSettings(); err != nil { return err }
	previous, existed := s.settings[key]
	persisted := false
	defer func() {
		if persisted {
			return
		}
		if existed {
			s.settings[key] = previous
		} else {
			delete(s.settings, key)
		}
	}()
	s.settings[key] = value
	data, err := json.MarshalIndent(s.settings, "", "  ")
	if err != nil { return err }
	if int64(len(data)) > engineSettingsMaxBytes {
		return fmt.Errorf("设置文件超过 %d 字节上限", engineSettingsMaxBytes)
	}
	f, err := os.CreateTemp(s.dir, ".commbox-settings-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.settingsPath); err != nil {
		return err
	}
	persisted = true
	return nil
}

type failedBatchSidecar struct {
	FormatVersion int `json:"format_version"`
	StoreUID string `json:"store_uid"`
	VolumeID string `json:"volume_id"`
	CreatedAt int64 `json:"created_at"`
	Events []UnifiedEvent `json:"events"`
	SHA256 string `json:"sha256"`
	ChecksumVerified bool `json:"-"`
}

func writeFailedBatchSidecar(dir string, db *UnifiedDB, events []UnifiedEvent) (string, error) {
	return writeFailedBatchSidecarContext(context.Background(), dir, db, events)
}

func writeFailedBatchSidecarContext(ctx context.Context, dir string, db *UnifiedDB, events []UnifiedEvent) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	for at := time.Now().UTC().UnixMilli(); ; at++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		path, err := writeFailedBatchSidecarAtLimitContext(ctx, dir, db, events, at, maxFailedBatchRecoveryBytes)
		if !os.IsExist(err) {
			return path, err
		}
	}
}

var errFailedBatchSidecarTooLarge = errors.New("失败批次 sidecar 超过大小上限")

type sidecarLimitWriter struct {
	ctx context.Context
	writer io.Writer
	remaining int64
	limit int64
}

func (w *sidecarLimitWriter) Write(p []byte) (int, error) {
	if w.ctx != nil {
		if err := w.ctx.Err(); err != nil {
			return 0, err
		}
	}
	if int64(len(p)) > w.remaining {
		return 0, fmt.Errorf("%w：上限 %d bytes", errFailedBatchSidecarTooLarge, w.limit)
	}
	n, err := w.writer.Write(p)
	w.remaining -= int64(n)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	return n, err
}

func (w *sidecarLimitWriter) writeJSONValue(value any) error {
	if w.ctx != nil {
		if err := w.ctx.Err(); err != nil {
			return err
		}
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if w.ctx != nil {
		if err := w.ctx.Err(); err != nil {
			return err
		}
	}
	_, err = w.Write(data)
	return err
}

func estimateFailedBatchEventJSONBytes(event UnifiedEvent, limit int64) (int64, error) {
	// JSON string escaping can expand each source byte to at most six bytes.
	// Base64 payload expansion is exact. This conservative preflight bounds
	// per-event Marshal allocation before we encode it.
	stringsToCheck := []string{
		event.EventUID, event.SessionUID, event.Protocol, event.Target,
		event.ConfigJSON, event.RequestID, event.Direction, event.EventType,
		event.Status, event.Transport, event.ConnectionID, event.Endpoint,
		event.Leg, event.Summary, event.MetaJSON,
	}
	estimate := int64(512) // field names, punctuation, and integer values
	for _, value := range stringsToCheck {
		length := int64(len(value))
		if length > (limit-estimate)/6 {
			return 0, errFailedBatchSidecarTooLarge
		}
		estimate += length * 6
	}
	payloadLength := int64(len(event.Payload))
	remaining := limit - estimate
	if payloadLength > remaining {
		return 0, errFailedBatchSidecarTooLarge
	}
	base64Length := (payloadLength/3)*4
	if payloadLength%3 != 0 {
		base64Length += 4
	}
	if base64Length > remaining {
		return 0, errFailedBatchSidecarTooLarge
	}
	return estimate + base64Length, nil
}

func writeFailedBatchSidecarAt(dir string, db *UnifiedDB, events []UnifiedEvent, createdAt int64) (string, error) {
	return writeFailedBatchSidecarAtLimit(dir, db, events, createdAt, maxFailedBatchRecoveryBytes)
}

// writeFailedBatchSidecarAtLimit streams JSON through a hard byte limit. The
// injected limit keeps boundary tests small; production always uses the same
// 256 MiB limit enforced by the recovery reader.
func writeFailedBatchSidecarAtLimit(dir string, db *UnifiedDB, events []UnifiedEvent, createdAt, limit int64) (string, error) {
	return writeFailedBatchSidecarAtLimitContext(context.Background(), dir, db, events, createdAt, limit)
}

func writeFailedBatchSidecarAtLimitContext(ctx context.Context, dir string, db *UnifiedDB, events []UnifiedEvent, createdAt, limit int64) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(events) == 0 { return "", nil }
	if len(events) > maxFailedBatchRecoveryEvents {
		return "", fmt.Errorf("失败批次事件数量超过上限：%d（上限 %d）", len(events), maxFailedBatchRecoveryEvents)
	}
	if limit <= 0 { return "", fmt.Errorf("失败批次 sidecar 大小上限无效：%d", limit) }
	meta, err := db.VolumeMetadata(ctx)
	if err != nil { return "", err }
	sidecar := failedBatchSidecar{
		FormatVersion: 2, StoreUID: meta.StoreUID, VolumeID: meta.VolumeID,
		CreatedAt: createdAt, Events: events,
	}
	name := fmt.Sprintf("commbox-failed-batch-%d.json", sidecar.CreatedAt)
	path := filepath.Join(dir, name)
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil { return "", err }
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	checksum := sha256.New()
	limited := &sidecarLimitWriter{ctx: ctx, writer: io.MultiWriter(f, checksum), remaining: limit, limit: limit}
	// Write the envelope and each event separately. json.Encoder.Encode(sidecar)
	// marshals the entire event slice into one large temporary buffer before
	// writing; per-event encoding bounds peak memory while preserving the exact
	// JSON schema and base64 []byte representation used by the recovery reader.
	header, err := json.Marshal(struct {
		FormatVersion int `json:"format_version"`
		StoreUID string `json:"store_uid"`
		VolumeID string `json:"volume_id"`
		CreatedAt int64 `json:"created_at"`
	}{sidecar.FormatVersion, sidecar.StoreUID, sidecar.VolumeID, sidecar.CreatedAt})
	if err != nil {
		cleanup()
		return "", err
	}
	if len(header) == 0 || header[len(header)-1] != '}' {
		cleanup()
		return "", errors.New("生成失败批次 sidecar 头部失败")
	}
	if _, err := limited.Write(header[:len(header)-1]); err != nil {
		cleanup()
		return "", err
	}
	if _, err := limited.Write([]byte(`,"events":[`)); err != nil {
		cleanup()
		return "", err
	}
	for i, event := range sidecar.Events {
		if err := ctx.Err(); err != nil {
			cleanup()
			return "", err
		}
		if _, err := estimateFailedBatchEventJSONBytes(event, limit); err != nil {
			cleanup()
			return "", fmt.Errorf("失败批次第 %d 条事件超过 sidecar 安全编码上限：%w", i+1, err)
		}
		if i > 0 {
			if _, err := limited.Write([]byte{','}); err != nil {
				cleanup()
				return "", err
			}
		}
		if err := limited.writeJSONValue(event); err != nil {
			cleanup()
			return "", err
		}
	}
	if _, err := limited.Write([]byte("]")); err != nil {
		cleanup()
		return "", err
	}
	if err := ctx.Err(); err != nil {
		cleanup()
		return "", err
	}
	if _, err := checksum.Write([]byte("}")); err != nil {
		cleanup()
		return "", err
	}
	sidecar.SHA256 = hex.EncodeToString(checksum.Sum(nil))
	limited.writer = f
	if _, err := limited.Write([]byte(",\"sha256\":\"" + sidecar.SHA256 + "\"}")); err != nil {
		cleanup()
		return "", err
	}
	if err := ctx.Err(); err != nil {
		cleanup()
		return "", err
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := ctx.Err(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	// Publish atomically without replacing an existing recovery record.
	// Rename is not safe here: on Unix it replaces an existing destination.
	if err := os.Link(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Remove(tmp); err != nil {
		// The final link is already durable. Return its path so Close can cache
		// it and retry only temporary-file cleanup, never write a duplicate.
		return path, fmt.Errorf("清理失败批次 sidecar 临时文件失败：%w", err)
	}
	return path, nil
}

func digestFailedBatchSidecar(path string) (string, error) {
	return digestFailedBatchSidecarContext(context.Background(), path)
}

func digestFailedBatchSidecarContext(ctx context.Context, path string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	file, err := openRegularFile(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	written, err := copyWithContext(ctx, hash, io.LimitReader(file, maxFailedBatchRecoveryBytes+1))
	if err != nil {
		return "", err
	}
	if written <= 0 || written > maxFailedBatchRecoveryBytes {
		return "", fmt.Errorf("失败批次 sidecar 大小无效：%d bytes", written)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (s *EngineStore) RecorderStats() RecorderStats {
	s.mu.RLock()
	rec := s.recorder
	s.mu.RUnlock()
	if rec == nil { return RecorderStats{} }
	return rec.Stats()
}

func (s *EngineStore) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return s.closeWithContext(ctx)
}

// closeWithContext performs a retryable shutdown. A timeout or persistence
// failure leaves the DB and lease available for a later Close attempt.
func (s *EngineStore) closeWithContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := s.closeMu.LockContext(ctx); err != nil {
		return fmt.Errorf("等待 SQLite EngineStore 关闭操作超时，可稍后重试：%w", err)
	}
	defer s.closeMu.Unlock()
	if s.closeComplete {
		return s.closeErr
	}

	s.mu.Lock()
	s.closed = true // stop accepting new events, but do not imply shutdown completed
	if !s.rotationStopped {
		if s.rotationStop != nil {
			close(s.rotationStop)
		}
		s.rotationStopped = true
	}
	loopDone := s.rotationLoopDone
	s.mu.Unlock()

	if loopDone != nil {
		select {
		case <-loopDone:
		case <-ctx.Done():
			return fmt.Errorf("等待 SQLite 分卷后台任务退出超时：%w", ctx.Err())
		}
	}

	// Serialize shutdown with diagnostic export and volume rollover. Export holds
	// rotationMu while reading immutable volume files but does not hold s.mu.
	if err := s.rotationMu.LockContext(ctx); err != nil {
		return fmt.Errorf("等待 SQLite 分卷/诊断操作结束超时；数据库连接和 Lease 保持打开，可重试关闭：%w", err)
	}
	defer s.rotationMu.Unlock()

	recorderErr := s.recorder.Close(ctx)
	if ctx.Err() != nil {
		return fmt.Errorf("关闭 SQLite Recorder 超时；数据库连接和 Lease 保持打开，可重试关闭：%w", ctx.Err())
	}

	// Wait until every in-flight direct DB operation has released the
	// directory mutation lock before inspecting the active volume or closing it.
	lock, err := lockStoreFile(ctx, s.dir, storeMutationLock)
	if err != nil {
		return errors.Join(recorderErr, fmt.Errorf("关闭 SQLite 前获取存储锁失败；数据库连接和 Lease 保持打开：%w", err))
	}
	defer lock.Close()

	db := s.db
	if db == nil {
		return errors.Join(recorderErr, errors.New("SQLite EngineStore 数据库连接为空，Lease 保持打开"))
	}
	if recorderErr != nil && s.failedBatchSidecarPath == "" {
		events := s.recorder.FailedEvents()
		stats := s.recorder.Stats()
		if int64(len(events)) != stats.Uncommitted {
			return errors.Join(recorderErr, fmt.Errorf("失败批次对账不一致：sidecar 事件 %d 条，未提交统计 %d 条；数据库连接和 Lease 保持打开", len(events), stats.Uncommitted))
		}
		if len(events) > 0 {
			meta, metaErr := db.VolumeMetadata(ctx)
			if metaErr != nil {
				return errors.Join(recorderErr, fmt.Errorf("读取失败批次存储身份失败；数据库连接和 Lease 保持打开：%w", metaErr))
			}
			path, sidecarErr := writeFailedBatchSidecarContext(ctx, s.dir, db, events)
			if path != "" {
				s.failedBatchSidecarPath = path
				s.failedBatchSidecarStoreUID = meta.StoreUID
				s.failedBatchSidecarVolumeID = meta.VolumeID
				s.failedBatchSidecarEvents = int64(len(events))
				digest, digestErr := digestFailedBatchSidecarContext(ctx, path)
				if digestErr != nil {
					return errors.Join(recorderErr, sidecarErr, fmt.Errorf("计算失败批次 sidecar SHA256 失败；数据库连接和 Lease 保持打开：%w", digestErr))
				}
				s.failedBatchSidecarSHA256 = digest
			}
			if sidecarErr != nil {
				return errors.Join(recorderErr, fmt.Errorf("写入失败批次 sidecar 失败；数据库连接和 Lease 保持打开，可重试关闭：%w", sidecarErr))
			}
			recorderErr = fmt.Errorf("SQLite Recorder 关闭失败，未提交批次已保存在 %s：%w", path, recorderErr)
		} else if stats.Uncommitted > 0 {
			return fmt.Errorf("%w；存在 %d 条未提交事件但没有可持久化的失败批次，数据库连接和 Lease 保持打开", recorderErr, stats.Uncommitted)
		}
	}

	if s.failedBatchSidecarPath != "" {
		// Re-validate the persisted recovery file on every Close retry. The DB
		// may already have been closed by a previous attempt that then failed
		// while releasing the lease; never release the remaining lease if the
		// only copy of uncommitted events has disappeared or become corrupt.
		sidecar, verifyErr := readFailedBatchSidecarContext(ctx, s.failedBatchSidecarPath)
		if verifyErr != nil {
			return errors.Join(recorderErr, fmt.Errorf("失败批次 sidecar 复核失败；数据库和 Lease 保持现状，可重试：%w", verifyErr))
		}
		if sidecar.StoreUID != s.failedBatchSidecarStoreUID ||
			sidecar.VolumeID != s.failedBatchSidecarVolumeID ||
			int64(len(sidecar.Events)) != s.failedBatchSidecarEvents {
			return errors.Join(recorderErr, errors.New("失败批次 sidecar 身份或事件数量与首次持久化记录不一致；数据库和 Lease 保持现状"))
		}
		digest, digestErr := digestFailedBatchSidecarContext(ctx, s.failedBatchSidecarPath)
		if digestErr != nil {
			return errors.Join(recorderErr, fmt.Errorf("计算失败批次 sidecar SHA256 失败；数据库和 Lease 保持现状：%w", digestErr))
		}
		if s.failedBatchSidecarSHA256 == "" {
			s.failedBatchSidecarSHA256 = digest
		} else if digest != s.failedBatchSidecarSHA256 {
			return errors.Join(recorderErr, errors.New("失败批次 sidecar SHA256 与首次持久化记录不一致；数据库和 Lease 保持现状"))
		}
		if err := os.Remove(s.failedBatchSidecarPath + ".tmp"); err != nil && !os.IsNotExist(err) {
			return errors.Join(recorderErr, fmt.Errorf("清理失败批次 sidecar 临时文件失败；数据库连接和 Lease 保持打开：%w", err))
		}
	}

	// The directory mutation lock remains held through DB close and lease cleanup.
	if db == nil {
		return errors.Join(recorderErr, errors.New("SQLite EngineStore 数据库连接为空，Lease 保持打开"))
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(recorderErr, fmt.Errorf("SQLite EngineStore 关闭期限已到；数据库连接和 Lease 保持打开，可重试：%w", err))
	}
	if err := db.Close(); err != nil {
		return errors.Join(recorderErr, fmt.Errorf("关闭 SQLite 数据库失败；Lease 保持打开，可重试：%w", err))
	}

	if s.lease != nil && !s.leaseClosed {
		if err := s.lease.Close(); err != nil {
			// os.File.Close invalidates the descriptor even when it reports an
			// underlying close error; a later Close retry can finish file cleanup.
			s.leaseClosed = true
			return errors.Join(recorderErr, fmt.Errorf("关闭 SQLite Lease 文件描述符失败，可重试清理：%w", err))
		}
		s.leaseClosed = true
	}
	if s.lease != nil {
		if err := os.Remove(s.lease.Name()); err != nil && !os.IsNotExist(err) {
			return errors.Join(recorderErr, fmt.Errorf("删除 SQLite Lease 文件失败，可重试清理：%w", err))
		}
	}

	s.closeComplete = true
	s.closeErr = recorderErr
	return recorderErr
}
