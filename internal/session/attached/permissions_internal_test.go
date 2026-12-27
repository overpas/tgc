package attached

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/session/owned"
)

const (
	askPayload = `{"hook_event_name":"PermissionRequest","session_id":"s1","cwd":"/work/app",` +
		`"tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`
	askWait       = 5 * time.Second
	oneShotRun    = "claude -p fix"
	tgcSessionRun = "claude -p --input-format stream-json --output-format stream-json --verbose"
	allowOutput   = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest",` +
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
				return driver.Allow(requestID)
			},
			wantOutput: allowOutput,
		},
		{
			name: "refuse",
			finish: func(driver *Driver, requestID string) error {
				return driver.Refuse(requestID, "The owner refused this.")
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
				err = errors.Join(
					root.MkdirAll(".claude/sessions", 0o750),
					root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600),
					root.MkdirAll(".claude/projects/-work-app", 0o750),
					root.WriteFile(".claude/projects/-work-app/s1.jsonl", []byte("{}"), 0o600),
				)
			}

			wrapped, wrapErr := Wrap(testPID, []byte(askPayload))
			if err != nil || wrapErr != nil {
				t.Fatalf("prepare failed: %v, %v", err, wrapErr)
			}

			driver := New(home)
			events := make(chan Event, 4)

			server, serveErr := driver.ServeRequests(t.Context(), path, noFiles, func(event Event) {
				events <- event
			})
			if serveErr != nil {
				t.Fatal(serveErr)
			}

			t.Cleanup(func() { _ = server.Close() })

			ctx, cancel := context.WithTimeout(t.Context(), askWait)
			defer cancel()

			replies := make(chan []byte, 1)

			go func() { reply, _ := Ask(ctx, path, wrapped); replies <- reply }()

			var asked Event

			select {
			case asked = <-events:
			case <-ctx.Done():
				t.Fatal("the request gave no event in time")
			}

			early := false

			select {
			case <-replies:
				early = true
			case <-time.After(50 * time.Millisecond):
			}

			finishErr := test.finish(driver, asked.RequestID)
			reply := <-replies
			again := driver.Release(asked.RequestID)

			if early || finishErr != nil || string(reply) != test.wantOutput ||
				!errors.Is(again, errUnknownRequest) {
				t.Fatalf("answered early = %v, finish = %v, reply = %q, again = %v",
					early, finishErr, reply, again)
			}

			want := Event{
				Kind: EventPermission, Key: deskHostID, SessionID: "s1", Folder: testFolder,
				Name: deskTitle, ProcessID: testPID, Text: "rm -rf build",
				Step: Step{Tool: "Bash", Detail: ""}, Busy: false, PlaceholderName: "",
				RequestID: asked.RequestID, WorkFolder: testFolder, InputKey: asked.InputKey,
				Notice: Notice{Line: "", Detail: ""}, Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
			}

			if !reflect.DeepEqual(asked, want) || asked.RequestID == "" ||
				!strings.HasPrefix(asked.InputKey, "Bash:") {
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

	server, serveErr := driver.ServeRequests(t.Context(), path, noFiles, func(event Event) {
		events <- event
	})
	if serveErr != nil {
		t.Fatal(serveErr)
	}

	ctx, cancel := context.WithTimeout(t.Context(), askWait)
	defer cancel()

	replies := make(chan []byte, 1)

	go func() { reply, _ := Ask(ctx, path, wrapped); replies <- reply }()

	var asked Event

	select {
	case asked = <-events:
	case <-ctx.Done():
		t.Fatal("the request gave no event in time")
	}

	closeErr := server.Close()
	reply := <-replies
	again := driver.Release(asked.RequestID)

	if closeErr != nil || reply != nil || !errors.Is(again, errUnknownRequest) || len(events) != 0 {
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

	server, serveErr := driver.ServeRequests(t.Context(), path, noFiles, func(event Event) {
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

	go func() { reply, _ := Ask(hookCtx, path, wrapped); replies <- reply }()

	var asked Event

	select {
	case asked = <-events:
	case <-ctx.Done():
		t.Fatal("the request gave no event in time")
	}

	hookGone()

	var ended Event

	select {
	case ended = <-events:
	case <-ctx.Done():
		t.Fatal("the request gave no event in time")
	}

	answerErr := driver.Allow(asked.RequestID)

	if ended.Kind != EventRequestGone || ended.RequestID != asked.RequestID ||
		ended.Key != deskHostID || !errors.Is(answerErr, errUnknownRequest) {
		t.Fatalf("event = %+v, Allow() = %v", ended, answerErr)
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

	server, serveErr := driver.ServeRequests(t.Context(), path, noFiles, func(event Event) {
		events <- event
	})
	if serveErr != nil {
		t.Fatal(serveErr)
	}

	t.Cleanup(func() { _ = server.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), askWait)
	defer cancel()

	reply, _ := Ask(ctx, path, wrapped)

	var asked Event

	select {
	case asked = <-events:
	case <-ctx.Done():
		t.Fatal("the request gave no event in time")
	}

	var ended Event

	select {
	case ended = <-events:
	case <-ctx.Done():
		t.Fatal("the request gave no event in time")
	}

	if reply != nil || asked.Kind != EventPermission || ended.Kind != EventRequestExpired ||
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
			command: tgcSessionRun,
		},
		{
			name: "one-shot run", record: termRecord, command: oneShotRun, payload: askPayload,
			raw: "",
		},
		{
			name: "question of a session of tgc", record: termRecord, raw: "",
			command: tgcSessionRun,
			payload: `{"hook_event_name":"PermissionRequest","session_id":"s1","cwd":"/work/app",` +
				`"tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Which?",` +
				`"header":"Pick","options":[{"label":"A","description":"a"}],"multiSelect":false}]}}`,
		},
		{
			name: "plan of a session of tgc", record: termRecord, raw: "",
			command: tgcSessionRun,
			payload: `{"hook_event_name":"PermissionRequest","session_id":"s1","cwd":"/work/app",` +
				`"tool_name":"ExitPlanMode","tool_input":{"plan":"Do it"}}`,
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
		{
			name: "question with no questions", record: deskRecord, command: anyCommand, raw: "",
			payload: `{"hook_event_name":"PermissionRequest","session_id":"s1","cwd":"/work/app",` +
				`"tool_name":"AskUserQuestion","tool_input":{"questions":[]}}`,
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

			server, serveErr := driver.ServeRequests(t.Context(), path, noFiles, func(event Event) {
				events <- event
			})
			if serveErr != nil {
				t.Fatal(serveErr)
			}

			t.Cleanup(func() { _ = server.Close() })

			ctx, cancel := context.WithTimeout(t.Context(), askWait)
			defer cancel()

			started := time.Now()
			reply, _ := Ask(ctx, path, wrapped)

			if reply != nil || len(events) != 0 || time.Since(started) > time.Second {
				t.Fatalf("reply = %q, %d events after %v", reply, len(events), time.Since(started))
			}
		})
	}
}

func TestAskRequestOfAQuestionOrAPlanEndsWithTheAnswerInTheFormatOfClaudeCode(t *testing.T) {
	t.Parallel()

	const (
		planText        = "Do it"
		questionPayload = `{"hook_event_name":"PermissionRequest","session_id":"s1",` +
			`"cwd":"/work/app","tool_name":"AskUserQuestion","tool_input":{"questions":[` +
			`{"question":"Which?","header":"Pick","multiSelect":false,"options":[` +
			`{"label":"A","description":"first"},{"label":"B","description":"second"}]},` +
			`{"question":"Also?","header":"Extra","multiSelect":true,"options":[` +
			`{"label":"X","description":""},{"label":"Y","description":""}]}]}}`
		planPayload = `{"hook_event_name":"PermissionRequest","session_id":"s1",` +
			`"cwd":"/work/app","tool_name":"ExitPlanMode",` +
			`"tool_input":{"plan":"Do it","planFilePath":"/p.md"}}`
		emptyPlanPayload = `{"hook_event_name":"PermissionRequest","session_id":"s1",` +
			`"cwd":"/work/app","tool_name":"ExitPlanMode","tool_input":{}}`
		frame = `The user doesn't want to proceed with this tool use. The tool use was rejected ` +
			`(eg. if it was a file edit, the new_string was NOT written to the file). ` +
			`To tell you how to proceed, the user said:\n`
	)

	questions := []owned.Question{
		{
			Header: "Pick", Text: "Which?", Multi: false,
			Options: []owned.Option{
				{Label: "A", Description: "first"}, {Label: "B", Description: "second"},
			},
		},
		{
			Header: "Extra", Text: "Also?", Multi: true,
			Options: []owned.Option{{Label: "X", Description: ""}, {Label: "Y", Description: ""}},
		},
	}

	tests := []struct {
		name          string
		payload       string
		finish        func(driver *Driver, requestID string) error
		wantKind      EventKind
		wantText      string
		wantQuestions []owned.Question
		wantDecision  string
	}{
		{
			name: "question answered", payload: questionPayload,
			finish: func(driver *Driver, requestID string) error {
				return driver.Answer(requestID, [][]string{{"A"}, {"X", "Y"}})
			},
			wantKind: EventQuestion, wantText: "", wantQuestions: questions,
			wantDecision: `{"behavior":"allow","updatedInput":{"answers":{"Which?":"A",` +
				`"Also?":"X, Y"},"questions":[` +
				`{"question":"Which?","header":"Pick","multiSelect":false,"options":[` +
				`{"label":"A","description":"first"},{"label":"B","description":"second"}]},` +
				`{"question":"Also?","header":"Extra","multiSelect":true,"options":[` +
				`{"label":"X","description":""},{"label":"Y","description":""}]}]}}`,
		},
		{
			name: "plan approved", payload: planPayload,
			finish:   func(driver *Driver, requestID string) error { return driver.Approve(requestID) },
			wantKind: EventPlan, wantText: planText, wantQuestions: nil,
			wantDecision: `{"behavior":"allow","updatedInput":{"plan":"Do it","planFilePath":"/p.md"}}`,
		},
		{
			name: "plan with no text approved", payload: emptyPlanPayload,
			finish:   func(driver *Driver, requestID string) error { return driver.Approve(requestID) },
			wantKind: EventPlan, wantText: "", wantQuestions: nil,
			wantDecision: `{"behavior":"allow","updatedInput":{}}`,
		},
		{
			name: "plan changed", payload: planPayload,
			finish: func(driver *Driver, requestID string) error {
				return driver.Revise(requestID, "Use Go.", false)
			},
			wantKind: EventPlan, wantText: planText, wantQuestions: nil,
			wantDecision: `{"behavior":"deny","message":"` + frame + `Use Go."}`,
		},
		{
			name: "plan kept", payload: planPayload,
			finish: func(driver *Driver, requestID string) error {
				return driver.Revise(requestID, "Wait.", true)
			},
			wantKind: EventPlan, wantText: planText, wantQuestions: nil,
			wantDecision: `{"behavior":"deny","message":"` + frame + `Wait.","interrupt":true}`,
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
				err = errors.Join(
					root.MkdirAll(".claude/sessions", 0o750),
					root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600),
					root.MkdirAll(".claude/projects/-work-app", 0o750),
					root.WriteFile(".claude/projects/-work-app/s1.jsonl", []byte("{}"), 0o600),
				)
			}

			wrapped, wrapErr := Wrap(testPID, []byte(test.payload))
			if err != nil || wrapErr != nil {
				t.Fatalf("prepare failed: %v, %v", err, wrapErr)
			}

			driver := New(home)
			events := make(chan Event, 4)

			server, serveErr := driver.ServeRequests(t.Context(), path, noFiles, func(event Event) {
				events <- event
			})
			if serveErr != nil {
				t.Fatal(serveErr)
			}

			t.Cleanup(func() { _ = server.Close() })

			ctx, cancel := context.WithTimeout(t.Context(), askWait)
			defer cancel()

			replies := make(chan []byte, 1)

			go func() { reply, _ := Ask(ctx, path, wrapped); replies <- reply }()

			var asked Event

			select {
			case asked = <-events:
			case <-ctx.Done():
				t.Fatal("the request gave no event in time")
			}

			wrongKind := driver.Allow(asked.RequestID)
			finishErr := test.finish(driver, asked.RequestID)
			reply := <-replies

			var got, want map[string]any

			gotErr := json.Unmarshal(reply, &got)
			wantErr := json.Unmarshal([]byte(
				`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":`+
					test.wantDecision+`}}`), &want)

			if !errors.Is(wrongKind, errUnknownRequest) || finishErr != nil || gotErr != nil ||
				wantErr != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("wrong kind = %v, finish = %v, reply = %s, want %s",
					wrongKind, finishErr, reply, test.wantDecision)
			}

			if asked.Kind != test.wantKind || asked.Text != test.wantText ||
				!reflect.DeepEqual(asked.Questions, test.wantQuestions) || asked.Step.Tool == "" {
				t.Fatalf("event = %+v", asked)
			}
		})
	}
}
