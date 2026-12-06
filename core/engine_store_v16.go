package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

)

const (
	engineVolumeFilename = "commbox-volume-v2-000001.sqlite3"
	engineSettingsName   = "commbox-settings-v2.json"
)

type engineSession struct {
	uid, mode, protocol, transport, target, configJSON string
	startedAt int64
}

type EngineStore struct {
	mu sync.RWMutex
	db *UnifiedDB
	recorder *UnifiedRecorder
	dir, path string
	captureKey, currentSession string
	sessions map[string]engineSession
	background map[int64]engineSession
	nextBackground int64
	settings map[string]string
	settingsPath string
	closed bool
}

func OpenEngineStore(dir string) (*EngineStore, error) {
	if strings.TrimSpace(dir) == "" { return nil, errors.New("数据目录不能为空") }
	if err := os.MkdirAll(dir, 0o755); err != nil { return nil, fmt.Errorf("创建数据目录失败：%w", err) }
	abs, err := filepath.Abs(dir)
	if err != nil { return nil, fmt.Errorf("解析数据目录失败：%w", err) }
	path := filepath.Join(abs, engineVolumeFilename)
	db, err := OpenUnifiedDB(context.Background(), path)
	if err != nil { return nil, fmt.Errorf("打开 SQLite v1.6 事件数据库失败：%w", err) }
	rec, err := NewUnifiedRecorder(db)
	if err != nil { _ = db.Close(); return nil, err }

	s := &EngineStore{
		db: db, recorder: rec, dir: abs, path: path,
		sessions: make(map[string]engineSession), background: make(map[int64]engineSession),
		settings: make(map[string]string), settingsPath: filepath.Join(abs, engineSettingsName),
	}
	if err := s.loadSettings(); err != nil {
		_ = rec.Close(context.Background())
		_ = db.Close()
		return nil, fmt.Errorf("读取新版设置文件失败：%w", err)
	}
	return s, nil
}

func (s *EngineStore) Dir() string { return s.dir }
func (s *EngineStore) Path() string { return s.path }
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
		uid: uid, mode: mode, protocol: protocol, transport: transport,
		target: endpoint, configJSON: string(config), startedAt: startedAt,
	}, nil
}

func (s *EngineStore) StartSession(mode, endpoint, parameters string) error {
	s.mu.Lock()
	if s.closed { s.mu.Unlock(); return errors.New("SQLite EngineStore 已关闭") }
	uid := s.captureKey
	s.captureKey = ""
	s.mu.Unlock()

	session, err := makeEngineSession(mode, endpoint, parameters, uid, time.Now().UTC().UnixMilli())
	if err != nil { return err }
	if err := s.db.EnsureSession(context.Background(), UnifiedSession{
		UID: session.uid, Protocol: session.protocol, Transport: session.transport,
		Target: session.target, ConfigJSON: session.configJSON, StartedAt: session.startedAt,
	}); err != nil { return fmt.Errorf("创建通信会话失败：%w", err) }

	s.mu.Lock()
	if s.closed { s.mu.Unlock(); return errors.New("SQLite EngineStore 已关闭") }
	s.sessions[session.uid] = session
	s.currentSession = session.uid
	s.mu.Unlock()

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
	s.mu.Lock()
	uid := s.currentSession
	s.currentSession = ""
	_, ok := s.sessions[uid]
	s.mu.Unlock()
	if !ok || uid == "" { return }
	if err := s.db.EndSession(context.Background(), uid, time.Now().UTC().UnixMilli()); err != nil && !errors.Is(err, context.Canceled) {
		// The caller's existing API is intentionally void; Close reports recorder failures.
	}
}

func (s *EngineStore) sessionForKey(key string) (engineSession, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if key != "" {
		if session, ok := s.sessions[key]; ok { return session, true }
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
	s.mu.RLock()
	rec, closed := s.recorder, s.closed
	s.mu.RUnlock()
	if closed || rec == nil { return errors.New("SQLite Recorder 已关闭") }
	switch rec.Enqueue(event) {
	case EnqueueAccepted:
		return nil
	case EnqueueFull:
		return errors.New("SQLite 写入队列已满（4096），本条事件未入队")
	default:
		return errors.New("SQLite Recorder 已关闭或写入已停止")
	}
}

func (s *EngineStore) RecentSessions(limit int) ([]SessionInfo, error) {
	return s.db.RecentSessions(context.Background(), limit)
}

func (s *EngineStore) NewSession(mode, endpoint, parameters string) (int64, error) {
	s.mu.RLock()
	closed := s.closed
	s.mu.RUnlock()
	if closed { return 0, errors.New("SQLite EngineStore 已关闭") }
	session, err := makeEngineSession(mode, endpoint, parameters, "", time.Now().UTC().UnixMilli())
	if err != nil { return 0, err }
	if err := s.db.EnsureSession(context.Background(), UnifiedSession{
		UID: session.uid, Protocol: session.protocol, Transport: session.transport,
		Target: session.target, ConfigJSON: session.configJSON, StartedAt: session.startedAt,
	}); err != nil { return 0, fmt.Errorf("创建后台会话失败：%w", err) }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed { return 0, errors.New("SQLite EngineStore 已关闭") }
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
		ConnectionID: fmt.Sprintf("vserial-%d", handle), Endpoint: session.target,
		Leg: "network", CreatedAt: time.Now().UTC().UnixMilli(), Payload: data,
		Summary: eventSummary(source, direction, data), MetaJSON: string(meta),
	})
}

