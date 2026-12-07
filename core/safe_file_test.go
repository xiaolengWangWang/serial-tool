package core

import (
	"errors"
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


func TestPublishDiagnosticFileNoReplaceFallsBackWhenHardLinksUnsupported(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "complete.tmp")
	destination := filepath.Join(dir, "diagnostic.zip")
	want := []byte("complete diagnostic archive")
	if err := os.WriteFile(source, want, 0o600); err != nil {
		t.Fatal(err)
	}

	err := publishDiagnosticFileNoReplaceWithLink(source, destination, func(string, string) error {
		return errors.ErrUnsupported
	})
	if err != nil {
		t.Fatalf("expected exclusive-create copy fallback when hard links are unsupported: %v", err)
	}
	got, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("published bytes = %q, want %q", got, want)
	}
}

func TestPublishDiagnosticFileNoReplaceFallbackDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "complete.tmp")
	destination := filepath.Join(dir, "existing.zip")
	if err := os.WriteFile(source, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := publishDiagnosticFileNoReplaceWithLink(source, destination, func(string, string) error {
		return errors.ErrUnsupported
	})
	if err == nil {
		t.Fatal("fallback overwrote an existing destination")
	}
	got, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep" {
		t.Fatalf("existing destination changed to %q", got)
	}
}


func TestPublishManagedFileRequiresAtomicHardLink(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "volume.sqlite3.pending")
	destination := filepath.Join(dir, "volume.sqlite3")
	if err := os.WriteFile(source, []byte("complete sqlite volume"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := publishFileNoReplaceWithLink(source, destination, func(string, string) error {
		return errors.ErrUnsupported
	})
	if err == nil {
		t.Fatal("managed volume publication must fail when atomic hard links are unsupported")
	}
	if _, statErr := os.Lstat(destination); !os.IsNotExist(statErr) {
		t.Fatalf("non-atomic fallback created a final managed volume: %v", statErr)
	}
}
