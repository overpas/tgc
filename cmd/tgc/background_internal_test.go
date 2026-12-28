package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/store"
)

func TestAwaitRunFailsWhenTheReadOfTheSecretsFailed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, openErr := store.Open()
	saveErr := dir.SaveRun(store.Run{
		StartedAt: time.Time{}, Problem: "Any reason.", SecretsUnread: true,
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := awaitRun(ctx, dir, t.TempDir())

	want := "tgc stopped: Any reason."
	if errors.Join(openErr, saveErr) != nil || err == nil || err.Error() != want {
		t.Fatalf("awaitRun() = %v, errors = %v, %v", err, openErr, saveErr)
	}
}

func TestAwaitRunEndsAsBeforeAfterAnotherProblem(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, openErr := store.Open()
	saveErr := dir.SaveRun(store.Run{
		StartedAt: time.Time{}, Problem: "Any reason.", SecretsUnread: false,
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := awaitRun(ctx, dir, t.TempDir())

	if errors.Join(openErr, saveErr) != nil || err != nil {
		t.Fatalf("awaitRun() = %v, errors = %v, %v", err, openErr, saveErr)
	}
}

func TestAwaitRunTellsThatTgcStillWaitsWhenTheContextEndsBeforeAnOutcome(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, openErr := store.Open()
	saveErr := dir.SaveRun(store.Run{
		StartedAt: time.Time{}, Problem: "", SecretsUnread: false,
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := awaitRun(ctx, dir, t.TempDir())

	if errors.Join(openErr, saveErr) != nil || !errors.Is(err, errStillStarting) {
		t.Fatalf("awaitRun() = %v, errors = %v, %v", err, openErr, saveErr)
	}
}
