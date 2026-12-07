package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
)

// openRegularFile rejects symlinks and path replacement between Lstat and Open.
func openRegularFile(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("目标必须是普通文件，不接受符号链接或目录")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	after, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !after.Mode().IsRegular() || !os.SameFile(before, after) {
		file.Close()
		return nil, errors.New("文件在读取前发生替换，已拒绝读取")
	}
	return file, nil
}


// publishFileNoReplace atomically publishes a completed managed file without
// replacing an existing destination. Managed SQLite volumes must fail closed
// when same-filesystem hard links are unavailable: copying into the final
// .sqlite3 name could leave a truncated published volume after process failure.
func publishFileNoReplace(tempPath, destinationPath string) error {
	return publishFileNoReplaceWithLink(tempPath, destinationPath, os.Link)
}

func publishFileNoReplaceWithLink(tempPath, destinationPath string, link func(string, string) error) error {
	if err := link(tempPath, destinationPath); err != nil {
		return fmt.Errorf("原子发布文件失败（硬链接不可用，拒绝非原子复制；目标不得覆盖）：%w", err)
	}
	return nil
}

// publishDiagnosticFileNoReplace is only for completed diagnostic exports.
// A diagnostic archive may use an exclusive-create copy when hard links are
// unsupported; this fallback must never be used for managed SQLite volumes.
func publishDiagnosticFileNoReplace(tempPath, destinationPath string) error {
	return publishDiagnosticFileNoReplaceWithLink(tempPath, destinationPath, os.Link)
}

func publishDiagnosticFileNoReplaceWithLink(tempPath, destinationPath string, link func(string, string) error) error {
	if err := link(tempPath, destinationPath); err == nil {
		return nil
	}
	if err := copyFileNoReplace(tempPath, destinationPath); err != nil {
		return fmt.Errorf("诊断文件发布失败（硬链接不可用，独占复制回退失败；目标不得覆盖）：%w", err)
	}
	return nil
}

// copyFileNoReplace copies a regular source file to a destination created with
// O_EXCL. A failed or incomplete copy is removed; an existing destination is
// never truncated or replaced.
func copyFileNoReplace(sourcePath, destinationPath string) error {
	source, err := openRegularFile(sourcePath)
	if err != nil {
		return err
	}
	defer source.Close()

	info, err := source.Stat()
	if err != nil {
		return err
	}
	destination, err := os.OpenFile(destinationPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	removeIncomplete := true
	defer func() {
		_ = destination.Close()
		if removeIncomplete {
			_ = os.Remove(destinationPath)
		}
	}()

	if _, err := io.Copy(destination, source); err != nil {
		return err
	}
	if err := destination.Sync(); err != nil {
		return err
	}
	if err := destination.Close(); err != nil {
		return err
	}
	removeIncomplete = false
	return nil
}

// readBoundedRegularFileWithContext reads a regular file under a byte cap and
// stops promptly when its caller's context is cancelled.
func readBoundedRegularFileWithContext(ctx context.Context, path string, limit int64) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if limit <= 0 || limit == int64(^uint64(0)>>1) {
		return nil, fmt.Errorf("文件读取上限无效：%d", limit)
	}
	file, err := openRegularFile(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("文件大小 %d bytes 超过读取上限 %d bytes", info.Size(), limit)
	}
	var buffer bytes.Buffer
	if info.Size() > 0 {
		buffer.Grow(int(info.Size()))
	}
	size, err := copyWithContext(ctx, &buffer, io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if size > limit {
		return nil, fmt.Errorf("读取期间文件超过大小上限 %d bytes", limit)
	}
	return buffer.Bytes(), nil
}

// readBoundedRegularFile reads a regular file with an in-read byte cap.
func readBoundedRegularFile(path string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("文件读取上限无效：%d", limit)
	}
	file, err := openRegularFile(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("文件大小 %d bytes 超过读取上限 %d bytes", info.Size(), limit)
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("读取期间文件超过大小上限 %d bytes", limit)
	}
	return data, nil
}