func (s *EngineStore) EndSessionID(handle int64) {
	s.mu.Lock()
	session, ok := s.background[handle]
	delete(s.background, handle)
	s.mu.Unlock()
	if ok {
		_ = s.db.EndSession(context.Background(), session.uid, time.Now().UTC().UnixMilli())
	}
}

func (s *EngineStore) loadSettings() error {
	data, err := os.ReadFile(s.settingsPath)
	if os.IsNotExist(err) { return nil }
	if err != nil { return err }
	if len(data) == 0 { return nil }
	var settings map[string]string
	if err := json.Unmarshal(data, &settings); err != nil { return fmt.Errorf("解析 %s：%w", filepath.Base(s.settingsPath), err) }
	if settings == nil { settings = make(map[string]string) }
	s.settings = settings
	return nil
}

func (s *EngineStore) GetSetting(key string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings[key]
}

func (s *EngineStore) SetSetting(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed { return errors.New("SQLite EngineStore 已关闭") }
	if strings.TrimSpace(key) == "" { return errors.New("设置键不能为空") }
	s.settings[key] = value
	data, err := json.MarshalIndent(s.settings, "", "  ")
	if err != nil { return err }
	tmp := s.settingsPath + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil { return err }
	if _, err = f.Write(data); err != nil { _ = f.Close(); _ = os.Remove(tmp); return err }
	if err = f.Sync(); err != nil { _ = f.Close(); _ = os.Remove(tmp); return err }
	if err = f.Close(); err != nil { _ = os.Remove(tmp); return err }
	if err = os.Rename(tmp, s.settingsPath); err != nil { _ = os.Remove(tmp); return err }
	return nil
}

type failedBatchSidecar struct {
	FormatVersion int `json:"format_version"`
	StoreUID string `json:"store_uid"`
	VolumeID string `json:"volume_id"`
	CreatedAt int64 `json:"created_at"`
	Events []UnifiedEvent `json:"events"`
}

func writeFailedBatchSidecar(dir string, db *UnifiedDB, events []UnifiedEvent) (string, error) {
	if len(events) == 0 { return "", nil }
	meta, err := db.VolumeMetadata(context.Background())
	if err != nil { return "", err }
	sidecar := failedBatchSidecar{
		FormatVersion: 1, StoreUID: meta.StoreUID, VolumeID: meta.VolumeID,
		CreatedAt: time.Now().UTC().UnixMilli(), Events: events,
	}
	data, err := json.Marshal(sidecar)
	if err != nil { return "", err }
	name := fmt.Sprintf("commbox-failed-batch-%d.json", sidecar.CreatedAt)
	path := filepath.Join(dir, name)
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil { return "", err }
	if _, err := f.Write(data); err != nil { _ = f.Close(); _ = os.Remove(tmp); return "", err }
	if err := f.Sync(); err != nil { _ = f.Close(); _ = os.Remove(tmp); return "", err }
	if err := f.Close(); err != nil { _ = os.Remove(tmp); return "", err }
	if err := os.Rename(tmp, path); err != nil { _ = os.Remove(tmp); return "", err }
	return path, nil
}

func (s *EngineStore) RecorderStats() RecorderStats {
	s.mu.RLock()
	rec := s.recorder
	s.mu.RUnlock()
	if rec == nil { return RecorderStats{} }
	return rec.Stats()
}

func (s *EngineStore) Close() error {
	s.mu.Lock()
	if s.closed { s.mu.Unlock(); return nil }
	s.closed = true
	rec, db := s.recorder, s.db
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	err := rec.Close(ctx)
	ctxErr := ctx.Err()
	cancel()
	if err != nil {
		if ctxErr != nil {
			return fmt.Errorf("关闭 SQLite Recorder 超时；数据库连接保持打开以避免并发关闭：%w", ctxErr)
		}
		sidecarPath, sidecarErr := writeFailedBatchSidecar(s.dir, db, rec.FailedEvents())
		if sidecarErr != nil {
			_ = db.Close()
			return errors.Join(fmt.Errorf("SQLite Recorder 关闭失败：%w", err), fmt.Errorf("写入失败批次 sidecar 失败：%w", sidecarErr))
		}
		_ = db.Close()
		return fmt.Errorf("SQLite Recorder 关闭失败，未提交批次已保存在 %s：%w", sidecarPath, err)
	}
	return db.Close()
}
