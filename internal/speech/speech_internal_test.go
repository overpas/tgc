package speech

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCleanRemovesWhatACrashLeftAndKeepsTheModelsAndTheChoice(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	call := filepath.Join(folder, "work", "call-123")

	err := errors.Join(
		os.MkdirAll(call, 0o700),
		os.WriteFile(filepath.Join(call, "in.oga"), []byte("sound"), 0o600),
		os.WriteFile(filepath.Join(folder, speechModelFile), []byte("m"), 0o600),
		os.WriteFile(filepath.Join(folder, detectorModelFile), []byte("d"), 0o600),
		os.WriteFile(filepath.Join(folder, "choice.json"), []byte(`{"asked":true,"on":true}`), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

	err = New(folder).Clean()
	if err != nil {
		t.Fatal(err)
	}

	left, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(left))
	for _, entry := range left {
		names = append(names, entry.Name())
	}

	want := []string{"choice.json", detectorModelFile, speechModelFile}
	if !slices.Equal(names, want) {
		t.Fatalf("folder holds %v, want %v", names, want)
	}
}
