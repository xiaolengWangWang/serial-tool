package core

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// readBoundedRegularFile reads a regular file without trusting a prior Stat.
// It rejects symlinks and path replacement, and enforces the byte limit while
// reading so concurrent growth cannot turn a bounded input into an unbounded
// allocation.
func readBoundedRegularFile(path string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("文件读取上限无效：%d", limit)
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("目标必须是普通文件，不接受符号链接或目录")
	}
	if before.Size() > limit {
		return nil, fmt.Errorf("文件大小 %d bytes 超过读取上限 %d bytes", before.Size(), limit)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !after.Mode().IsRegular() || !os.SameFile(before, after) {
		return nil, errors.New("文件在读取前发生替换，已拒绝读取")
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
