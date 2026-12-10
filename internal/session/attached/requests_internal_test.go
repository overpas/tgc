package attached

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/session/owned"
)

const (
	askPayload = `{"hook_event_name":"PermissionRequest","session_id":"s1","cwd":"/work/app",` +
		`"tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`
	askWait     = 5 * time.Second
	oneShotRun  = "claude -p fix"
	allowOutput = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest",` +
		`"decision":{"behavior":"allow"}}}`
	refuseOutput = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest",` +
		`"decision":{"behavior":"deny","message":"The owner refused this."}}}`
)

func TestAskRequestOfADeskSessionWaitsForTheDecisionAndEndsWithIt(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		finish     func(driver *Driver, requestID string) error
		wantOutput string
	}{
		{
			name: "allow",
			finish: func(driver *Driver, requestID string) error {
				return driver.Answer(requestID, true, "")
			},
			wantOutput: allowOutput,
		},
		{
			name: "refuse",
			finish: func(driver *Driver, requestID string) error {
				return driver.Answer(requestID, false, "The owner refused this.")
			},
			wantOutput: refuseOutput,
		},
		{
			name: "release",
			finish: func(driver *Driver, requestID string) error {
				return driver.Release(requestID)
			},
			wantOutput: "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			base := filepath.Join("/tmp", "prm"+rand.Text()[:8])
			path := filepath.Join(base, "prompt.sock")

			t.Cleanup(func() { _ = os.RemoveAll(base) })

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
			}

			wrapped, wrapErr := Wrap(testPID, []byte(askPayload))
			if err != nil || wrapErr != nil {
				t.Fatalf("prepare failed: %v, %v", err, wrapErr)
			}

			driver := New(home)
			events := make(chan Event, 4)

			server, serveErr := driver.ServePrompts(t.Context(), path, func(event Event) {
				events <- event
			})
			if serveErr != nil {
				t.Fatal(serveErr)
			}

			t.Cleanup(func() { _ = server.Close() })

			ctx, cancel := context.WithTimeout(t.Context(), askWait)
			defer cancel()

			replies := make(chan []byte, 1)

			go func() { replies <- Ask(ctx, path, wrapped) }()

			var asked Event

			select {
			case asked = <-events:
			case <-ctx.Done():
				t.Fatal("the request gave no event")
			}

			time.Sleep(50 * time.Millisecond)

			waiting := len(replies)
			finishErr := test.finish(driver, asked.RequestID)
			reply := <-replies
			again := driver.Release(asked.RequestID)

			if waiting != 0 || finishErr != nil || string(reply) != test.wantOutput ||
				!errors.Is(again, ErrUnknownRequest) {
				t.Fatalf("answered early = %d, finish = %v, reply = %q, again = %v",
					waiting, finishErr, reply, again)
			}

			want := Event{
				Kind: EventRequest, Key: deskHostID, SessionID: "s1", Folder: testFolder,
				Name: deskTitle, ProcessID: testPID, Text: "rm -rf build",
				Step: Step{Tool: "Bash", Detail: "rm -rf build"}, Busy: false, PlaceholderName: "",
				RequestID: asked.RequestID,
			}

			if asked != want || asked.RequestID == "" {
				t.Fatalf("event = %+v, want %+v", asked, want)
			}
		})
	}
}

func TestAskRequestEndsWithNoDecisionWhenTheServerCloses(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	base := filepath.Join("/tmp", "prm"+rand.Text()[:8])
	path := filepath.Join(base, "prompt.sock")

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
	}

	wrapped, wrapErr := Wrap(testPID, []byte(askPayload))
	if err != nil || wrapErr != nil {
		t.Fatalf("prepare failed: %v, %v", err, wrapErr)
	}

	driver := New(home)
	events := make(chan Event, 4)

	server, serveErr := driver.ServePrompts(t.Context(), path, func(event Event) {
		events <- event
	})
	if serveErr != nil {
		t.Fatal(serveErr)
	}

	ctx, cancel := context.WithTimeout(t.Context(), askWait)
	defer cancel()

	replies := make(chan []byte, 1)

	go func() { replies <- Ask(ctx, path, wrapped) }()

	asked := <-events
	closeErr := server.Close()
	reply := <-replies
	again := driver.Release(asked.RequestID)

	if closeErr != nil || reply != nil || !errors.Is(again, ErrUnknownRequest) || len(events) != 0 {
		t.Fatalf("Close() = %v, reply = %q, again = %v, %d more events",
			closeErr, reply, again, len(events))
	}
}

