package owned

import (
	"os"
	"testing"
	"time"
)

func TestProcessOfFindsTheRunningTestProcess(t *testing.T) {
	t.Parallel()

	found, seen := ProcessOf(t.Context(), os.Getpid())

	if !seen {
		t.Fatal("ProcessOf() did not find the running process")
	}

	if found.Parent != os.Getppid() || found.CommandLine == "" ||
		time.Since(found.Started) < 0 || time.Since(found.Started) > 24*time.Hour {
		t.Fatalf("ProcessOf() = %+v, want the parent, the start and the command line", found)
	}
}
