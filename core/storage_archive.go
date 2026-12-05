package core

import (
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type manifestPendingVolume struct {
	Name    string `json:"name"`
	CloseAt int64  `json:"close_at,omitempty"`
}

type volumeManifest struct {
	Version   int                     `json:"version"`
	Active    string                  `json:"active"`
	Pending   []manifestPendingVolume `json:"pending,omitempty"`
	UpdatedAt int64                   `json:"updated_at"`
}

type pendingVolume struct {
	path    string
	db      *sql.DB
	closeAt int64
}

func chooseActiveVolume(dir, manifestPath string) (string, volumeManifest, error) {
	var manifest volumeManifest
	data, err := os.ReadFile(manifestPath)
	if err == nil {
		if err := json.Unmarshal(data, &manifest); err != nil {
			return "", manifest, fmt.Errorf("读取 SQLite 卷清单失败：%w", err)
		}
		if manifest.Active != "" {
			if filepath.Base(manifest.Active) != manifest.Active || !strings.HasPrefix(manifest.Active, "serial-data-") || !strings.HasSuffix(manifest.Active, ".sqlite3") {
				return "", manifest, fmt.Errorf("SQLite 卷清单中的活动文件名无效")
			}
			path := filepath.Join(dir, manifest.Active)
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				return path, manifest, nil
			}
		}
	} else if !os.IsNotExist(err) {
		return "", manifest, err
	}
	files, err := listVolumeFiles(dir)
	if err != nil {
		return "", manifest, err
	}
	if len(files) == 0 {
		return "", manifest, nil
	}
	return files[len(files)-1], manifest, nil
}

func manifestPendingVolumes(dir string, manifest volumeManifest) []pendingVolume {
	out := make([]pendingVolume, 0, len(manifest.Pending))
	for _, item := range manifest.Pending {
		name := item.Name
		if filepath.Base(name) != name || !strings.HasPrefix(name, "serial-data-") || !strings.HasSuffix(name, ".sqlite3") {
			continue
		}
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			out = append(out, pendingVolume{path: path, closeAt: item.CloseAt})
		}
	}
	return out
}

func nextVolumePath(dir string, at time.Time) (string, error) {
	date := at.Format("20060102")
	files, err := filepath.Glob(filepath.Join(dir, "serial-data-"+date+"-*.sqlite3"))
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	index := 1
	if len(files) > 0 {
		index = fileIndex(files[len(files)-1]) + 1
	}
	for {
		path := filepath.Join(dir, fmt.Sprintf("serial-data-%s-%03d.sqlite3", date, index))
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return path, nil
		}
		index++
	}
}

func (s *Store) writeManifestLocked(active string) error {
	manifest := volumeManifest{Version: 1, Active: filepath.Base(active), UpdatedAt: time.Now().UnixMilli()}
	for _, pending := range s.pending {
		if pending.path != "" {
			manifest.Pending = append(manifest.Pending, manifestPendingVolume{Name: filepath.Base(pending.path), CloseAt: pending.closeAt})
		}
	}
	sort.Slice(manifest.Pending, func(i, j int) bool { return manifest.Pending[i].Name < manifest.Pending[j].Name })
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	temp := s.manifestPath + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	if f, err := os.OpenFile(temp, os.O_RDWR, 0); err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
	if err := os.Rename(temp, s.manifestPath); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return syncDirectory(s.dir)
}

func (s *Store) rotateIfNeededLocked(at time.Time) error {
	if s.db == nil || s.path == "" {
		return fmt.Errorf("当前 SQLite 卷不可用")
	}
	size, err := databaseLogicalSize(s.db)
	if err != nil {
		return fmt.Errorf("读取 SQLite 卷大小失败：%w", err)
	}
	if at.Format("20060102") == s.date && size < databaseSizeLimit {
		return nil
	}
	candidate, err := nextVolumePath(s.dir, at)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_ = f.Close()
	newDB, newReadDB, err := openVolume(candidate)
	if err != nil {
		_ = os.Remove(candidate)
		return fmt.Errorf("初始化新 SQLite 卷失败，继续使用旧卷：%w", err)
	}

	newMainID := int64(0)
	if s.sessionID != 0 {
		newMainID, err = copySessionToVolume(s.db, newDB, s.sessionID)
		if err != nil {
			_ = newReadDB.Close()
			_ = newDB.Close()
			_ = os.Remove(candidate)
			return fmt.Errorf("复制活动会话到新卷失败：%w", err)
		}
	}
	newBGIDs := make(map[int64]int64, len(s.bg))
	for handle, session := range s.bg {
		id, copyErr := copySessionToVolume(s.db, newDB, session.rowID)
		if copyErr != nil {
			_ = newReadDB.Close()
			_ = newDB.Close()
			_ = os.Remove(candidate)
			return fmt.Errorf("复制后台会话到新卷失败：%w", copyErr)
		}
		newBGIDs[handle] = id
	}

	old := pendingVolume{path: s.path, db: s.db, closeAt: at.UnixMilli()}
	oldReadDB := s.readDB
	s.pending = append(s.pending, old)
	if err := s.writeManifestLocked(candidate); err != nil {
		s.pending = s.pending[:len(s.pending)-1]
		_ = newReadDB.Close()
		_ = newDB.Close()
		_ = os.Remove(candidate)
		return fmt.Errorf("发布新卷清单失败，继续使用旧卷：%w", err)
	}

	s.db, s.readDB, s.path = newDB, newReadDB, candidate
	s.date, s.index = fileDate(candidate), fileIndex(candidate)
	if s.sessionID != 0 {
		s.sessionID = newMainID
	}
	for handle, id := range newBGIDs {
		if session := s.bg[handle]; session != nil {
			session.rowID = id
		}
	}
	if oldReadDB != nil {
		_ = oldReadDB.Close()
	}
	s.retryPendingArchivesLocked()
	return nil
}

