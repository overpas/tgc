package main

import (
	"context"
	"io"
	"slices"
	"testing"

	"github.com/overpas/tgc/internal/store"
)

const foundVersion = "0.2.0"

type memoryChecks struct {
	check store.ReleaseCheck
}

func (m *memoryChecks) LoadReleaseCheck() (store.ReleaseCheck, error) {
	return m.check, nil
}

func (m *memoryChecks) SaveReleaseCheck(check store.ReleaseCheck) error {
	m.check = check

	return nil
}

type savedCheck struct {
	check     store.ReleaseCheck
	textsSent int
}

type orderedChecks struct {
	texts chan string
	saves []savedCheck
}

func (o *orderedChecks) LoadReleaseCheck() (store.ReleaseCheck, error) {
	return store.ReleaseCheck{Latest: "", Notified: ""}, nil
}

func (o *orderedChecks) SaveReleaseCheck(check store.ReleaseCheck) error {
	o.saves = append(o.saves, savedCheck{check: check, textsSent: len(o.texts)})

	return nil
}

func TestAnnounceSavesTheVersionBeforeItSendsTheText(t *testing.T) {
	t.Parallel()

	term := terminal{stdin: nil, reader: nil, stdout: io.Discard, stderr: io.Discard}
	texts := make(chan string, 1)
	checks := &orderedChecks{texts: texts, saves: nil}

	announce(t.Context(), term, checks, "0.1.0", foundVersion, texts)

	want := []savedCheck{
		{check: store.ReleaseCheck{Latest: foundVersion, Notified: ""}, textsSent: 0},
		{check: store.ReleaseCheck{Latest: foundVersion, Notified: foundVersion}, textsSent: 1},
	}
	if !slices.Equal(checks.saves, want) {
		t.Fatalf("saves = %+v, want %+v", checks.saves, want)
	}
}

func TestAnnounceKeepsAVersionUnsentWhenTheLoopNeverReads(t *testing.T) {
	t.Parallel()

	term := terminal{stdin: nil, reader: nil, stdout: io.Discard, stderr: io.Discard}
	checks := new(memoryChecks)

	gone, cancel := context.WithCancel(t.Context())
	cancel()

	announce(gone, term, checks, "0.1.0", foundVersion, make(chan string))

	want := store.ReleaseCheck{Latest: foundVersion, Notified: ""}
	if checks.check != want {
		t.Fatalf("check = %+v, want %+v", checks.check, want)
	}
}

func TestAnnounceSendsTheTextAndMarksTheVersionNotified(t *testing.T) {
	t.Parallel()

	term := terminal{stdin: nil, reader: nil, stdout: io.Discard, stderr: io.Discard}
	checks := new(memoryChecks)
	texts := make(chan string)
	received := make(chan string, 1)

	go func() { received <- <-texts }()

	announce(t.Context(), term, checks, "0.1.0", foundVersion, texts)

	got := <-received
	if want := "tgc 0.2.0 is available." + updateRunText; got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}

	want := store.ReleaseCheck{Latest: foundVersion, Notified: foundVersion}
	if checks.check != want {
		t.Fatalf("check = %+v, want %+v", checks.check, want)
	}
}
