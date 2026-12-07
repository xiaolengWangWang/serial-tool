package core

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"serial-tool/core/recorder"
)

const DefaultArchiveRestoreLimit int64 = 1 << 30
const maxArchiveRestoreOverhead int64 = 1 << 20
const maxInt64Value int64 = 1<<63 - 1

func isSHA256Hex(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && hex.EncodeToString(decoded) == value
}

type ArchiveManifest struct {
	FormatVersion  int    `json:"format_version"`
	Compression    string `json:"compression"`
	StoreUID       string `json:"store_uid"`
	VolumeID       string `json:"volume_id"`
	VolumeSequence int64  `json:"volume_sequence"`
	SourceSHA256   string `json:"source_sha256"`
	ArchiveSHA256  string `json:"archive_sha256"`
	SourceBytes    int64  `json:"source_bytes"`
	CreatedAt      int64  `json:"created_at"`
	SchemaVersion  int    `json:"schema_version"`
}

func hashFile(path string) (string,int64,error) {
	f,err:=openRegularFile(path);if err!=nil{return "",0,err};defer f.Close()
	h:=sha256.New();n,err:=io.Copy(h,f);if err!=nil{return "",n,err}
	return hex.EncodeToString(h.Sum(nil)),n,nil
}

func hashFileWithContext(ctx context.Context, path string, limit int64) (string, int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if limit < 0 {
		return "", 0, fmt.Errorf("归档文件读取上限无效：%d", limit)
	}
	file, err := openRegularFile(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hash := sha256.New()
	var source io.Reader = file
	if limit < maxInt64Value {
		source = io.LimitReader(file, limit+1)
	}
	size, err := copyWithContext(ctx, hash, source)
	if err != nil {
		return "", size, err
	}
	if size > limit {
		return "", size, fmt.Errorf("归档压缩文件超过读取上限 %d 字节", limit)
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

func copyWithContext(ctx context.Context,dst io.Writer,src io.Reader)(int64,error) {
	buf:=make([]byte,128<<10);var total int64
	for {
		if err:=ctx.Err();err!=nil{return total,err}
		n,readErr:=src.Read(buf)
		if n>0 {written,writeErr:=dst.Write(buf[:n]);total+=int64(written);if writeErr!=nil{return total,writeErr};if written!=n{return total,io.ErrShortWrite}}
		if readErr==io.EOF{return total,nil}
		if readErr!=nil{return total,readErr}
	}
}

// verifySQLiteDatabaseIntegrity checks both SQLite's page/index integrity and
// relational foreign-key consistency before an archive is accepted or restored.
func verifySQLiteDatabaseIntegrity(ctx context.Context, db *sql.DB) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if db == nil {
		return errors.New("SQLite integrity check requires a database")
	}
	rows, err := db.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return fmt.Errorf("SQLite integrity_check 执行失败：%w", err)
	}
	count := 0
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			rows.Close()
			return err
		}
		var message string
		if err := rows.Scan(&message); err != nil {
			rows.Close()
			return err
		}
		count++
		if message != "ok" {
			rows.Close()
			return fmt.Errorf("SQLite integrity_check 失败：%s", message)
		}
	}
	rowsErr := rows.Err()
	closeErr := rows.Close()
	if err := errors.Join(rowsErr, closeErr); err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("SQLite integrity_check 返回 %d 条结果，预期 1 条 ok", count)
	}
	fkRows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("SQLite foreign_key_check 执行失败：%w", err)
	}
	if fkRows.Next() {
		var table, parent string
		var rowID sql.NullInt64
		var fkID int
		if err := fkRows.Scan(&table, &rowID, &parent, &fkID); err != nil {
			fkRows.Close()
			return err
		}
		fkRows.Close()
		return fmt.Errorf("SQLite foreign_key_check 发现约束冲突：table=%s rowid=%v parent=%s fk=%d", table, rowID, parent, fkID)
	}
	rowsErr = fkRows.Err()
	closeErr = fkRows.Close()
	if err := errors.Join(rowsErr, closeErr); err != nil {
		return err
	}
	return ctx.Err()
}

// ArchiveSQLiteVolume creates a gzip archive only after a successful WAL TRUNCATE
// checkpoint. It verifies the compressed checksum and decompressed source checksum
// before atomically publishing the archive and its manifest. The source is never deleted.
func ArchiveSQLiteVolume(ctx context.Context, sourcePath, archivePath string) (ArchiveManifest, error) {
	return archiveSQLiteVolume(ctx, sourcePath, archivePath, false)
}

