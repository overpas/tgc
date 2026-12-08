package main

import (
	"errors"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/store"
)

func TestLockWithRetryWaitsForAnotherTgcToLetGo(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, err := store.Open()
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}

	held, err := dir.Lock()
	if err != nil {
		t.Fatalf("Lock() = %v", err)
	}

	_, refusedErr := lockWithRetry(t.Context(), dir, 1, time.Millisecond)

	released := time.AfterFunc(50*time.Millisecond, func() { _ = held.Release() })
	defer released.Stop()

	lock, waitedErr := lockWithRetry(t.Context(), dir, 20, 20*time.Millisecond)
	if waitedErr == nil {
		_ = lock.Release()
	}

	if !errors.Is(refusedErr, errRunning) || waitedErr != nil {
		t.Fatalf("lockWithRetry() = %v, %v, want a refusal with one try and a lock after the release",
			refusedErr, waitedErr)
	}
}

func TestLockWithRetryRefusesWhenAnotherTgcKeepsTheLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, err := store.Open()
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}

	held, err := dir.Lock()
	if err != nil {
		t.Fatalf("Lock() = %v", err)
	}

	defer func() { _ = held.Release() }()

	_, err = lockWithRetry(t.Context(), dir, 3, time.Millisecond)

	if !errors.Is(err, errRunning) {
		t.Fatalf("lockWithRetry() = %v, want %v", err, errRunning)
	}
}
