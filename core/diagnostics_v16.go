package core

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const diagnosticBundleFormatVersion = 1
const diagnosticSidecarReadLimit int64 = 64 << 20

type DiagnosticBundleResult struct {
	Path string `json:"path"`
	SizeBytes int64 `json:"size_bytes"`
	VolumeCount int `json:"volume_count"`
	FailedBatchCount int `json:"failed_batch_count"`
	Warnings []string `json:"warnings"`
}

type DiagnosticSessionCounts struct {
	Protocol string `json:"protocol"`
	State string `json:"state"`
	Count int `json:"count"`
}

type DiagnosticVolumeReport struct {
	Filename string `json:"filename"`
	StoreUID string `json:"store_uid,omitempty"`
	VolumeID string `json:"volume_id,omitempty"`
	Sequence int64 `json:"sequence,omitempty"`
	PreviousVolumeID string `json:"previous_volume_id,omitempty"`
	State string `json:"state,omitempty"`
	AppVersion string `json:"app_version,omitempty"`
	CreatedAt int64 `json:"created_at,omitempty"`
	SealedAt *int64 `json:"sealed_at,omitempty"`
	SizeBytes int64 `json:"size_bytes"`
	EventCount int64 `json:"event_count,omitempty"`
	PayloadBytes int64 `json:"payload_bytes,omitempty"`
	SessionCount int `json:"session_count"`
	Sessions []DiagnosticSessionCounts `json:"sessions,omitempty"`
	SQLiteVersion string `json:"sqlite_version,omitempty"`
	IntegrityCheck string `json:"integrity_check,omitempty"`
	IntegrityOK bool `json:"integrity_ok"`
	ForeignKeyViolations int `json:"foreign_key_violations"`
	ForeignKeySamples []string `json:"foreign_key_samples,omitempty"`
	Error string `json:"error,omitempty"`
	ChecksumVerified bool `json:"checksum_verified"`
}

type FailedBatchDiagnostic struct {
	Filename string `json:"filename"`
	StoreUID string `json:"store_uid,omitempty"`
	VolumeID string `json:"volume_id,omitempty"`
	CreatedAt int64 `json:"created_at,omitempty"`
	EventCount int `json:"event_count"`
	TXCount int `json:"tx_count"`
	RXCount int `json:"rx_count"`
	SystemCount int `json:"system_count"`
	PayloadBytes int64 `json:"payload_bytes"`
	FirstEventAt int64 `json:"first_event_at,omitempty"`
	LastEventAt int64 `json:"last_event_at,omitempty"`
	Error string `json:"error,omitempty"`
	ChecksumVerified bool `json:"checksum_verified"`
}

type DiagnosticReport struct {
	FormatVersion int `json:"format_version"`
	GeneratedAt string `json:"generated_at"`
	GoVersion string `json:"go_version"`
	GOOS string `json:"goos"`
	GOARCH string `json:"goarch"`
	SchemaVersion int `json:"schema_version"`
	AppVersion string `json:"app_version,omitempty"`
	StoreUID string `json:"store_uid,omitempty"`
	ActiveVolumeID string `json:"active_volume_id,omitempty"`
	ActiveVolumeSequence int64 `json:"active_volume_sequence"`
	VolumeChainValid bool `json:"volume_chain_valid"`
	Recorder RecorderStats `json:"recorder"`
	LastRotationError string `json:"last_rotation_error,omitempty"`
	VolumeCount int `json:"volume_count"`
	Volumes []DiagnosticVolumeReport `json:"volumes"`
	FailedBatchCount int `json:"failed_batch_count"`
	FailedBatches []FailedBatchDiagnostic `json:"failed_batches"`
	ArchiveCount int `json:"archive_count"`
	Archives []ArchiveManifest `json:"archives"`
	Warnings []string `json:"warnings"`
	RawPayloadsIncluded bool `json:"raw_payloads_included"`
}


