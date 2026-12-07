package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxFailedBatchRecoveryEvents = 4196
	failedBatchRecoveryQueryChunk = 400
	failedBatchRecoveryWriteChunk = 100
	maxFailedBatchRecoveryBytes = int64(256 << 20)
)

// FailedBatchRecoveryResult describes an explicit, reconciled recovery. The
// original sidecar is retained for audit; rerunning recovery is idempotent.
type FailedBatchRecoveryResult struct {
	SidecarPath          string `json:"sidecar_path"`
	TotalEvents          int    `json:"total_events"`
	AlreadyPresentEvents int    `json:"already_present_events"`
	RecoveredEvents      int    `json:"recovered_events"`
	TargetVolumeID       string `json:"target_volume_id"`
	ChecksumVerified     bool     `json:"checksum_verified"`
	Warnings             []string `json:"warnings,omitempty"`
}

func resolveFailedBatchSidecarPath(dir, supplied string) (string, error) {
	if strings.TrimSpace(supplied) == "" {
		return "", errors.New("失败批次 sidecar 路径不能为空")
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	path, err := filepath.Abs(supplied)
	if err != nil {
		return "", err
	}
	if filepath.Dir(path) != root {
		return "", errors.New("失败批次 sidecar 必须位于当前 SQLite 数据目录")
	}
	name := filepath.Base(path)
	if !strings.HasPrefix(name, "commbox-failed-batch-") || !strings.HasSuffix(name, ".json") {
		return "", errors.New("失败批次文件名格式无效")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("失败批次 sidecar 必须是普通文件，不接受符号链接或目录")
	}
	if info.Size() <= 0 || info.Size() > maxFailedBatchRecoveryBytes {
		return "", fmt.Errorf("失败批次 sidecar 大小无效：%d bytes（上限 %d bytes）", info.Size(), maxFailedBatchRecoveryBytes)
	}
	return path, nil
}

func verifyFailedBatchSidecarChecksum(data []byte, expected string) error {
	if !isSHA256Hex(expected) {
		return errors.New("失败批次 sidecar 缺少有效 SHA-256")
	}
	marker := []byte(",\"sha256\":\"")
	index := bytes.LastIndex(data, marker)
	if index < 0 {
		return errors.New("失败批次 sidecar 缺少嵌入式 SHA-256")
	}
	valueStart := index + len(marker)
	if len(data) != valueStart+sha256.Size*2+2 || string(data[valueStart+sha256.Size*2:]) != "\"}" {
		return errors.New("失败批次 sidecar SHA-256 尾部格式无效")
	}
	if string(data[valueStart:valueStart+sha256.Size*2]) != expected {
		return errors.New("失败批次 sidecar 内嵌 SHA-256 与 JSON 字段不一致")
	}
	base := make([]byte, index+1)
	copy(base, data[:index])
	base[index] = '}'
	digest := sha256.Sum256(base)
	if hex.EncodeToString(digest[:]) != expected {
		return errors.New("失败批次 sidecar SHA-256 校验失败")
	}
	return nil
}

func readFailedBatchSidecar(path string) (failedBatchSidecar, error) {
	return readFailedBatchSidecarContext(context.Background(), path)
}

func readFailedBatchSidecarContext(ctx context.Context, path string) (failedBatchSidecar, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var sidecar failedBatchSidecar
	data, err := readBoundedRegularFileWithContext(ctx, path, maxFailedBatchRecoveryBytes)
	if err != nil {
		return sidecar, fmt.Errorf("读取失败批次 sidecar 失败：%w", err)
	}
	if err := ctx.Err(); err != nil {
		return sidecar, err
	}
	if err := json.Unmarshal(data, &sidecar); err != nil {
		return sidecar, fmt.Errorf("失败批次 sidecar JSON 无效：%w", err)
	}
	if err := ctx.Err(); err != nil {
		return sidecar, err
	}
	switch sidecar.FormatVersion {
	case 1:
		if sidecar.SHA256 != "" {
			return sidecar, errors.New("旧版失败批次 sidecar 不应包含 SHA-256 字段")
		}
		sidecar.ChecksumVerified = false
	case 2:
		if err := verifyFailedBatchSidecarChecksum(data, sidecar.SHA256); err != nil {
			return sidecar, err
		}
		sidecar.ChecksumVerified = true
	default:
		return sidecar, fmt.Errorf("不支持的失败批次 sidecar 版本：%d", sidecar.FormatVersion)
	}
	if strings.TrimSpace(sidecar.StoreUID) == "" || strings.TrimSpace(sidecar.VolumeID) == "" || sidecar.CreatedAt <= 0 {
		return sidecar, errors.New("失败批次 sidecar 缺少存储身份或创建时间")
	}
	if len(sidecar.Events) == 0 || len(sidecar.Events) > maxFailedBatchRecoveryEvents {
		return sidecar, fmt.Errorf("失败批次事件数量无效：%d", len(sidecar.Events))
	}
	seen := make(map[string]struct{}, len(sidecar.Events))
	for i := range sidecar.Events {
		event := normalizeFailedBatchRecoveryEvent(sidecar.Events[i])
		if _, ok := seen[event.EventUID]; ok {
			return sidecar, fmt.Errorf("失败批次包含重复 event_uid：%s", event.EventUID)
		}
		seen[event.EventUID] = struct{}{}
		if err := event.validate(); err != nil {
			return sidecar, fmt.Errorf("失败批次第 %d 条事件无效：%w", i+1, err)
		}
		sidecar.Events[i] = event
	}
	return sidecar, nil
}

func normalizeFailedBatchRecoveryEvent(event UnifiedEvent) UnifiedEvent {
	if event.EventType == "" {
		event.EventType = defaultEventType(event.Direction)
	}
	if event.ConfigJSON == "" {
		event.ConfigJSON = "{}"
	}
	if event.MetaJSON == "" {
		event.MetaJSON = "{}"
	}
	if event.Payload == nil {
		event.Payload = []byte{}
	} else {
		event.Payload = append([]byte(nil), event.Payload...)
	}
	if event.RTTUS != nil {
		value := *event.RTTUS
		event.RTTUS = &value
	}
	return event
}

func sameFailedBatchRecoveryEvent(a, b UnifiedEvent) bool {
	a = normalizeFailedBatchRecoveryEvent(a)
	b = normalizeFailedBatchRecoveryEvent(b)
	if a.EventUID != b.EventUID ||
		a.SessionUID != b.SessionUID ||
		a.Protocol != b.Protocol ||
		a.Target != b.Target ||
		a.ConfigJSON != b.ConfigJSON ||
		a.StartedAt != b.StartedAt ||
		a.RequestID != b.RequestID ||
		a.Direction != b.Direction ||
		a.EventType != b.EventType ||
		a.Status != b.Status ||
		a.Transport != b.Transport ||
		a.ConnectionID != b.ConnectionID ||
		a.Endpoint != b.Endpoint ||
		a.Leg != b.Leg ||
		a.CreatedAt != b.CreatedAt ||
		a.Summary != b.Summary ||
		a.MetaJSON != b.MetaJSON ||
		!bytes.Equal(a.Payload, b.Payload) {
		return false
	}
	if a.RTTUS == nil || b.RTTUS == nil {
		return a.RTTUS == nil && b.RTTUS == nil
	}
	return *a.RTTUS == *b.RTTUS
}

func reconcileFailedBatchEventsInVolume(ctx context.Context, volumeName string, db *sql.DB, events []UnifiedEvent, expected map[string]UnifiedEvent, existing map[string]string) error {
	for offset := 0; offset < len(events); offset += failedBatchRecoveryQueryChunk {
		end := min(offset+failedBatchRecoveryQueryChunk, len(events))
		chunk := events[offset:end]
		placeholders := strings.TrimRight(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk))
		for _, event := range chunk {
			args = append(args, event.EventUID)
		}
		query := `SELECT e.event_uid,s.session_uid,s.protocol,s.target,s.config_json,s.started_at,
			COALESCE(e.request_id,''),e.direction,e.event_type,e.status,e.transport,e.connection_id,
			e.endpoint,e.leg,e.created_at,e.rtt_us,e.payload_len,e.summary,e.meta_json,p.event_id,p.raw_bytes
			FROM events e JOIN sessions s ON s.id=e.session_id
			LEFT JOIN event_payloads p ON p.event_id=e.id
			WHERE e.event_uid IN (` + placeholders + `) ORDER BY e.event_uid`
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var got UnifiedEvent
			var rtt sql.NullInt64
			var payloadLength int
			var payloadEventID sql.NullInt64
			if err := rows.Scan(
				&got.EventUID, &got.SessionUID, &got.Protocol, &got.Target, &got.ConfigJSON, &got.StartedAt,
				&got.RequestID, &got.Direction, &got.EventType, &got.Status, &got.Transport, &got.ConnectionID,
				&got.Endpoint, &got.Leg, &got.CreatedAt, &rtt, &payloadLength, &got.Summary, &got.MetaJSON, &payloadEventID, &got.Payload,
			); err != nil {
				rows.Close()
				return err
			}
			if rtt.Valid {
				value := rtt.Int64
				got.RTTUS = &value
			}
			if !payloadEventID.Valid {
				rows.Close()
				return fmt.Errorf("事件 %s 缺少 event_payloads 原始载荷记录", got.EventUID)
			}
			if payloadLength != len(got.Payload) {
				rows.Close()
				return fmt.Errorf("事件 %s 的 payload_len 与原始载荷不一致", got.EventUID)
			}
			want, ok := expected[got.EventUID]
			if !ok {
				rows.Close()
				return fmt.Errorf("数据库返回了 sidecar 未包含的事件：%s", got.EventUID)
			}
			if !sameFailedBatchRecoveryEvent(want, got) {
				rows.Close()
				return fmt.Errorf("event_uid %s 已存在，但内容与失败批次 sidecar 不一致；拒绝覆盖或重复导入", got.EventUID)
			}
			if prior, ok := existing[got.EventUID]; ok {
				rows.Close()
				return fmt.Errorf("event_uid %s 同时存在于分卷 %s 和 %s", got.EventUID, prior, volumeName)
			}
			existing[got.EventUID] = volumeName
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	return nil
}

// RecoverFailedBatchSidecar is an explicit operator action. Before writing any
// event it validates the complete volume chain and searches every volume by
// event_uid. Already committed events are verified and skipped; only absent
// events are inserted. This reconciles uncertain COMMIT outcomes without blind
// replay. Imports are chunked and idempotent if recovery is interrupted.
func (s *EngineStore) RecoverFailedBatchSidecar(ctx context.Context, suppliedPath string) (FailedBatchRecoveryResult, error) {
	result := FailedBatchRecoveryResult{}
	if s == nil {
		return result, errors.New("SQLite EngineStore 不能为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	if err := s.rotationMu.LockContext(ctx); err != nil {
		return result, fmt.Errorf("等待失败批次恢复锁超时：%w", err)
	}
	defer s.rotationMu.Unlock()

	// Pause new EngineStore events while recovery reconciles the full chain.
	// Existing accepted events must drain first so the UID scan cannot race a
	// still-pending Recorder commit.
	s.mu.Lock()
	if s.closed || s.db == nil {
		s.mu.Unlock()
		return result, errors.New("SQLite EngineStore 已关闭")
	}
	if s.rotating {
		s.mu.Unlock()
		return result, errors.New("SQLite 分卷正在切换，请稍后重试")
	}
	recorder := s.recorder
	if recorder == nil {
		s.mu.Unlock()
		return result, errors.New("SQLite Recorder 未初始化")
	}
	resume := make(chan struct{})
	s.rotating = true
	s.rotationDone = resume
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.rotationDone == resume {
			s.rotating = false
			s.rotationDone = nil
			close(resume)
		}
		s.mu.Unlock()
	}()

	drainTicker := time.NewTicker(20 * time.Millisecond)
	defer drainTicker.Stop()
	for {
		stats := recorder.Stats()
		if stats.FailedBatch > 0 || stats.OutcomeUnknown > 0 {
			return result, errors.New("当前 Recorder 已处于失败状态；请重启 CommBox 后再恢复 sidecar")
		}
		if stats.Uncommitted == 0 && stats.QueueDepth == 0 {
			break
		}
		select {
		case <-ctx.Done():
			return result, fmt.Errorf("等待 Recorder 排空失败：%w", ctx.Err())
		case <-drainTicker.C:
		}
	}
	lock, err := lockStoreFile(ctx, s.dir, storeMutationLock)
	if err != nil {
		return result, err
	}
	defer lock.Close()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return result, errors.New("SQLite EngineStore 正在关闭，已取消失败批次恢复")
	}
	err = s.refreshVolumeLocked(ctx)
	dir, storeUID, activePath, activeDB := s.dir, s.storeUID, s.path, s.db
	s.mu.Unlock()
	if err != nil {
		return result, err
	}

	path, err := resolveFailedBatchSidecarPath(dir, suppliedPath)
	if err != nil {
		return result, err
	}
	sidecar, err := readFailedBatchSidecarContext(ctx, path)
	if err != nil {
		return result, err
	}
	result.ChecksumVerified = sidecar.ChecksumVerified
	if !sidecar.ChecksumVerified {
		result.Warnings = append(result.Warnings, "该 Sidecar 为旧版 v1 格式，没有可持久验证的 SHA-256；已通过 JSON 结构和事件对账校验")
	}
	if sidecar.StoreUID != storeUID {
		return result, errors.New("失败批次 sidecar 属于其他 SQLite Store，拒绝恢复")
	}

	paths, err := listUnifiedVolumeFiles(dir)
	if err != nil {
		return result, err
	}
	if len(paths) == 0 {
		return result, errors.New("当前数据目录没有可恢复的 SQLite 分卷")
	}
	volumes := make([]unifiedVolumeFile, 0, len(paths))
	sourceVolumeFound := false
	for _, volumePath := range paths {
		volume, err := readUnifiedVolumeMetadata(ctx, volumePath)
		if err != nil {
			return result, fmt.Errorf("恢复前检查分卷 %s 失败：%w", filepath.Base(volumePath), err)
		}
		if volume.meta.StoreUID != storeUID {
			return result, fmt.Errorf("分卷 %s 的 Store UID 不一致，拒绝恢复", filepath.Base(volumePath))
		}
		if volume.meta.VolumeID == sidecar.VolumeID {
			sourceVolumeFound = true
		}
		volumes = append(volumes, volume)
	}
	if err := validateUnifiedVolumeChain(volumes); err != nil {
		return result, fmt.Errorf("恢复前分卷链校验失败：%w", err)
	}
	if !sourceVolumeFound {
		return result, errors.New("失败批次来源分卷不在当前有效分卷链中，拒绝恢复")
	}
	latest := volumes[len(volumes)-1]
	if latest.meta.State != "ACTIVE" || filepath.Clean(latest.path) != filepath.Clean(activePath) {
		return result, errors.New("当前活动分卷与分卷链末端不一致，拒绝恢复")
	}
	activeMeta, err := activeDB.VolumeMetadata(ctx)
	if err != nil {
		return result, err
	}
	if activeMeta.State != "ACTIVE" || activeMeta.StoreUID != storeUID {
		return result, errors.New("当前活动数据库不是可写分卷，拒绝恢复")
	}

	expected := make(map[string]UnifiedEvent, len(sidecar.Events))
	for _, event := range sidecar.Events {
		expected[event.EventUID] = event
	}
	existing := make(map[string]string, len(sidecar.Events))
	for _, volumePath := range paths {
		db, err := openAnalysisDatabase(dir, filepath.Base(volumePath))
		if err != nil {
			return result, fmt.Errorf("检查分卷 %s 中的事件 UID 失败：%w", filepath.Base(volumePath), err)
		}
		err = reconcileFailedBatchEventsInVolume(ctx, filepath.Base(volumePath), db, sidecar.Events, expected, existing)
		closeErr := db.Close()
		if err != nil {
			return result, fmt.Errorf("核对分卷 %s 中的失败批次事件失败：%w", filepath.Base(volumePath), err)
		}
		if closeErr != nil {
			return result, closeErr
		}
	}

	missing := make([]UnifiedEvent, 0, len(sidecar.Events)-len(existing))
	for _, event := range sidecar.Events {
		if _, ok := existing[event.EventUID]; !ok {
			missing = append(missing, event)
		}
	}
	result.SidecarPath = path
	result.TotalEvents = len(sidecar.Events)
	result.AlreadyPresentEvents = len(existing)
	result.TargetVolumeID = activeMeta.VolumeID

	for offset := 0; offset < len(missing); offset += failedBatchRecoveryWriteChunk {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		end := min(offset+failedBatchRecoveryWriteChunk, len(missing))
		if err := activeDB.InsertEventsBatch(ctx, missing[offset:end]); err != nil {
			return result, fmt.Errorf("恢复失败批次第 %d 至 %d 条事件失败；已成功恢复 %d 条，可重新执行以自动核对已提交事件：%w",
				offset+1, end, result.RecoveredEvents, err)
		}
		result.RecoveredEvents += end - offset
	}
	return result, nil
}


// RecoverFailedBatchSidecar exposes the explicit recovery workflow through the
// Engine API used by the desktop database-management interfaces.
func (e *Engine) RecoverFailedBatchSidecar(ctx context.Context, sidecarPath string) (FailedBatchRecoveryResult, error) {
	if e == nil || e.store == nil {
		return FailedBatchRecoveryResult{}, errors.New("Engine 尚未初始化")
	}
	return e.store.RecoverFailedBatchSidecar(ctx, sidecarPath)
}
