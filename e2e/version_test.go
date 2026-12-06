//go:build e2e

package e2e_test

import (
	"os/exec"
	"testing"
)

func TestBinaryPrintsVersionLine(t *testing.T) {
	t.Parallel()

	output, err := exec.CommandContext(t.Context(), "go", "run", "../cmd/tgc", "version").Output()
	if err != nil {
		t.Fatalf("tgc failed: %v", err)
	}

	if got, want := string(output), "tgc dev\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}
