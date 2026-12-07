//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"syscall"
	"testing"
	"time"
)

const (
	statePath   = "Library/Application Support/tgc/state.json"
	pollTries   = 500
	pollGap     = 20 * time.Millisecond
	pollTimeout = pollTries * pollGap
)

type stateFile struct {
	root *os.Root
}

func (s stateFile) WaitUntil(t *testing.T, match func(state string) bool) {
	t.Helper()

	deadline := time.Now().Add(pollTimeout)

	for time.Now().Before(deadline) {
		data, err := s.root.ReadFile(statePath)
		if err == nil && match(string(data)) {
			return
		}

		time.Sleep(pollGap)
	}

	t.Fatal("the state file never matched")
}

type processID int

func (p processID) WaitEnded() bool {
	deadline := time.Now().Add(pollTimeout)

	for time.Now().Before(deadline) {
		if errors.Is(syscall.Kill(int(p), 0), syscall.ESRCH) {
			return true
		}

		time.Sleep(pollGap)
	}

	return false
}
