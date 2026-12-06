package core

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestMacOSBundleVersionMatchesCoreVersion(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "resources", "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile("<key>CFBundleShortVersionString</key>\\s*<string>([^<]+)</string>")
	match := re.FindSubmatch(data)
	if len(match) != 2 {
		t.Fatal("Info.plist is missing CFBundleShortVersionString")
	}
	if got := string(match[1]); got != Version {
		t.Fatalf("macOS bundle version = %q, core version = %q", got, Version)
	}
}

func TestReleaseNotesMatchCoreVersion(t *testing.T) {
	path := filepath.Join("..", "docs", "releases", "release-v"+Version+".md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("release notes for v%s are required: %v", Version, err)
	}
	firstLine := strings.SplitN(strings.TrimSpace(string(data)), "\n", 2)[0]
	if !strings.HasPrefix(firstLine, "# CommBox v"+Version+" — ") {
		t.Fatalf("release notes title %q does not match core version %q", firstLine, Version)
	}
}