type diagnosticStoreSnapshot struct {
	dir string
	storeUID string
	volumeID string
	volumeSequence int64
	recorder RecorderStats
	lastRotationError string
}

// redactDiagnosticPath removes the local data-directory prefix from diagnostic
// errors. SQLite and filesystem errors often include absolute paths, which must
// not disclose a user's home directory when a support bundle is shared.
func redactDiagnosticPath(message, dir string) string {
	if message == "" || strings.TrimSpace(dir) == "" {
		return message
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		root = filepath.Clean(dir)
	}
	candidates := []string{root, filepath.ToSlash(root)}
	if resolved, resolveErr := filepath.EvalSymlinks(root); resolveErr == nil && resolved != root {
		candidates = append(candidates, resolved, filepath.ToSlash(resolved))
	}
	for _, candidate := range candidates {
		if candidate != "" {
			message = strings.ReplaceAll(message, candidate, "<data-dir>")
		}
	}
	return message
}

func (s *EngineStore) diagnosticSnapshot() (diagnosticStoreSnapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed || s.db == nil || s.recorder == nil {
		return diagnosticStoreSnapshot{}, errors.New("SQLite EngineStore 已关闭")
	}
	snapshot := diagnosticStoreSnapshot{
		dir: s.dir,
		storeUID: s.storeUID,
		volumeID: s.volumeID,
		volumeSequence: s.volumeSeq,
		recorder: s.recorder.Stats(),
	}
	if s.lastRotationError != nil {
		snapshot.lastRotationError = redactDiagnosticPath(s.lastRotationError.Error(), s.dir)
	}
	return snapshot, nil
}

func inspectDiagnosticVolume(ctx context.Context, path string, active unifiedVolumeFile) (DiagnosticVolumeReport, unifiedVolumeFile, error) {
	report := DiagnosticVolumeReport{Filename: filepath.Base(path), SizeBytes: databaseFamilySize(path)}
	volume := active
	if path != active.path {
		var err error
		volume, err = readUnifiedVolumeFile(ctx, path)
		if err != nil {
			report.Error = redactDiagnosticPath(err.Error(), filepath.Dir(path))
			return report, volume, err
		}
	}
	report.StoreUID = volume.meta.StoreUID
	report.VolumeID = volume.meta.VolumeID
	report.Sequence = volume.meta.Sequence
	report.PreviousVolumeID = volume.meta.PreviousVolumeID
	report.State = volume.meta.State
	report.AppVersion = volume.meta.AppVersion
	report.CreatedAt = volume.meta.CreatedAt
	report.EventCount = volume.meta.EventCount
	report.PayloadBytes = volume.meta.PayloadBytes
	report.SessionCount = len(volume.sessions)
	if volume.meta.SealedAt.Valid {
		value := volume.meta.SealedAt.Int64
		report.SealedAt = &value
	}
	counts := make(map[string]int)
	for _, session := range volume.sessions {
		key := session.Session.Protocol + "/" + session.State
		counts[key]++
	}
	keys := make([]string, 0, len(counts))
	for key := range counts { keys = append(keys, key) }
	sort.Strings(keys)
	for _, key := range keys {
		parts := strings.SplitN(key, "/", 2)
		state := ""
		if len(parts) == 2 { state = parts[1] }
		report.Sessions = append(report.Sessions, DiagnosticSessionCounts{Protocol: parts[0], State: state, Count: counts[key]})
	}

	db, err := sql.Open("sqlite", unifiedSQLiteURI(path, "ro", false))
	if err != nil { report.Error = redactDiagnosticPath(err.Error(), filepath.Dir(path)); return report, volume, err }
	db.SetMaxOpenConns(1)
	defer db.Close()
	if err := db.PingContext(ctx); err != nil { report.Error = redactDiagnosticPath(err.Error(), filepath.Dir(path)); return report, volume, err }
	if err := db.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&report.SQLiteVersion); err != nil {
		report.Error = redactDiagnosticPath(err.Error(), filepath.Dir(path))
		return report, volume, err
	}

	integrityRows, err := db.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil { report.Error = redactDiagnosticPath(err.Error(), filepath.Dir(path)); return report, volume, err }
	var integrityMessages []string
	for integrityRows.Next() {
		var message string
		if err := integrityRows.Scan(&message); err != nil {
			integrityRows.Close()
			report.Error = redactDiagnosticPath(err.Error(), filepath.Dir(path))
			return report, volume, err
		}
		if len(integrityMessages) < 100 { integrityMessages = append(integrityMessages, message) }
	}
	if err := integrityRows.Err(); err != nil {
		integrityRows.Close()
		report.Error = redactDiagnosticPath(err.Error(), filepath.Dir(path))
		return report, volume, err
	}
	if err := integrityRows.Close(); err != nil { report.Error = redactDiagnosticPath(err.Error(), filepath.Dir(path)); return report, volume, err }
	report.IntegrityOK = len(integrityMessages) == 1 && integrityMessages[0] == "ok"
	report.IntegrityCheck = strings.Join(integrityMessages, "; ")
	if len(integrityMessages) == 0 { report.IntegrityCheck = "no result" }

	fkRows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil { report.Error = redactDiagnosticPath(err.Error(), filepath.Dir(path)); return report, volume, err }
	for fkRows.Next() {
		var table, parent string
		var rowID sql.NullInt64
		var fkID int
		if err := fkRows.Scan(&table, &rowID, &parent, &fkID); err != nil {
			fkRows.Close()
			report.Error = redactDiagnosticPath(err.Error(), filepath.Dir(path))
			return report, volume, err
		}
		report.ForeignKeyViolations++
		if len(report.ForeignKeySamples) < 20 {
			report.ForeignKeySamples = append(report.ForeignKeySamples, fmt.Sprintf("table=%s rowid=%v parent=%s fk=%d", table, rowID, parent, fkID))
		}
	}
	if err := fkRows.Err(); err != nil {
		fkRows.Close()
		report.Error = redactDiagnosticPath(err.Error(), filepath.Dir(path))
		return report, volume, err
	}
	if err := fkRows.Close(); err != nil { report.Error = redactDiagnosticPath(err.Error(), filepath.Dir(path)); return report, volume, err }
	return report, volume, nil
}

