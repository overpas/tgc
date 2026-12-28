//go:build addon

package mod_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/overpas/tgc/mod"
)

func TestClaudeCodeAcceptsTheAddOn(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	home := t.TempDir()

	files, err := mod.Files(filepath.Join(home, "prompt.sock"))
	if err != nil {
		t.Fatal(err)
	}

	for name, data := range files {
		target := filepath.Join(folder, name)

		mkdirErr := os.MkdirAll(filepath.Dir(target), 0o700)
		if mkdirErr != nil {
			t.Fatal(mkdirErr)
		}

		writeErr := os.WriteFile(target, data, 0o600)
		if writeErr != nil {
			t.Fatal(writeErr)
		}
	}

	validate := exec.CommandContext(t.Context(), "claude", "plugin", "validate", "tgc")
	validate.Dir = folder

	validate.Env = append(os.Environ(), "HOME="+home)

	output, runErr := validate.CombinedOutput()

	if runErr != nil || !strings.Contains(string(output), "Validation passed") {
		t.Fatalf("claude plugin validate = %v, want a pass:\n%s", runErr, output)
	}
}

func TestTheDirectoryCheckAcceptsThePublishedPlugin(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	validate := exec.CommandContext(
		t.Context(), "claude", "plugin", "validate", "../plugin",
		"--profile", "directory", "--strict",
	)

	validate.Env = append(os.Environ(), "HOME="+home)

	output, runErr := validate.CombinedOutput()

	if runErr != nil || !strings.Contains(string(output), "Validation passed") {
		t.Fatalf("claude plugin validate = %v, want a pass:\n%s", runErr, output)
	}
}

func TestClaudeCodeAcceptsTheMarketplaceOfTheRepository(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	validate := exec.CommandContext(t.Context(), "claude", "plugin", "validate", "..", "--strict")

	validate.Env = append(os.Environ(), "HOME="+home)

	output, runErr := validate.CombinedOutput()

	if runErr != nil || !strings.Contains(string(output), "Validation passed") {
		t.Fatalf("claude plugin validate = %v, want a pass:\n%s", runErr, output)
	}
}
