//go:build !standin

package deskwindow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestFailedCommandGivesTheReasonThatItPrinted(t *testing.T) {
	t.Parallel()

	command := newCommand(t.Context(), shellPath)
	command.Args = append(command.Args, "-c",
		"echo Starting; echo 'Error: update Claude Code.'; exit 3")

	err := runToEnd(t.Context(), command)

	if err == nil || err.Error() != "Error: update Claude Code" {
		t.Fatalf("runToEnd() = %v, want the printed reason", err)
	}
}

func TestCommandOverTheTimeLimitEndsWithItsProcesses(t *testing.T) {
	t.Parallel()

	written := filepath.Join(t.TempDir(), "child")

	limited, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	command := newCommand(limited, shellPath)
	command.Args = append(command.Args, "-c", `sleep 60 & echo $! > "$0"; wait`, written)

	err := runToEnd(limited, command)

	content, readErr := os.ReadFile(filepath.Clean(written))
	child, parseErr := strconv.Atoi(strings.TrimSpace(string(content)))

	if !errors.Is(err, errTooSlow) || readErr != nil || parseErr != nil {
		t.Fatalf("runToEnd() = %v, child %q: %v %v", err, content, readErr, parseErr)
	}

	deadline := time.Now().Add(10 * time.Second)
	for !errors.Is(syscall.Kill(child, 0), syscall.ESRCH) {
		if time.Now().After(deadline) {
			t.Fatalf("the child %d still runs", child)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func TestCommandOfTheWindowGetsNoVariableOfTgc(t *testing.T) {
	t.Setenv("TGC_API_HASH", "x")

	command := newCommand(t.Context(), shellPath)

	var secrets []string

	for _, entry := range command.Env {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, secretPrefix) {
			secrets = append(secrets, name)
		}
	}

	if len(command.Env) == 0 || len(secrets) > 0 {
		t.Fatalf("environment has %d entries, of tgc %q, want those of the parent without tgc",
			len(command.Env), secrets)
	}
}