func collectFailedBatchDiagnostics(ctx context.Context, dir string) ([]FailedBatchDiagnostic, []string) {
	if ctx == nil {
		ctx = context.Background()
	}
	paths, err := filepath.Glob(filepath.Join(dir, "commbox-failed-batch-*.json"))
	if err != nil { return nil, []string{fmt.Sprintf("扫描失败批次 sidecar 失败：%s", redactDiagnosticPath(err.Error(), dir))} }
	sort.Strings(paths)
	out := make([]FailedBatchDiagnostic, 0, len(paths))
	warnings := make([]string, 0)
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return out, append(warnings, "诊断导出已取消："+err.Error())
		}
		item := FailedBatchDiagnostic{Filename: filepath.Base(path)}
		data, err := readBoundedRegularFileWithContext(ctx, path, diagnosticSidecarReadLimit)
		if err != nil { item.Error = redactDiagnosticPath(err.Error(), dir); out = append(out, item); warnings = append(warnings, item.Filename+": "+item.Error); continue }
		var sidecar failedBatchSidecar
		if err := json.Unmarshal(data, &sidecar); err != nil {
			item.Error = err.Error()
			out = append(out, item)
			warnings = append(warnings, item.Filename+": sidecar 格式无效")
			continue
		}
		switch sidecar.FormatVersion {
		case 1:
			if sidecar.SHA256 != "" {
				item.Error = "旧版 Sidecar 的 SHA-256 字段无效"
				out = append(out, item)
				warnings = append(warnings, item.Filename+": 旧版 Sidecar 字段无效")
				continue
			}
			item.ChecksumVerified = false
			warnings = append(warnings, item.Filename+": 旧版 Sidecar 没有嵌入式 SHA-256")
		case 2:
			if err := verifyFailedBatchSidecarChecksum(data, sidecar.SHA256); err != nil {
				item.Error = err.Error()
				out = append(out, item)
				warnings = append(warnings, item.Filename+": SHA-256 校验失败")
				continue
			}
			item.ChecksumVerified = true
		default:
			item.Error = fmt.Sprintf("不支持的 sidecar 版本：%d", sidecar.FormatVersion)
			out = append(out, item)
			warnings = append(warnings, item.Filename+": sidecar 版本无效")
			continue
		}
		item.StoreUID, item.VolumeID, item.CreatedAt = sidecar.StoreUID, sidecar.VolumeID, sidecar.CreatedAt
		item.EventCount = len(sidecar.Events)
		for _, event := range sidecar.Events {
			switch event.Direction {
			case "TX": item.TXCount++
			case "RX": item.RXCount++
			default: item.SystemCount++
			}
			item.PayloadBytes += int64(len(event.Payload))
			if item.FirstEventAt == 0 || event.CreatedAt < item.FirstEventAt { item.FirstEventAt = event.CreatedAt }
			if event.CreatedAt > item.LastEventAt { item.LastEventAt = event.CreatedAt }
		}
		out = append(out, item)
	}
	return out, warnings
}