func archiveSQLiteVolume(ctx context.Context, sourcePath, archivePath string, recoverManifest bool) (ArchiveManifest, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	source, err := filepath.Abs(sourcePath)
	if err != nil {
		return ArchiveManifest{}, err
	}
	archive, err := filepath.Abs(archivePath)
	if err != nil {
		return ArchiveManifest{}, err
	}
	if source == archive {
		return ArchiveManifest{}, errors.New("归档路径不能与源数据库相同")
	}
	info, err := os.Lstat(source)
	if err != nil {
		return ArchiveManifest{}, err
	}
	if !info.Mode().IsRegular() {
		return ArchiveManifest{}, errors.New("归档源必须是普通文件")
	}
	var archiveExists bool
	if info, err := os.Lstat(archive); err == nil {
		if !recoverManifest || !info.Mode().IsRegular() {
			return ArchiveManifest{}, errors.New("归档目标已存在")
		}
		archiveExists = true
	} else if !os.IsNotExist(err) {
		return ArchiveManifest{}, err
	}
	if _, err := os.Lstat(archive + ".manifest.json"); err == nil {
		return ArchiveManifest{}, errors.New("归档清单目标已存在")
	} else if !os.IsNotExist(err) {
		return ArchiveManifest{}, err
	}
	if err := os.MkdirAll(filepath.Dir(archive), 0o755); err != nil {
		return ArchiveManifest{}, err
	}

	db, err := sql.Open("sqlite", unifiedSQLiteURI(source, "rw", true))
	if err != nil {
		return ArchiveManifest{}, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	defer db.Close()
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = db.PingContext(pingCtx)
	cancel()
	if err != nil {
		return ArchiveManifest{}, fmt.Errorf("打开归档源失败：%w", err)
	}
	kind, version, err := recorder.DetectSchema(ctx, db)
	if err != nil {
		return ArchiveManifest{}, err
	}
	if kind != recorder.SchemaUnified || version != UnifiedSchemaVersion {
		return ArchiveManifest{}, fmt.Errorf("归档源不是受支持的 v1.6 事件数据库：%s v%d", kind, version)
	}
	volume, err := recorder.ReadVolumeMetadata(ctx, db)
	if err != nil {
		return ArchiveManifest{}, err
	}
	if volume.State != "SEALED" {
		return ArchiveManifest{}, fmt.Errorf("只能归档已封存分卷，当前状态：%s", volume.State)
	}
	if err := verifySQLiteDatabaseIntegrity(ctx, db); err != nil {
		return ArchiveManifest{}, fmt.Errorf("归档前数据库完整性检查失败：%w", err)
	}
	var busy, logFrames, checkpointed int
	if err := db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed); err != nil {
		return ArchiveManifest{}, fmt.Errorf("WAL checkpoint 失败：%w", err)
	}
	if busy != 0 || (logFrames >= 0 && checkpointed < logFrames) {
		return ArchiveManifest{}, fmt.Errorf("WAL checkpoint 未完成：busy=%d log=%d checkpointed=%d", busy, logFrames, checkpointed)
	}
	if err := db.Close(); err != nil {
		return ArchiveManifest{}, fmt.Errorf("关闭归档源连接失败：%w", err)
	}
	if walInfo, err := os.Stat(source + "-wal"); err == nil && walInfo.Size() > 0 {
		return ArchiveManifest{}, fmt.Errorf("WAL 文件仍有 %d 字节，保留源文件并取消归档", walInfo.Size())
	} else if err != nil && !os.IsNotExist(err) {
		return ArchiveManifest{}, err
	}

	var sourceSHA string
	var size int64
	tempPath := archive
	if archiveExists {
		sourceSHA, size, err = hashFileWithContext(ctx, source, maxInt64Value)
		if err != nil {
			return ArchiveManifest{}, err
		}
	} else {
		temp, err := os.CreateTemp(filepath.Dir(archive), ".sqlite-archive-*.tmp")
		if err != nil {
			return ArchiveManifest{}, err
		}
		tempPath = temp.Name()
		defer os.Remove(tempPath)
		gz, err := gzip.NewWriterLevel(temp, gzip.DefaultCompression)
		if err != nil {
			temp.Close()
			return ArchiveManifest{}, err
		}
		src, err := openRegularFile(source)
		if err != nil {
			gz.Close()
			temp.Close()
			return ArchiveManifest{}, err
		}
		sourceHash := sha256.New()
		copied, copyErr := copyWithContext(ctx, io.MultiWriter(gz, sourceHash), src)
		srcCloseErr := src.Close()
		gzipErr := gz.Close()
		if copyErr != nil {
			temp.Close()
			return ArchiveManifest{}, copyErr
		}
		if srcCloseErr != nil {
			temp.Close()
			return ArchiveManifest{}, srcCloseErr
		}
		if gzipErr != nil {
			temp.Close()
			return ArchiveManifest{}, gzipErr
		}
		if err := temp.Sync(); err != nil {
			temp.Close()
			return ArchiveManifest{}, err
		}
		if err := temp.Close(); err != nil {
			return ArchiveManifest{}, err
		}

		sourceSHA, size, err = hashFileWithContext(ctx, source, maxInt64Value)
		if err != nil {
			return ArchiveManifest{}, err
		}
		if sourceSHA != hex.EncodeToString(sourceHash.Sum(nil)) || size != copied {
			return ArchiveManifest{}, errors.New("归档期间源数据库发生变化，已取消发布")
		}
	}
	archiveSHA, _, err := hashFileWithContext(ctx, tempPath, maxInt64Value)
	if err != nil {
		return ArchiveManifest{}, err
	}
	verifyFile, err := openRegularFile(tempPath)
	if err != nil {
		return ArchiveManifest{}, err
	}
	verifyGzip, err := gzip.NewReader(verifyFile)
	if err != nil {
		verifyFile.Close()
		return ArchiveManifest{}, err
	}
	verifyHash := sha256.New()
	verifySize, verifyErr := copyWithContext(ctx, verifyHash, io.LimitReader(verifyGzip, size+1))
	if err := errors.Join(verifyErr, verifyGzip.Close(), verifyFile.Close()); err != nil {
		return ArchiveManifest{}, err
	}
	if verifySize != size || hex.EncodeToString(verifyHash.Sum(nil)) != sourceSHA {
		return ArchiveManifest{}, errors.New("gzip 解压校验与源数据库不一致")
	}

	manifest := ArchiveManifest{
		FormatVersion: 2, Compression: "gzip", StoreUID: volume.StoreUID,
		VolumeID: volume.VolumeID, VolumeSequence: volume.Sequence,
		SourceSHA256: sourceSHA, ArchiveSHA256: archiveSHA, SourceBytes: size,
		CreatedAt: time.Now().UTC().UnixMilli(), SchemaVersion: version,
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return ArchiveManifest{}, err
	}
	manifestTemp, err := os.CreateTemp(filepath.Dir(archive), ".sqlite-manifest-*.tmp")
	if err != nil {
		return ArchiveManifest{}, err
	}
	manifestTempPath := manifestTemp.Name()
	defer os.Remove(manifestTempPath)
	if _, err := manifestTemp.Write(manifestBytes); err != nil {
		manifestTemp.Close()
		return ArchiveManifest{}, err
	}
	if err := manifestTemp.Sync(); err != nil {
		manifestTemp.Close()
		return ArchiveManifest{}, err
	}
	if err := manifestTemp.Close(); err != nil {
		return ArchiveManifest{}, err
	}
	if !archiveExists {
		if err := publishFileNoReplace(tempPath, archive); err != nil {
			return ArchiveManifest{}, err
		}
	}
	if err := publishFileNoReplace(manifestTempPath, archive+".manifest.json"); err != nil {
		// Keep the already-published gzip. A later managed retry can
		// verify it and reconstruct the missing manifest. Removing the path
		// here could race with another process that has started recovery.
		return ArchiveManifest{}, err
	}
	return manifest, nil
}

