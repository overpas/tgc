package background

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestTrimLogKeepsOnlyTheLastPartOfALargeLog(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "tgc.log")
	content := bytes.Repeat([]byte("old line\n"), 200)
	content = append(content, bytes.Repeat([]byte("new\n"), 200)...)
	writeErr := os.WriteFile(path, content, 0o600)

	trimErr := trimLog(path, 1000)

	root, rootErr := os.OpenRoot(filepath.Dir(path))
	got, readErr := root.ReadFile("tgc.log")

	if rootErr != nil || writeErr != nil || trimErr != nil || readErr != nil {
		t.Fatalf("errors = %v, %v, %v, %v", rootErr, writeErr, trimErr, readErr)
	}

	if len(got) != 500 || !bytes.HasSuffix(content, got) {
		t.Fatalf("log has %d bytes, want the last 500 bytes of the old log", len(got))
	}
}

func TestTrimLogLeavesASmallLogAndNeedsNoLog(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "tgc.log")
	writeErr := os.WriteFile(path, []byte("tgc runs.\n"), 0o600)

	smallErr := trimLog(path, 1000)
	missingErr := trimLog(filepath.Join(t.TempDir(), "none.log"), 1000)

	root, rootErr := os.OpenRoot(filepath.Dir(path))
	got, readErr := root.ReadFile("tgc.log")

	if rootErr != nil || writeErr != nil || smallErr != nil || missingErr != nil || readErr != nil ||
		string(got) != "tgc runs.\n" {
		t.Fatalf("log = %q, errors = %v, %v, %v, %v", got, writeErr, smallErr, missingErr, readErr)
	}
}