func TestAskRequestEndsWithAGoneEventWhenTheHookGoesAway(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	base := filepath.Join("/tmp", "prm"+rand.Text()[:8])
	path := filepath.Join(base, "prompt.sock")

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
	}

	wrapped, wrapErr := Wrap(testPID, []byte(askPayload))
	if err != nil || wrapErr != nil {
		t.Fatalf("prepare failed: %v, %v", err, wrapErr)
	}

	driver := New(home)
	events := make(chan Event, 4)

	server, serveErr := driver.ServePrompts(t.Context(), path, func(event Event) {
		events <- event
	})
	if serveErr != nil {
		t.Fatal(serveErr)
	}

	t.Cleanup(func() { _ = server.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), askWait)
	defer cancel()

	hookCtx, hookGone := context.WithCancel(ctx)
	defer hookGone()

	replies := make(chan []byte, 1)

	go func() { replies <- Ask(hookCtx, path, wrapped) }()

	asked := <-events

	hookGone()

	var ended Event

	select {
	case ended = <-events:
	case <-ctx.Done():
		t.Fatal("the end of the hook gave no event")
	}

	answerErr := driver.Answer(asked.RequestID, true, "")

	if ended.Kind != EventRequestGone || ended.RequestID != asked.RequestID ||
		ended.Key != deskHostID || !errors.Is(answerErr, ErrUnknownRequest) {
		t.Fatalf("event = %+v, Answer() = %v", ended, answerErr)
	}
}

func TestAskRequestEndsWithNoDecisionAndAnExpiredEventAtTheTimeLimitOfTgc(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	base := filepath.Join("/tmp", "prm"+rand.Text()[:8])
	path := filepath.Join(base, "prompt.sock")

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
	}

	wrapped, wrapErr := Wrap(testPID, []byte(askPayload))
	if err != nil || wrapErr != nil {
		t.Fatalf("prepare failed: %v, %v", err, wrapErr)
	}

	driver := New(home)
	driver.requests.limit = 50 * time.Millisecond
	events := make(chan Event, 4)

	server, serveErr := driver.ServePrompts(t.Context(), path, func(event Event) {
		events <- event
	})
	if serveErr != nil {
		t.Fatal(serveErr)
	}

	t.Cleanup(func() { _ = server.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), askWait)
	defer cancel()

	reply := Ask(ctx, path, wrapped)
	asked := <-events
	ended := <-events

	if reply != nil || asked.Kind != EventRequest || ended.Kind != EventRequestExpired ||
		ended.RequestID != asked.RequestID {
		t.Fatalf("reply = %q, events = %+v and %+v", reply, asked, ended)
	}
}

func TestAskRequestEndsAtOnceWithNoDecisionAndNoEventWhenTheSessionGetsNoButtons(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		record  string
		command string
		payload string
		raw     string
	}{
		{
			name: "session of tgc", record: termRecord, payload: askPayload, raw: "",
			command: "claude -p --input-format stream-json --output-format stream-json --verbose",
		},
		{
			name: "one-shot run", record: termRecord, command: oneShotRun, payload: askPayload,
			raw: "",
		},
		{
			name: "body that is not an envelope", record: deskRecord, command: anyCommand,
			payload: "", raw: "not json",
		},
		{
			name: "event that is not a permission request", record: deskRecord, command: anyCommand,
			payload: stopPayload, raw: "",
		},
		{
			name: "request with no tool", record: deskRecord, command: anyCommand, raw: "",
			payload: `{"hook_event_name":"PermissionRequest","session_id":"s1","cwd":"/work/app"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			base := filepath.Join("/tmp", "prm"+rand.Text()[:8])
			path := filepath.Join(base, "prompt.sock")

			t.Cleanup(func() { _ = os.RemoveAll(base) })

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/sessions/4242.json", []byte(test.record), 0o600)
			}

			wrapped := []byte(test.raw)

			if test.raw == "" {
				wrapped, err = Wrap(testPID, []byte(test.payload))
			}

			if err != nil {
				t.Fatalf("prepare failed: %v", err)
			}

			driver := New(home)
			driver.lookup = func(context.Context, int) (owned.Process, bool) {
				return owned.Process{Parent: 0, Started: time.Time{}, CommandLine: test.command}, true
			}

			events := make(chan Event, 4)

			server, serveErr := driver.ServePrompts(t.Context(), path, func(event Event) {
				events <- event
			})
			if serveErr != nil {
				t.Fatal(serveErr)
			}

			t.Cleanup(func() { _ = server.Close() })

			ctx, cancel := context.WithTimeout(t.Context(), askWait)
			defer cancel()

			started := time.Now()
			reply := Ask(ctx, path, wrapped)

			if reply != nil || len(events) != 0 || time.Since(started) > time.Second {
				t.Fatalf("reply = %q, %d events after %v", reply, len(events), time.Since(started))
			}
		})
	}
}