// RestoreSQLiteArchive verifies the sidecar manifest, compressed checksum, decompressed
// checksum, size limit and SQLite integrity before atomically creating a new target file.
func RestoreSQLiteArchive(ctx context.Context,archivePath,targetPath string,maxBytes int64)(ArchiveManifest,error) {
	if ctx==nil{ctx=context.Background()}
	if maxBytes<=0{maxBytes=DefaultArchiveRestoreLimit}
	if maxBytes == maxInt64Value {
		return ArchiveManifest{}, errors.New("归档解压上限过大")
	}
	archive,err:=filepath.Abs(archivePath);if err!=nil{return ArchiveManifest{},err}
	archiveInfo,err:=os.Lstat(archive);if err!=nil{return ArchiveManifest{},err};if !archiveInfo.Mode().IsRegular(){return ArchiveManifest{},errors.New("归档必须是普通文件")}
	overhead := maxBytes / 100
	if overhead < maxArchiveRestoreOverhead {
		overhead = maxArchiveRestoreOverhead
	}
	maxArchiveBytes := maxInt64Value
	if maxBytes <= maxInt64Value-overhead {
		maxArchiveBytes = maxBytes + overhead
	}
	if archiveInfo.Size() > maxArchiveBytes {
		return ArchiveManifest{}, fmt.Errorf("归档压缩文件超过大小上限 %d 字节", maxArchiveBytes)
	}
	target,err:=filepath.Abs(targetPath);if err!=nil{return ArchiveManifest{},err}
	if archive==target{return ArchiveManifest{},errors.New("恢复目标不能覆盖归档文件")}
	if _,err:=os.Lstat(target);err==nil{return ArchiveManifest{},errors.New("恢复目标已存在")}else if !os.IsNotExist(err){return ArchiveManifest{},err}
	manifestBytes,err:=readBoundedRegularFile(archive+".manifest.json",1<<20);if err!=nil{return ArchiveManifest{},fmt.Errorf("读取归档清单失败：%w",err)}
	var manifest ArchiveManifest
	if err:=json.Unmarshal(manifestBytes,&manifest);err!=nil{return ArchiveManifest{},err}
	if manifest.FormatVersion!=2||manifest.Compression!="gzip"||manifest.SchemaVersion!=UnifiedSchemaVersion||
		manifest.StoreUID==""||manifest.VolumeID==""||manifest.VolumeSequence<1 {
		return ArchiveManifest{},errors.New("不支持的归档清单版本、分卷身份或压缩格式")
	}
	archiveSHA,_,err:=hashFileWithContext(ctx,archive,maxArchiveBytes);if err!=nil{return ArchiveManifest{},err}
	if archiveSHA!=manifest.ArchiveSHA256{return ArchiveManifest{},errors.New("归档文件 SHA-256 校验失败")}
	if err:=os.MkdirAll(filepath.Dir(target),0o755);err!=nil{return ArchiveManifest{},err}
	temp,err:=os.CreateTemp(filepath.Dir(target),".sqlite-restore-*.tmp");if err!=nil{return ArchiveManifest{},err}
	tempPath:=temp.Name();defer os.Remove(tempPath)
	archiveFile,err:=openRegularFile(archive);if err!=nil{temp.Close();return ArchiveManifest{},err}
	gz,err:=gzip.NewReader(archiveFile);if err!=nil{archiveFile.Close();temp.Close();return ArchiveManifest{},err}
	hash:=sha256.New()
	size,copyErr:=copyWithContext(ctx,io.MultiWriter(temp,hash),io.LimitReader(gz,maxBytes+1))
	gzCloseErr:=gz.Close();archiveCloseErr:=archiveFile.Close()
	if copyErr!=nil{temp.Close();return ArchiveManifest{},copyErr}
	if gzCloseErr!=nil{temp.Close();return ArchiveManifest{},gzCloseErr}
	if archiveCloseErr!=nil{temp.Close();return ArchiveManifest{},archiveCloseErr}
	if size>maxBytes{temp.Close();return ArchiveManifest{},fmt.Errorf("归档解压后超过大小上限 %d 字节",maxBytes)}
	if size!=manifest.SourceBytes||hex.EncodeToString(hash.Sum(nil))!=manifest.SourceSHA256{temp.Close();return ArchiveManifest{},errors.New("归档解压内容与源 SHA-256 清单不一致")}
	if err:=temp.Sync();err!=nil{temp.Close();return ArchiveManifest{},err}
	if err:=temp.Close();err!=nil{return ArchiveManifest{},err}

	check,err:=sql.Open("sqlite",unifiedSQLiteURI(tempPath,"ro",false));if err!=nil{return ArchiveManifest{},err}
	check.SetMaxOpenConns(1)
	if err := verifySQLiteDatabaseIntegrity(ctx, check); err != nil {
		check.Close()
		return ArchiveManifest{}, fmt.Errorf("恢复数据库完整性检查失败：%w", err)
	}
	kind,version,err:=recorder.DetectSchema(ctx,check)
	if err!=nil{check.Close();return ArchiveManifest{},err}
	if kind!=recorder.SchemaUnified||version!=manifest.SchemaVersion{check.Close();return ArchiveManifest{},errors.New("恢复数据库 schema 与归档清单不一致")}
	volume,err:=recorder.ReadVolumeMetadata(ctx,check)
	if err!=nil{check.Close();return ArchiveManifest{},err}
	if volume.StoreUID!=manifest.StoreUID||volume.VolumeID!=manifest.VolumeID||volume.Sequence!=manifest.VolumeSequence||volume.State!="SEALED" {
		check.Close()
		return ArchiveManifest{},errors.New("恢复数据库分卷身份与归档清单不一致")
	}
	if err:=check.Close();err!=nil{return ArchiveManifest{},err}
	if err:=os.Chmod(tempPath,0o600);err!=nil{return ArchiveManifest{},err}
	if err:=publishFileNoReplace(tempPath,target);err!=nil{return ArchiveManifest{},err}
	return manifest,nil
}