func collectArchiveManifests(ctx context.Context, dir string) ([]ArchiveManifest, []string) {
	if ctx == nil {
		ctx = context.Background()
	}
	paths, err := filepath.Glob(filepath.Join(dir, "archives", "*.manifest.json"))
	if err != nil { return nil, []string{fmt.Sprintf("扫描归档清单失败：%s", redactDiagnosticPath(err.Error(), dir))} }
	sort.Strings(paths)
	out := make([]ArchiveManifest, 0, len(paths))
	warnings := make([]string, 0)
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return out, append(warnings, "诊断导出已取消："+err.Error())
		}
		data, err := readBoundedRegularFileWithContext(ctx, path, 1<<20)
		if err != nil { warnings = append(warnings, filepath.Base(path)+": "+redactDiagnosticPath(err.Error(), dir)); continue }
		var manifest ArchiveManifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			warnings = append(warnings, filepath.Base(path)+": 归档清单格式无效")
			continue
		}
		out = append(out, manifest)
	}
	return out, warnings
}

func writeDiagnosticZipEntry(writer *zip.Writer, name string, data []byte) error {
	header := &zip.FileHeader{Name: name, Method: zip.Deflate}
	header.SetModTime(time.Now().UTC())
	entry, err := writer.CreateHeader(header)
	if err != nil { return err }
	_, err = entry.Write(data)
	return err
}

func publishDiagnosticFile(tempPath, destination string) error {
	// The temporary file is in the destination directory, so a hard link is
	// an atomic same-filesystem publication and cannot replace an existing path.
	// The caller removes the temporary name after publication.
	return publishFileNoReplace(tempPath, destination)
}

func (s *EngineStore) diagnosticVolumeList(ctx context.Context) (diagnosticStoreSnapshot, unifiedVolumeFile, []string, error) {
	lock, err := lockStoreFile(ctx, s.dir, storeMutationLock)
	if err != nil {
		return diagnosticStoreSnapshot{}, unifiedVolumeFile{}, nil, err
	}
	defer lock.Close()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return diagnosticStoreSnapshot{}, unifiedVolumeFile{}, nil, errors.New("SQLite EngineStore 已关闭")
	}
	err = s.refreshVolumeLocked(ctx)
	activePath := s.path
	s.mu.Unlock()
	if err != nil {
		return diagnosticStoreSnapshot{}, unifiedVolumeFile{}, nil, err
	}
	snapshot, err := s.diagnosticSnapshot()
	if err != nil {
		return diagnosticStoreSnapshot{}, unifiedVolumeFile{}, nil, err
	}
	paths, err := listUnifiedVolumeFiles(s.dir)
	if err != nil {
		return diagnosticStoreSnapshot{}, unifiedVolumeFile{}, nil, err
	}
	// Capture the mutable volume's counters and lifecycle alongside its
	// identity. Per-volume integrity checks can run after releasing the lock.
	active, err := readUnifiedVolumeFile(ctx, activePath)
	return snapshot, active, paths, err
}

