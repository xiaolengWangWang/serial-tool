package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadBoundedRegularFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "input.json")
	if err := os.WriteFile(path, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := readBoundedRegularFile(path, 5)
	if err != nil || string(data) != "12345" {
		t.Fatalf("read within limit = %q, %v", data, err)
	}
	if _, err := readBoundedRegularFile(path, 4); err == nil {
		t.Fatal("accepted a file larger than the configured limit")
	}
	if _, err := readBoundedRegularFile(dir, 1024); err == nil {
		t.Fatal("accepted a directory as a regular file")
	}
	if _, err := readBoundedRegularFile(path, 0); err == nil {
		t.Fatal("accepted a non-positive size limit")
	}
}

func TestReadBoundedRegularFileRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink creation is unavailable: %v", err)
	}
	if _, err := readBoundedRegularFile(link, 1024); err == nil {
		t.Fatal("accepted a symlink")
	}
}