func copySessionToVolume(source, destination *sql.DB, oldID int64) (int64, error) {
	var uid, protocol, target, config, mode, endpoint, parameters string
	var started int64
	if err := source.QueryRow(`SELECT session_uid,protocol,target,config_json,started_at,mode,endpoint,parameters FROM sessions WHERE id=?`, oldID).
		Scan(&uid, &protocol, &target, &config, &started, &mode, &endpoint, &parameters); err != nil {
		return 0, err
	}
	result, err := destination.Exec(`INSERT INTO sessions(session_uid,protocol,target,config_json,started_at,ended_at,mode,endpoint,parameters)
		VALUES(?,?,?,?,?,NULL,?,?,?)`, uid, protocol, target, config, started, mode, endpoint, parameters)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func nullInt64Value(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}

func databaseLogicalSize(db *sql.DB) (int64, error) {
	var pages, pageSize int64
	if err := db.QueryRow("PRAGMA page_count").Scan(&pages); err != nil {
		return 0, err
	}
	if err := db.QueryRow("PRAGMA page_size").Scan(&pageSize); err != nil {
		return 0, err
	}
	return pages * pageSize, nil
}

func (s *Store) retryPendingArchives() {
	s.Lock()
	defer s.Unlock()
	s.retryPendingArchivesLocked()
}

func (s *Store) retryPendingArchivesLocked() {
	remaining := make([]pendingVolume, 0, len(s.pending))
	for _, item := range s.pending {
		db := item.db
		if db == nil {
			var err error
			db, err = openSQLite(item.path, false, 1, 1)
			if err != nil {
				remaining = append(remaining, item)
				continue
			}
		}
		if item.closeAt > 0 {
			if _, closeErr := db.Exec(`UPDATE sessions SET ended_at=? WHERE ended_at IS NULL`, item.closeAt); closeErr != nil {
				item.db = db
				remaining = append(remaining, item)
				continue
			}
			item.closeAt = 0
		}
		archived, err := checkpointAndArchive(item.path, db)
		if err != nil || !archived {
			if archived {
				item.db = nil
			} else {
				item.db = db
			}
			remaining = append(remaining, item)
		}
	}
	s.pending = remaining
	if s.path != "" {
		_ = s.writeManifestLocked(s.path)
	}
	s.cleanupArchives()
}

func checkpointAndArchive(path string, db *sql.DB) (bool, error) {
	var busy, logFrames, checkpointed int
	if err := db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed); err != nil {
		return false, err
	}
	if busy != 0 {
		return false, nil
	}
	if err := db.Close(); err != nil {
		return false, err
	}
	_ = os.Remove(path + "-wal")
	_ = os.Remove(path + "-shm")
	return true, archiveVolumeFile(path)
}

func archiveVolumeFile(path string) error {
	source, err := os.Open(path)
	if err != nil {
		return err
	}
	archive := path + ".gz"
	temp := archive + ".tmp"
	checksumPath := archive + ".sha256"
	if _, err := os.Stat(archive); err == nil {
		_ = source.Close()
		return fmt.Errorf("归档文件已存在：%s", archive)
	}
	_ = os.Remove(temp)
	out, err := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		_ = source.Close()
		return err
	}
	gz := gzip.NewWriter(out)
	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(gz, hash), source)
	closeSourceErr := source.Close()
	closeGZErr := gz.Close()
	syncErr := out.Sync()
	closeOutErr := out.Close()
	for _, e := range []error{copyErr, closeSourceErr, closeGZErr, syncErr, closeOutErr} {
		if e != nil {
			_ = os.Remove(temp)
			return e
		}
	}
	verifiedHash := sha256.New()
	check, err := os.Open(temp)
	if err != nil {
		_ = os.Remove(temp)
		return err
	}
	reader, err := gzip.NewReader(check)
	if err == nil {
		_, err = io.Copy(verifiedHash, reader)
	}
	if reader != nil {
		_ = reader.Close()
	}
	_ = check.Close()
	if err != nil || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), hex.EncodeToString(verifiedHash.Sum(nil))) {
		_ = os.Remove(temp)
		if err != nil {
			return fmt.Errorf("归档解压校验失败：%w", err)
		}
		return fmt.Errorf("归档 SHA-256 与源数据库不一致")
	}
	sum := hex.EncodeToString(hash.Sum(nil))
	if err := os.WriteFile(checksumPath+".tmp", []byte(sum+"  "+filepath.Base(archive)+string([]byte{10})), 0o600); err != nil {
		_ = os.Remove(temp)
		return err
	}
	if err := os.Rename(temp, archive); err != nil {
		_ = os.Remove(temp)
		_ = os.Remove(checksumPath + ".tmp")
		return err
	}
	if err := os.Rename(checksumPath+".tmp", checksumPath); err != nil {
		_ = os.Remove(archive)
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	_ = os.Remove(path + "-wal")
	_ = os.Remove(path + "-shm")
	return syncDirectory(filepath.Dir(path))
}

func (s *Store) cleanupArchives() {
	files, _ := filepath.Glob(filepath.Join(s.dir, "serial-data-*.sqlite3.gz"))
	sort.Strings(files)
	if len(files) <= 10 {
		return
	}
	for _, path := range files[:len(files)-10] {
		_ = os.Remove(path)
		_ = os.Remove(path + ".sha256")
	}
}

func syncDirectory(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