// ExportDiagnosticBundle writes a metadata-only support package. It deliberately
// excludes raw packet payloads, target addresses, user settings and credentials.
func (s *EngineStore) ExportDiagnosticBundle(ctx context.Context, destination string) (DiagnosticBundleResult, error) {
	result := DiagnosticBundleResult{}
	if ctx == nil { ctx = context.Background() }
	if strings.TrimSpace(destination) == "" { return result, errors.New("诊断包输出路径不能为空") }
	destination, err := filepath.Abs(destination)
	if err != nil { return result, err }
	if strings.ToLower(filepath.Ext(destination)) != ".zip" { return result, errors.New("诊断包文件扩展名必须为 .zip") }
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil { return result, err }
	if _, err := os.Lstat(destination); err == nil { return result, errors.New("诊断包目标文件已存在，拒绝覆盖") } else if !os.IsNotExist(err) { return result, err }

	// Keep the volume chain stable during inspection, but only hold EngineStore.mu
	// long enough to copy the state snapshot. Packet writes continue through the WAL.
	if err := s.rotationMu.LockContext(ctx); err != nil {
		return result, fmt.Errorf("等待诊断导出锁超时：%w", err)
	}
	defer s.rotationMu.Unlock()
	snapshot, active, paths, err := s.diagnosticVolumeList(ctx)
	if err != nil {
		return result, err
	}

	report := DiagnosticReport{
		FormatVersion: diagnosticBundleFormatVersion,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339Nano),
		GoVersion: runtime.Version(), GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		SchemaVersion: UnifiedSchemaVersion, StoreUID: snapshot.storeUID,
		ActiveVolumeID: snapshot.volumeID, ActiveVolumeSequence: snapshot.volumeSequence,
		Recorder: snapshot.recorder, VolumeChainValid: true,
		Volumes: make([]DiagnosticVolumeReport, 0),
		FailedBatches: make([]FailedBatchDiagnostic, 0),
		Archives: make([]ArchiveManifest, 0), Warnings: make([]string, 0),
		RawPayloadsIncluded: false,
	}
	if snapshot.lastRotationError != "" { report.LastRotationError = snapshot.lastRotationError }

	chain := make([]unifiedVolumeFile, 0, len(paths))
	for _, path := range paths {
		volumeReport, volume, inspectErr := inspectDiagnosticVolume(ctx, path, active)
		report.Volumes = append(report.Volumes, volumeReport)
		if inspectErr != nil {
			report.VolumeChainValid = false
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s 检查失败：%s", filepath.Base(path), redactDiagnosticPath(inspectErr.Error(), snapshot.dir)))
			continue
		}
		chain = append(chain, volume)
		if !volumeReport.IntegrityOK {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s integrity_check=%s", volumeReport.Filename, volumeReport.IntegrityCheck))
		}
		if volumeReport.ForeignKeyViolations > 0 {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s 存在 %d 个外键问题", volumeReport.Filename, volumeReport.ForeignKeyViolations))
		}
		if volume.meta.Sequence == snapshot.volumeSequence { report.AppVersion = volume.meta.AppVersion }
	}
	report.VolumeCount = len(paths)
	if len(chain) != len(paths) {
		report.VolumeChainValid = false
	} else if err := validateUnifiedVolumeChain(chain); err != nil {
		report.VolumeChainValid = false
		report.Warnings = append(report.Warnings, "分卷链校验失败："+redactDiagnosticPath(err.Error(), snapshot.dir))
	}

	var sidecarWarnings []string
	report.FailedBatches, sidecarWarnings = collectFailedBatchDiagnostics(ctx, snapshot.dir)
	report.FailedBatchCount = len(report.FailedBatches)
	report.Warnings = append(report.Warnings, sidecarWarnings...)
	var archiveWarnings []string
	report.Archives, archiveWarnings = collectArchiveManifests(ctx, snapshot.dir)
	report.ArchiveCount = len(report.Archives)
	report.Warnings = append(report.Warnings, archiveWarnings...)

	readme := []byte("CommBox SQLite v1.6 诊断包\n\n" +
		"本诊断包用于检查 SQLite 事件分卷、分卷链、Recorder 队列和归档状态。\n" +
		"为保护现场数据，默认不包含原始通信报文、设备目标地址、用户设置、AI 配置或密码。\n" +
		"内容包括：manifest.json、volume-chain.json、各分卷 integrity_check / foreign_key_check、失败批次摘要和归档清单。\n" +
		"原始数据库文件与 gzip 归档文件不会被打包；诊断报告中的载荷字节数仅为统计信息。\n")
	manifestBytes, err := json.MarshalIndent(report, "", "  ")
	if err != nil { return result, err }
	chainBytes, err := json.MarshalIndent(struct {
		StoreUID string `json:"store_uid"`
		Valid bool `json:"valid"`
		Volumes []DiagnosticVolumeReport `json:"volumes"`
	}{StoreUID: report.StoreUID, Valid: report.VolumeChainValid, Volumes: report.Volumes}, "", "  ")
	if err != nil { return result, err }
	failedBytes, err := json.MarshalIndent(report.FailedBatches, "", "  ")
	if err != nil { return result, err }
	archiveBytes, err := json.MarshalIndent(report.Archives, "", "  ")
	if err != nil { return result, err }

	temp, err := os.CreateTemp(filepath.Dir(destination), ".commbox-diagnostic-*.tmp")
	if err != nil { return result, err }
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	zipWriter := zip.NewWriter(temp)
	entries := []struct{name string; data []byte}{
		{name:"README.txt", data:readme},
		{name:"manifest.json", data:manifestBytes},
		{name:"volume-chain.json", data:chainBytes},
		{name:"failed-batches/index.json", data:failedBytes},
		{name:"archives/index.json", data:archiveBytes},
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil { _ = zipWriter.Close(); _ = temp.Close(); return result, err }
		if err := writeDiagnosticZipEntry(zipWriter, entry.name, entry.data); err != nil {
			_ = zipWriter.Close(); _ = temp.Close()
			return result, err
		}
	}
	for _, volume := range report.Volumes {
		data, err := json.MarshalIndent(volume, "", "  ")
		if err != nil { _ = zipWriter.Close(); _ = temp.Close(); return result, err }
		if err := writeDiagnosticZipEntry(zipWriter, "integrity/"+volume.Filename+".json", data); err != nil {
			_ = zipWriter.Close(); _ = temp.Close()
			return result, err
		}
	}
	if err := zipWriter.Close(); err != nil { _ = temp.Close(); return result, err }
	if err := temp.Sync(); err != nil { _ = temp.Close(); return result, err }
	if err := temp.Close(); err != nil { return result, err }
	if err := publishDiagnosticFile(tempPath, destination); err != nil { return result, err }
	info, err := os.Stat(destination)
	if err != nil { return result, err }
	result.Path = destination
	result.SizeBytes = info.Size()
	result.VolumeCount = report.VolumeCount
	result.FailedBatchCount = report.FailedBatchCount
	result.Warnings = append([]string(nil), report.Warnings...)
	return result, nil
}

func (e *Engine) ExportDiagnosticBundle(ctx context.Context, destination string) (DiagnosticBundleResult, error) {
	if e == nil || e.store == nil { return DiagnosticBundleResult{}, errors.New("Engine 尚未初始化") }
	return e.store.ExportDiagnosticBundle(ctx, destination)
}
