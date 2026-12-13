package main

import (
	"context"
	"io"
	"testing"

	"github.com/overpas/tgc/internal/store"
)

func TestAnnounceKeepsAVersionUnsentUntilTheLoopTakesIt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, err := store.Open()
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}

	term := terminal{stdin: nil, reader: nil, stdout: io.Discard, stderr: io.Discard}
	texts := make(chan string)

	gone, cancel := context.WithCancel(t.Context())
	cancel()

	announce(gone, term, dir, "0.1.0", "0.2.0", texts)

	missed, err := dir.LoadReleaseCheck()
	if err != nil || missed.Latest != "0.2.0" || missed.Notified != "" {
		t.Fatalf("after a loop that never read = %+v, %v, want latest 0.2.0 and nothing notified",
			missed, err)
	}

	received := make(chan string, 1)

	go func() { received <- <-texts }()

	announce(t.Context(), term, dir, "0.1.0", "0.2.0", texts)

	got := <-received
	if want := "tgc 0.2.0 is available. Run tgc update at the Mac."; got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}

	sent, err := dir.LoadReleaseCheck()
	if err != nil || sent.Notified != "0.2.0" {
		t.Fatalf("after the loop took it = %+v, %v, want notified 0.2.0", sent, err)
	}
}
