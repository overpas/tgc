package attached

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/session/owned"
)

const (
	deskTitle  = "Desk work"
	anyCommand = "anything"
	testPID    = 4242
	testFolder = "/work/app"
	deskHostID = "local_x"
	deskRecord = `{"pid":4242,"sessionId":"s1","name":"Desk work","nameSource":"user",` +
		`"hostSessionId":"local_x"}`
	termRecord  = `{"pid":4242,"sessionId":"s1","name":"","nameSource":"derived"}`
	termCommand = "claude --resume abc"
	stopPayload = `{"hook_event_name":"Stop","session_id":"s1","cwd":"/work/app",` +
		`"last_assistant_message":"x"}`
)

func TestHandleTurnsHookPayloadsIntoEvents(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		payload  string
		wantKind EventKind
		wantText string
		wantStep Step
		wantOK   bool
	}{
		{
			name: "prompt",
			payload: `{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"/work/app",` +
				`"prompt":"fix it"}`,
			wantKind: EventPrompt, wantText: "fix it", wantStep: Step{Tool: "", Detail: ""},
			wantOK: true,
		},
		{
			name: "empty prompt",
			payload: `{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"/work/app",` +
				`"prompt":"  "}`,
			wantKind: EventPrompt, wantText: "", wantStep: Step{Tool: "", Detail: ""}, wantOK: false,
		},
		{
			name: "step with a path inside the folder",
			payload: `{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"/work/app",` +
				`"tool_name":"Read","tool_input":{"file_path":"/work/app/main.go"}}`,
			wantKind: EventStep, wantText: "", wantStep: Step{Tool: "Read", Detail: "main.go"},
			wantOK: true,
		},
		{
			name: "step with a command",
			payload: `{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"/work/app",` +
				`"tool_name":"Bash","tool_input":{"command":"go test ./..."}}`,
			wantKind: EventStep, wantText: "",
			wantStep: Step{Tool: "Bash", Detail: "go test ./..."}, wantOK: true,
		},
		{
			name: "question tool waits",
			payload: `{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"/work/app",` +
				`"tool_name":"AskUserQuestion","tool_input":{}}`,
			wantKind: EventWaiting, wantText: "", wantStep: Step{Tool: "", Detail: ""}, wantOK: true,
		},
		{
			name: "plan tool waits",
			payload: `{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"/work/app",` +
				`"tool_name":"ExitPlanMode","tool_input":{}}`,
			wantKind: EventWaiting, wantText: "", wantStep: Step{Tool: "", Detail: ""}, wantOK: true,
		},
		{
			name: "permission request waits",
			payload: `{"hook_event_name":"PermissionRequest","session_id":"s1",` +
				`"cwd":"/work/app"}`,
			wantKind: EventWaiting, wantText: "", wantStep: Step{Tool: "", Detail: ""}, wantOK: true,
		},
		{
			name: "finished tool has the input key",
			payload: `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"/work/app",` +
				`"tool_name":"Read","tool_input":{"file_path":"/work/app/main.go"}}`,
			wantKind: EventFinished, wantText: "", wantStep: Step{Tool: "", Detail: ""},
			wantOK: true,
		},
		{
			name: "finished tool with no name is dropped",
			payload: `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"/work/app",` +
				`"tool_input":{}}`,
			wantKind: EventFinished, wantText: "", wantStep: Step{Tool: "", Detail: ""},
			wantOK: false,
		},
		{
			name: "compaction is a step",
			payload: `{"hook_event_name":"PreCompact","session_id":"s1","cwd":"/work/app",` +
				`"trigger":"auto"}`,
			wantKind: EventCompaction, wantText: "",
			wantStep: Step{Tool: "Compact", Detail: "conversation"}, wantOK: true,
		},
		{
			name: "permission notification waits",
			payload: `{"hook_event_name":"Notification","session_id":"s1","cwd":"/work/app",` +
				`"notification_type":"permission_prompt"}`,
			wantKind: EventWaiting, wantText: "", wantStep: Step{Tool: "", Detail: ""}, wantOK: true,
		},
		{
			name: "idle notification is dropped",
			payload: `{"hook_event_name":"Notification","session_id":"s1","cwd":"/work/app",` +
				`"notification_type":"idle_prompt"}`,
			wantKind: EventWaiting, wantText: "", wantStep: Step{Tool: "", Detail: ""},
			wantOK: false,
		},
		{
			name: "answer",
			payload: `{"hook_event_name":"Stop","session_id":"s1","cwd":"/work/app",` +
				`"last_assistant_message":"Done."}`,
			wantKind: EventAnswer, wantText: "Done.", wantStep: Step{Tool: "", Detail: ""},
			wantOK: true,
		},
		{
			name: "end",
			payload: `{"hook_event_name":"SessionEnd","session_id":"s1","cwd":"/work/app",` +
				`"reason":"other"}`,
			wantKind: EventEnd, wantText: "", wantStep: Step{Tool: "", Detail: ""}, wantOK: true,
		},
		{
			name: "end by clear in the desktop app keeps the topic",
			payload: `{"hook_event_name":"SessionEnd","session_id":"s1","cwd":"/work/app",` +
				`"reason":"clear"}`,
			wantKind: EventEnd, wantText: "", wantStep: Step{Tool: "", Detail: ""}, wantOK: false,
		},
		{
			name:     "session start is dropped",
			payload:  `{"hook_event_name":"SessionStart","session_id":"s1","cwd":"/work/app"}`,
			wantKind: EventPrompt, wantText: "", wantStep: Step{Tool: "", Detail: ""},
			wantOK: false,
		},
		{
			name:     "payload with no session id is dropped",
			payload:  `{"hook_event_name":"Stop","cwd":"/work/app"}`,
			wantKind: EventPrompt, wantText: "", wantStep: Step{Tool: "", Detail: ""},
			wantOK: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
			}

			wrapped, wrapErr := Wrap(testPID, []byte(test.payload))
			if err != nil || wrapErr != nil {
				t.Fatalf("prepare failed: %v, %v", err, wrapErr)
			}

			got, accepted := New(home).Handle(context.Background(), wrapped)

			if accepted != test.wantOK {
				t.Fatalf("Handle() ok = %v, want %v", accepted, test.wantOK)
			}

			if accepted && (got.Kind != test.wantKind || got.Text != test.wantText ||
				got.Step != test.wantStep || got.Key != deskHostID || got.SessionID != "s1" ||
				got.Folder != testFolder || got.Name != deskTitle || got.ProcessID != testPID) {
				t.Fatalf("Handle() = %+v, want kind %d", got, test.wantKind)
			}
		})
	}
}

func TestHandleGivesAPromptOfTheAppAsANoticeAndKeepsAPromptOfContextOnlyWithoutText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		prompt     string
		wantText   string
		wantNotice Notice
	}{
		{
			name:     "context before typed text",
			prompt:   `<system-reminder>note</system-reminder>\nrename the type`,
			wantText: "rename the type", wantNotice: Notice{Line: "", Detail: ""},
		},
		{
			name:     "a message of the app",
			prompt:   `<create-pr-command>Open a PR.</create-pr-command>`,
			wantText: "",
			wantNotice: Notice{
				Line: "Create PR", Detail: "<create-pr-command>Open a PR.</create-pr-command>",
			},
		},
		{
			name:     "context only",
			prompt:   `<system-reminder>note</system-reminder>`,
			wantText: "", wantNotice: Notice{Line: "", Detail: ""},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
			}

			payload := `{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"/work/app",` +
				`"prompt":"` + test.prompt + `"}`

			wrapped, wrapErr := Wrap(testPID, []byte(payload))
			if err != nil || wrapErr != nil {
				t.Fatalf("prepare failed: %v, %v", err, wrapErr)
			}

			got, accepted := New(home).Handle(context.Background(), wrapped)

			if !accepted {
				t.Fatalf("Handle() refused the prompt %q", test.prompt)
			}

			if got.Kind != EventPrompt || got.Text != test.wantText ||
				got.Notice != test.wantNotice {
				t.Fatalf("Handle() = %+v, want text %q and notice %+v",
					got, test.wantText, test.wantNotice)
			}
		})
	}
}

func TestHandleAssemblesANoteFromDeltasUntilFinal(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	driver := New(home)
	payloads := []string{
		`{"hook_event_name":"MessageDisplay","session_id":"s1","cwd":"/work/app",` +
			`"message_id":"m1","index":0,"final":false,"delta":"I will "}`,
		`{"hook_event_name":"MessageDisplay","session_id":"s1","cwd":"/work/app",` +
			`"message_id":"m2","index":0,"final":false,"delta":"other"}`,
		`{"hook_event_name":"MessageDisplay","session_id":"s1","cwd":"/work/app",` +
			`"message_id":"m1","index":1,"final":true,"delta":"read the file."}`,
	}

	emitted := make([]bool, 0, len(payloads))

	var last Event

	for _, payload := range payloads {
		wrapped, wrapErr := Wrap(testPID, []byte(payload))
		if wrapErr != nil {
			t.Fatal(wrapErr)
		}

		event, ok := driver.Handle(context.Background(), wrapped)
		emitted = append(emitted, ok)

		if ok {
			last = event
		}
	}

	if emitted[0] || emitted[1] || !emitted[2] {
		t.Fatalf("events emitted = %v, want only the last", emitted)
	}

	if last.Kind != EventNote || last.Text != "I will read the file." {
		t.Fatalf("note = %+v, want the assembled text", last)
	}
}

func TestHandleTellsADeskSessionFromAOneShotRun(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		record  string
		command string
		wantKey string
		wantOK  bool
	}{
		{
			name: "desktop record", record: deskRecord, command: anyCommand, wantKey: deskHostID,
			wantOK: true,
		},
		{
			name: "terminal command line", record: termRecord, command: termCommand,
			wantKey: "s1", wantOK: true,
		},
		{
			name: "print flag", record: termRecord, command: "claude -p fix", wantKey: "",
			wantOK: false,
		},
		{
			name: "long print flag", record: termRecord, command: "claude --print fix",
			wantKey: "", wantOK: false,
		},
		{
			name: "session of tgc", record: termRecord,
			command: tgcSessionRun,
			wantKey: "", wantOK: false,
		},
		{
			name: "desktop-like command line with no desktop session id", record: termRecord,
			command: "claude --output-format stream-json --verbose --input-format stream-json",
			wantKey: "", wantOK: false,
		},
		{
			name: "prompt argument that holds a print flag", record: termRecord,
			command: `claude explain the -p option`, wantKey: "s1", wantOK: true,
		},
		{
			name: "prompt after a flag with a value", record: termRecord,
			command: `/Users/me/Application Support/claude --model opus explain the --print flag`,
			wantKey: "s1", wantOK: true,
		},
		{
			name: "print flag after a flag with a value", record: termRecord,
			command: `claude --model opus -p fix`, wantKey: "", wantOK: false,
		},
		{
			name: "output format with an equals sign", record: termRecord,
			command: "claude --output-format=stream-json", wantKey: "", wantOK: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/sessions/4242.json", []byte(test.record), 0o600)
			}

			wrapped, wrapErr := Wrap(testPID, []byte(stopPayload))
			if err != nil || wrapErr != nil {
				t.Fatalf("prepare failed: %v, %v", err, wrapErr)
			}

			driver := New(home)
			driver.lookup = func(context.Context, int) (owned.Process, bool) {
				return owned.Process{Parent: 0, Started: time.Time{}, CommandLine: test.command}, true
			}

			got, ok := driver.Handle(context.Background(), wrapped)

			if ok != test.wantOK || got.Key != test.wantKey {
				t.Fatalf("Handle() key = %q, %v, want %q, %v", got.Key, ok, test.wantKey, test.wantOK)
			}
		})
	}
}

func TestHandleDropsATerminalSessionWhoseCommandLineCannotBeRead(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/4242.json", []byte(termRecord), 0o600)
	}

	wrapped, wrapErr := Wrap(testPID, []byte(stopPayload))
	if err != nil || wrapErr != nil {
		t.Fatalf("prepare failed: %v, %v", err, wrapErr)
	}

	driver := New(home)
	driver.lookup = func(context.Context, int) (owned.Process, bool) {
		return owned.Process{Parent: 0, Started: time.Time{}, CommandLine: ""}, false
	}

	_, ok := driver.Handle(context.Background(), wrapped)

	if ok {
		t.Fatal("Handle() accepted a session whose command line is unknown")
	}
}

func TestHandleNamesTheSessionByTheRecord(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		record string
		want   string
	}{
		{name: "name from the owner", record: deskRecord, want: deskTitle},
		{
			name: "derived name is not used",
			record: `{"pid":4242,"sessionId":"s1","name":"Fix the bug","nameSource":"derived",` +
				`"hostSessionId":"local_x"}`,
			want: "",
		},
		{
			name:   "name with no source is used",
			record: `{"pid":4242,"sessionId":"s1","name":"Named","hostSessionId":"local_x"}`,
			want:   "Named",
		},
		{
			name:   "no name",
			record: `{"pid":4242,"sessionId":"s1","hostSessionId":"local_x"}`,
			want:   "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/sessions/4242.json", []byte(test.record), 0o600)
			}

			wrapped, wrapErr := Wrap(testPID, []byte(
				`{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"/work/app",`+
					`"prompt":"go"}`,
			))
			if err != nil || wrapErr != nil {
				t.Fatalf("prepare failed: %v, %v", err, wrapErr)
			}

			got, ok := New(home).Handle(context.Background(), wrapped)

			if !ok || got.Name != test.want {
				t.Fatalf("Handle() name = %q, %v, want %q", got.Name, ok, test.want)
			}
		})
	}
}

func TestHandleFindsTheRecordOneParentUp(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/"+strconv.Itoa(testPID)+".json", []byte(deskRecord), 0o600)
	}

	wrapped, wrapErr := Wrap(7000, []byte(stopPayload))
	if err != nil || wrapErr != nil {
		t.Fatalf("prepare failed: %v, %v", err, wrapErr)
	}

	driver := New(home)
	driver.lookup = func(_ context.Context, pid int) (owned.Process, bool) {
		if pid == 7000 {
			return owned.Process{Parent: testPID, Started: time.Time{}, CommandLine: "hook"}, true
		}

		return owned.Process{Parent: 0, Started: time.Time{}, CommandLine: ""}, false
	}

	got, ok := driver.Handle(context.Background(), wrapped)

	if !ok || got.ProcessID != testPID {
		t.Fatalf("Handle() = %+v, %v, want the process %d", got, ok, testPID)
	}
}

func TestHandleDropsAPayloadWithNoRecord(t *testing.T) {
	t.Parallel()

	driver := New(t.TempDir())
	driver.lookup = func(context.Context, int) (owned.Process, bool) {
		return owned.Process{Parent: 0, Started: time.Time{}, CommandLine: ""}, false
	}

	wrapped, wrapErr := Wrap(testPID, []byte(stopPayload))
	if wrapErr != nil {
		t.Fatal(wrapErr)
	}

	_, ok := driver.Handle(context.Background(), wrapped)

	if ok {
		t.Fatal("Handle() accepted a payload with no live-session record")
	}
}

func TestHandleDropsASessionInATemporaryFolder(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
	}

	wrapped, wrapErr := Wrap(testPID, []byte(
		`{"hook_event_name":"Stop","session_id":"s1","cwd":"`+t.TempDir()+
			`","last_assistant_message":"x"}`,
	))
	if err != nil || wrapErr != nil {
		t.Fatalf("prepare failed: %v, %v", err, wrapErr)
	}

	_, ok := New(home).Handle(context.Background(), wrapped)

	if ok {
		t.Fatal("Handle() accepted a session in a temporary folder")
	}
}

func TestHandleDropsInputThatIsNotAnEnvelope(t *testing.T) {
	t.Parallel()

	for _, input := range []string{"", "not json", `{"pid":1,"payload":"x"}`, `{"pid":1}`} {
		_, ok := New(t.TempDir()).Handle(context.Background(), []byte(input))

		if ok {
			t.Fatalf("Handle(%q) accepted the input", input)
		}
	}
}

func TestHandleReadsTheProcessTableOncePerProcess(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/4242.json", []byte(termRecord), 0o600)
	}

	wrapped, wrapErr := Wrap(testPID, []byte(stopPayload))
	if err != nil || wrapErr != nil {
		t.Fatalf("prepare failed: %v, %v", err, wrapErr)
	}

	calls := 0
	driver := New(home)
	driver.lookup = func(context.Context, int) (owned.Process, bool) {
		calls++

		return owned.Process{Parent: 0, Started: time.Time{}, CommandLine: termCommand}, true
	}

	for range 3 {
		_, ok := driver.Handle(context.Background(), wrapped)
		if !ok {
			t.Fatal("Handle() dropped an event of a desk session")
		}
	}

	if calls != 1 {
		t.Fatalf("the process table was read %d times, want 1", calls)
	}
}

func TestAliveNeedsALiveRecordThatNamesTheSession(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	livePID := os.Getpid()
	parentPID := os.Getppid()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(
			".claude/sessions/"+strconv.Itoa(parentPID)+".json",
			[]byte(`{"pid":1,"sessionId":"s3"}`), 0o600,
		)
	}

	if err == nil {
		err = root.WriteFile(
			".claude/sessions/"+strconv.Itoa(livePID)+".json",
			[]byte(`{"pid":1,"sessionId":"s1","hostSessionId":"local_x"}`), 0o600,
		)
	}

	if err != nil {
		t.Fatalf("prepare failed: %v", err)
	}

	driver := New(home)

	tests := []struct {
		name string
		pid  int
		key  string
		want bool
	}{
		{name: "session id of a record with a desktop id", pid: livePID, key: "s1", want: false},
		{name: "session id of a record without a desktop id", pid: parentPID, key: "s3", want: true},
		{name: "desktop session id", pid: livePID, key: deskHostID, want: true},
		{name: "another session", pid: livePID, key: "s2", want: false},
		{name: "no record for the process", pid: livePID + 1, key: "s1", want: false},
	}

	for _, test := range tests {
		got := driver.Alive(t.Context(), test.pid, test.key)
		if got != test.want {
			t.Fatalf("%s: Alive() = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestAliveDropsARecordWhoseProcessIdBelongsToAnotherProcess(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	livePID := os.Getpid()
	record := `{"pid":1,"sessionId":"s1","hostSessionId":"local_x",` +
		`"procStart":"Tue Dec  8 14:23:01 2026"}`

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/"+strconv.Itoa(livePID)+".json", []byte(record), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	sameStart := time.Date(2026, 12, 8, 14, 23, 1, 0, time.UTC)
	otherStart := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)

	var none time.Time

	tests := []struct {
		name    string
		started time.Time
		want    bool
	}{
		{name: "same start in another spacing", started: sameStart, want: true},
		{name: "another start", started: otherStart, want: false},
		{name: "start that ps cannot give", started: none, want: true},
	}

	for _, test := range tests {
		driver := New(home)
		driver.lookup = func(context.Context, int) (owned.Process, bool) {
			return owned.Process{Parent: 0, Started: test.started, CommandLine: anyCommand}, true
		}

		got := driver.Alive(t.Context(), livePID, deskHostID)
		if got != test.want {
			t.Fatalf("%s: Alive() = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestSessionRunningNeedsARunningRecordWithThatSessionId(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	livePID := os.Getpid()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(
			".claude/sessions/"+strconv.Itoa(livePID)+".json",
			[]byte(`{"pid":1,"sessionId":"s1","hostSessionId":"local_x"}`), 0o600,
		)
	}

	if err != nil {
		t.Fatal(err)
	}

	driver := New(home)

	tests := []struct {
		name      string
		sessionID string
		want      bool
	}{
		{name: "session of the running record", sessionID: "s1", want: true},
		{name: "another session", sessionID: "s2", want: false},
		{name: "no session id", sessionID: "", want: false},
	}

	for _, test := range tests {
		got := driver.sessionRunning(t.Context(), test.sessionID)
		if got != test.want {
			t.Fatalf("%s: sessionRunning() = %v, want %v", test.name, got, test.want)
		}
	}

	err = root.Remove(".claude/sessions/" + strconv.Itoa(livePID) + ".json")
	if err != nil {
		t.Fatal(err)
	}

	if driver.sessionRunning(t.Context(), "s1") {
		t.Fatal("sessionRunning() = true after the record is gone, want false")
	}
}

func TestSessionsListsARecordWithTheProcessStartThatClaudeCodeWrites(t *testing.T) {
	t.Setenv("TZ", "Asia/Tokyo")

	livePID := os.Getpid()

	process, seen := owned.ProcessOf(t.Context(), livePID)
	if !seen {
		t.Fatal("cannot read the test process")
	}

	started := process.Started
	if started.IsZero() || started.Location() != time.UTC || started.After(time.Now()) ||
		time.Since(started) > time.Hour {
		t.Fatalf("start %v is not a UTC time of the last hour", started)
	}

	home := t.TempDir()
	record := fmt.Sprintf(
		`{"pid":%d,"sessionId":"s1","name":"Desk work","nameSource":"user","hostSessionId":"local_x",`+
			`"cwd":%q,"kind":"interactive","status":"idle","procStart":%q}`,
		livePID, testFolder, started.Format("Mon Jan _2 15:04:05 2006"),
	)

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/"+strconv.Itoa(livePID)+".json", []byte(record), 0o600)
	}

	if err == nil {
		err = root.MkdirAll(".claude/projects/-work-app", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/projects/-work-app/s1.jsonl", []byte("{}"), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	got := New(home).Sessions(t.Context())
	if len(got) != 1 || got[0].Key != deskHostID {
		t.Fatalf("Sessions() = %+v, want the session of the test process", got)
	}
}

func TestDiscardableIsOnlyAStreamedPieceOfAMessage(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		payload string
		want    bool
	}{
		"piece": {`{"hook_event_name":"MessageDisplay","final":false}`, true},
		"final": {`{"hook_event_name":"MessageDisplay","final":true}`, false},
		"stop":  {`{"hook_event_name":"Stop"}`, false},
		"end":   {`{"hook_event_name":"SessionEnd"}`, false},
	}

	for name, test := range cases {
		wrapped, err := Wrap(1, []byte(test.payload))
		if err != nil {
			t.Fatal(err)
		}

		if got := Discardable(wrapped); got != test.want {
			t.Errorf("%s: Discardable() = %v, want %v", name, got, test.want)
		}
	}

	if Discardable([]byte("not json")) {
		t.Error("Discardable() of invalid data = true, want false")
	}
}

func TestSessionsListsLiveDeskSessionsThatHaveAConversation(t *testing.T) {
	t.Parallel()

	livePID := os.Getpid()
	project := testFolder
	desktop := fmt.Sprintf(
		`{"pid":%d,"sessionId":"s1","name":"Desk work","nameSource":"user","hostSessionId":"local_x",`+
			`"cwd":%q,"kind":"interactive","status":"busy"}`, livePID, project,
	)
	derived := fmt.Sprintf(
		`{"pid":%d,"sessionId":"s1","name":"made-up-1","nameSource":"derived",`+
			`"hostSessionId":"local_x","cwd":%q,"kind":"interactive","status":"idle"}`,
		livePID, project,
	)
	worker := strings.Replace(desktop, `"interactive"`, `"daemon-worker"`, 1)
	terminal := fmt.Sprintf(
		`{"pid":%d,"sessionId":"s1","name":"Term work","nameSource":"user",`+
			`"cwd":%q,"kind":"interactive","status":"idle"}`, livePID, project,
	)
	goneRecord := strings.Replace(desktop, strconv.Itoa(livePID), "2147483646", 1)
	started := strings.Replace(
		desktop, `"kind"`, `"procStart":"Tue Dec  8 14:23:01 2026","kind"`, 1,
	)

	sameStart := time.Date(2026, 12, 8, 14, 23, 1, 0, time.UTC)
	otherStart := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)

	var none time.Time

	tests := []struct {
		name            string
		fileName        string
		record          string
		conversation    bool
		command         string
		started         time.Time
		wantListed      bool
		wantTitle       string
		wantPlaceholder string
		wantBusy        bool
		wantKey         string
	}{
		{
			name: "desktop record with a conversation", fileName: strconv.Itoa(livePID) + ".json",
			record: desktop, conversation: true, command: anyCommand, started: none, wantListed: true,
			wantKey:   deskHostID,
			wantTitle: deskTitle, wantPlaceholder: "", wantBusy: true,
		},
		{
			name: "derived name gives an empty title", fileName: strconv.Itoa(livePID) + ".json",
			record: derived, conversation: true, command: anyCommand, started: none, wantListed: true,
			wantKey:   deskHostID,
			wantTitle: "", wantPlaceholder: "made-up-1", wantBusy: false,
		},
		{
			name: "no conversation file", fileName: strconv.Itoa(livePID) + ".json",
			record: desktop, conversation: false, command: anyCommand, started: none, wantListed: false,
			wantTitle: "", wantPlaceholder: "", wantBusy: false, wantKey: "",
		},
		{
			name: "other kind", fileName: strconv.Itoa(livePID) + ".json", record: worker,
			conversation: true, command: anyCommand, started: none, wantListed: false, wantTitle: "",
			wantPlaceholder: "", wantBusy: false, wantKey: "",
		},
		{
			name: "process gone", fileName: "2147483646.json", record: goneRecord,
			conversation: true, command: anyCommand, started: none, wantListed: false, wantTitle: "",
			wantPlaceholder: "", wantBusy: false, wantKey: "",
		},
		{
			name: "pid now belongs to another process", fileName: strconv.Itoa(livePID) + ".json",
			record: started, conversation: true, command: anyCommand, started: otherStart,
			wantListed: false, wantTitle: "", wantPlaceholder: "", wantBusy: false, wantKey: "",
		},
		{
			name: "process start in another spacing", fileName: strconv.Itoa(livePID) + ".json",
			record: started, conversation: true, command: anyCommand, started: sameStart,
			wantListed: true, wantKey: deskHostID, wantTitle: deskTitle, wantPlaceholder: "", wantBusy: true,
		},
		{
			name: "process start that ps cannot give", fileName: strconv.Itoa(livePID) + ".json",
			record: started, conversation: true, command: anyCommand, started: none,
			wantListed: true, wantKey: deskHostID, wantTitle: deskTitle, wantPlaceholder: "", wantBusy: true,
		},
		{
			name: "invalid json", fileName: strconv.Itoa(livePID) + ".json", record: "{",
			conversation: true, command: anyCommand, started: none, wantListed: false, wantTitle: "",
			wantPlaceholder: "", wantBusy: false, wantKey: "",
		},
		{
			name: "terminal one-shot run", fileName: strconv.Itoa(livePID) + ".json",
			record: terminal, conversation: true, command: "claude -p fix", started: none, wantListed: false,
			wantTitle: "", wantPlaceholder: "", wantBusy: false, wantKey: "",
		},
		{
			name: "terminal session", fileName: strconv.Itoa(livePID) + ".json",
			record: terminal, conversation: true, command: termCommand, started: none, wantListed: true,
			wantKey:   "s1",
			wantTitle: "Term work", wantPlaceholder: "", wantBusy: false,
		},
		{
			name: "file name is not a pid", fileName: "notes.json", record: desktop,
			conversation: true, command: anyCommand, started: none, wantListed: false, wantTitle: "",
			wantPlaceholder: "", wantBusy: false, wantKey: "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/sessions/"+test.fileName, []byte(test.record), 0o600)
			}

			folder := ".claude/projects/-work-app"

			if err == nil && test.conversation {
				err = root.MkdirAll(folder, 0o750)
			}

			if err == nil && test.conversation {
				err = root.WriteFile(folder+"/s1.jsonl", []byte("{}"), 0o600)
			}

			if err != nil {
				t.Fatal(err)
			}

			driver := New(home)
			driver.lookup = func(context.Context, int) (owned.Process, bool) {
				return owned.Process{Parent: 0, Started: test.started, CommandLine: test.command}, true
			}

			got := driver.Sessions(context.Background())

			if !test.wantListed {
				if len(got) != 0 {
					t.Fatalf("Sessions() = %+v, want none", got)
				}

				return
			}

			if len(got) != 1 || got[0].Kind != EventListed || got[0].Key != test.wantKey ||
				got[0].SessionID != "s1" || got[0].Folder != project || got[0].ProcessID != livePID ||
				got[0].Name != test.wantTitle || got[0].PlaceholderName != test.wantPlaceholder ||
				got[0].Busy != test.wantBusy {
				t.Fatalf("Sessions() = %+v, want one listed session", got)
			}
		})
	}
}

func TestSessionsFindsTheConversationFolderThatClaudeCodeNames(t *testing.T) {
	t.Parallel()

	long := "/work/" + strings.Repeat("a", 250)

	tests := []struct {
		name       string
		cwd        string
		folder     string
		wantListed bool
	}{
		{
			name: "dot underscore and space", cwd: "/work/my.app_v2 x",
			folder: "-work-my-app-v2-x", wantListed: true,
		},
		{name: "non-ASCII letter", cwd: "/work/café", folder: "-work-caf-", wantListed: true},
		{name: "letter beyond the basic plane", cwd: "/work/a😀", folder: "-work-a--", wantListed: true},
		{name: "wrong folder name", cwd: "/work/my.app", folder: "-work-my.app", wantListed: false},
		{
			name: "long path with a hash suffix", cwd: long,
			folder: "-work-" + strings.Repeat("a", 194) + "-1x2y3z", wantListed: true,
		},
		{
			name: "long path with another prefix", cwd: long,
			folder: "-work-" + strings.Repeat("a", 193) + "b-1x2y3z", wantListed: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			record := fmt.Sprintf(
				`{"pid":%d,"sessionId":"s1","name":"Desk work","nameSource":"user",`+
					`"hostSessionId":"local_x","cwd":%q,"kind":"interactive","status":"idle"}`,
				os.Getpid(), test.cwd,
			)

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.WriteFile(
					".claude/sessions/"+strconv.Itoa(os.Getpid())+".json", []byte(record), 0o600,
				)
			}

			if err == nil {
				err = root.MkdirAll(".claude/projects/"+test.folder, 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/projects/"+test.folder+"/s1.jsonl", []byte("{}"), 0o600)
			}

			if err != nil {
				t.Fatal(err)
			}

			got := New(home).Sessions(context.Background())

			if (len(got) == 1) != test.wantListed {
				t.Fatalf("Sessions() = %+v, want listed = %v", got, test.wantListed)
			}
		})
	}
}

func TestSessionsSkipsASessionInATemporaryFolder(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	cwd := t.TempDir()
	record := fmt.Sprintf(
		`{"pid":%d,"sessionId":"s1","name":"Desk work","nameSource":"user",`+
			`"hostSessionId":"local_x","cwd":%q,"kind":"interactive","status":"idle"}`,
		os.Getpid(), cwd,
	)

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(
			".claude/sessions/"+strconv.Itoa(os.Getpid())+".json", []byte(record), 0o600,
		)
	}

	folder := ".claude/projects/" + regexp.MustCompile("[^a-zA-Z0-9]").ReplaceAllString(cwd, "-")

	if err == nil {
		err = root.MkdirAll(folder, 0o750)
	}

	if err == nil {
		err = root.WriteFile(folder+"/s1.jsonl", []byte("{}"), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	got := New(home).Sessions(context.Background())

	if len(got) != 0 {
		t.Fatalf("Sessions() = %+v, want none for a temporary folder", got)
	}
}

func TestSessionsReadsTheProcessTableOnceForEachRecord(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	pids := []int{os.Getpid(), os.Getppid(), 1}

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.MkdirAll(".claude/projects/-work-app", 0o750)
	}

	for index, pid := range pids {
		sessionID := "s" + strconv.Itoa(index)
		record := fmt.Sprintf(
			`{"pid":%d,"sessionId":%q,"name":"Term work","nameSource":"user","cwd":%q,`+
				`"kind":"interactive","status":"idle","procStart":"Tue Dec  8 14:23:01 2026"}`,
			pid, sessionID, testFolder,
		)

		if err == nil {
			err = root.WriteFile(".claude/sessions/"+strconv.Itoa(pid)+".json", []byte(record), 0o600)
		}

		if err == nil {
			err = root.WriteFile(".claude/projects/-work-app/"+sessionID+".jsonl", []byte("{}"), 0o600)
		}
	}

	if err != nil {
		t.Fatal(err)
	}

	var lookups atomic.Int32

	driver := New(home)
	driver.lookup = func(context.Context, int) (owned.Process, bool) {
		lookups.Add(1)

		return owned.Process{
			Parent: 0, Started: time.Date(2026, 12, 8, 14, 23, 1, 0, time.UTC), CommandLine: termCommand,
		}, true
	}

	got := driver.Sessions(t.Context())

	if len(got) != len(pids) || int(lookups.Load()) != len(pids) {
		t.Fatalf("Sessions() = %d sessions, %d lookups, want %d", len(got), lookups.Load(), len(pids))
	}
}

func TestHandleGivesFinishedToolsWithEqualDetailAndDifferentInputDifferentKeys(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	driver := New(home)
	keys := make([]string, 0, 3)

	for _, input := range []string{`{"query":"a"}`, `{"query":"b"}`, `{"query":"a"}`} {
		payload := `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"/work/app",` +
			`"tool_name":"WebSearch","tool_input":` + input + `}`

		wrapped, wrapErr := Wrap(testPID, []byte(payload))
		if wrapErr != nil {
			t.Fatal(wrapErr)
		}

		got, accepted := driver.Handle(context.Background(), wrapped)
		if !accepted || got.Step != (Step{Tool: "", Detail: ""}) {
			t.Fatalf("Handle() = %+v, %v", got, accepted)
		}

		keys = append(keys, got.InputKey)
	}

	if keys[0] == "" || keys[0] == keys[1] || keys[0] != keys[2] {
		t.Fatalf("keys = %q", keys)
	}
}

func TestHandleGivesTheWorkFolderOnlyWhenItHoldsTheConversation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cwd  string
		want string
	}{
		{name: "folder of the conversation", cwd: "/work/app", want: "/work/app"},
		{name: "subfolder of the conversation", cwd: "/work/app/internal/x", want: ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
			}

			if err == nil {
				err = root.MkdirAll(".claude/projects/-work-app", 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/projects/-work-app/s1.jsonl", []byte("{}"), 0o600)
			}

			wrapped, wrapErr := Wrap(testPID, []byte(
				`{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"`+test.cwd+`",`+
					`"prompt":"go"}`,
			))
			if err != nil || wrapErr != nil {
				t.Fatalf("prepare failed: %v, %v", err, wrapErr)
			}

			got, ok := New(home).Handle(context.Background(), wrapped)

			if !ok || got.WorkFolder != test.want {
				t.Fatalf("Handle() work folder = %q, %v, want %q", got.WorkFolder, ok, test.want)
			}
		})
	}
}

func TestHandleGivesTheDialogResultOfAQuestionAndTheModeAfterAPlan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		payload    string
		wantDialog *DialogResult
	}{
		{
			name: "question with answers",
			payload: `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"/work/app",` +
				`"tool_name":"AskUserQuestion","tool_input":{"questions":[],` +
				`"answers":{"Which?":"A","Also?":"X, Y"}},"tool_response":{}}`,
			wantDialog: &DialogResult{
				Kind: DialogQuestion, Answers: map[string]string{"Which?": "A", "Also?": "X, Y"},
				ModeLabel: "",
			},
		},
		{
			name: "question with no answers",
			payload: `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"/work/app",` +
				`"tool_name":"AskUserQuestion","tool_input":{"questions":[]}}`,
			wantDialog: nil,
		},
		{
			name: "plan after an approval",
			payload: `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"/work/app",` +
				`"permission_mode":"acceptEdits","tool_name":"ExitPlanMode","tool_input":{},` +
				`"tool_response":{"plan":"Do it","isAgent":false,"filePath":"/p.md"}}`,
			wantDialog: &DialogResult{Kind: DialogPlan, Answers: nil, ModeLabel: "Accept edits"},
		},
		{
			name: "other tool",
			payload: `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"/work/app",` +
				`"permission_mode":"default","tool_name":"Read","tool_input":{}}`,
			wantDialog: nil,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
			}

			wrapped, wrapErr := Wrap(testPID, []byte(test.payload))
			if err != nil || wrapErr != nil {
				t.Fatalf("prepare failed: %v, %v", err, wrapErr)
			}

			got, accepted := New(home).Handle(context.Background(), wrapped)

			if !accepted || got.Kind != EventFinished || got.InputKey == "" ||
				!reflect.DeepEqual(got.Dialog, test.wantDialog) {
				t.Fatalf("Handle() = %+v, %v, want finished %+v", got, accepted, test.wantDialog)
			}
		})
	}
}

func TestHandleKeepsTheStatusOfTheHookPayloadsOfADeskSession(t *testing.T) {
	t.Parallel()

	const (
		opusStop = `{"hook_event_name":"Stop","session_id":"s1","cwd":"/work/app",` +
			`"model":"claude-opus-5-6","effort":{"level":"high"},"permission_mode":"auto"}`
		opusStatus = "Opus 5.6"
		highLevel  = "high"
		autoLabel  = "Auto"
	)

	tests := []struct {
		name     string
		payloads []string
		want     owned.SettingLabels
	}{
		{
			name:     "a stop gives the model, the effort and the mode",
			payloads: []string{opusStop},
			want:     owned.SettingLabels{Model: opusStatus, Effort: highLevel, Mode: autoLabel},
		},
		{
			name: "a model with no effort removes the effort",
			payloads: []string{
				opusStop,
				`{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"/work/app",` +
					`"tool_name":"Bash","model":"claude-haiku-4-5-20251001"}`,
			},
			want: owned.SettingLabels{Model: "Haiku 4.5", Effort: "", Mode: autoLabel},
		},
		{
			name: "a prompt changes the mode only",
			payloads: []string{
				opusStop,
				`{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"/work/app",` +
					`"prompt":"go","permission_mode":"acceptEdits"}`,
			},
			want: owned.SettingLabels{Model: opusStatus, Effort: highLevel, Mode: "Accept edits"},
		},
		{
			name: "an event of a subagent changes nothing",
			payloads: []string{
				opusStop,
				`{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"/work/app",` +
					`"tool_name":"Bash","agent_id":"a1","model":"claude-haiku-4-5",` +
					`"permission_mode":"plan"}`,
			},
			want: owned.SettingLabels{Model: opusStatus, Effort: highLevel, Mode: autoLabel},
		},
		{
			name: "an event with no values changes nothing",
			payloads: []string{
				opusStop,
				`{"hook_event_name":"PreCompact","session_id":"s1","cwd":"/work/app"}`,
			},
			want: owned.SettingLabels{Model: opusStatus, Effort: highLevel, Mode: autoLabel},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
			}

			if err != nil {
				t.Fatal(err)
			}

			driver := New(home)

			var last Event

			for _, payload := range test.payloads {
				wrapped, wrapErr := Wrap(testPID, []byte(payload))
				if wrapErr != nil {
					t.Fatal(wrapErr)
				}

				event, ok := driver.Handle(context.Background(), wrapped)
				if !ok {
					t.Fatalf("Handle(%s) gave no event", payload)
				}

				last = event
			}

			if last.SettingLabels != test.want {
				t.Fatalf("status = %+v, want %+v", last.SettingLabels, test.want)
			}
		})
	}
}

const (
	planRecord = `{"type":"permission-mode","permissionMode":"plan"}`
	sonnetName = "Sonnet 5.5"
	lowLevel   = "low"
)

func TestSessionsStartsTheStatusFromTheEndOfTheConversationFile(t *testing.T) {
	t.Parallel()

	const answer = `{"type":"assistant","effort":"low","message":{"model":"claude-sonnet-5-5"}}`

	tests := []struct {
		name  string
		lines []string
		want  owned.SettingLabels
	}{
		{
			name: "the last answer and the last mode",
			lines: []string{
				`{"type":"assistant","effort":"high","message":{"model":"claude-opus-5-6"}}`,
				planRecord,
				answer,
				`{"type":"user","permissionMode":"auto","message":{"content":"go"}}`,
			},
			want: owned.SettingLabels{Model: sonnetName, Effort: lowLevel, Mode: "Auto"},
		},
		{
			name: "no answer of a subagent and no made up answer",
			lines: []string{
				answer,
				`{"type":"assistant","isSidechain":true,"effort":"max",` +
					`"message":{"model":"claude-opus-5-6"}}`,
				`{"type":"assistant","message":{"model":"<synthetic>"}}`,
				planRecord,
			},
			want: owned.SettingLabels{Model: sonnetName, Effort: lowLevel, Mode: "Plan"},
		},
		{
			name: "only the end of a long file",
			lines: []string{
				planRecord,
				`{"type":"user","message":{"content":"` + strings.Repeat("x", 600*1024) + `"}}`,
				answer,
			},
			want: owned.SettingLabels{Model: sonnetName, Effort: lowLevel, Mode: ""},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			pid := os.Getpid()
			record := fmt.Sprintf(
				`{"pid":%d,"sessionId":"s1","hostSessionId":"local_x","cwd":"/work/app",`+
					`"kind":"interactive"}`, pid,
			)

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.MkdirAll(".claude/projects/-work-app", 0o750)
			}

			if err == nil {
				err = root.WriteFile(
					".claude/sessions/"+strconv.Itoa(pid)+".json", []byte(record), 0o600,
				)
			}

			if err == nil {
				err = root.WriteFile(
					".claude/projects/-work-app/s1.jsonl",
					[]byte(strings.Join(test.lines, "\n")+"\n"), 0o600,
				)
			}

			if err != nil {
				t.Fatal(err)
			}

			got := New(home).Sessions(t.Context())

			if len(got) != 1 || got[0].SettingLabels != test.want {
				t.Fatalf("Sessions() = %+v, want status %+v", got, test.want)
			}
		})
	}
}

func TestSessionsDoesNotBringBackAValueOfTheFileOverAValueOfAHook(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	pid := os.Getpid()
	record := fmt.Sprintf(
		`{"pid":%d,"sessionId":"s1","hostSessionId":"local_x","cwd":"/work/app",`+
			`"kind":"interactive"}`, pid,
	)

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.MkdirAll(".claude/projects/-work-app", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/"+strconv.Itoa(pid)+".json", []byte(record), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	wrapped, err := Wrap(pid, []byte(`{"hook_event_name":"UserPromptSubmit","session_id":"s1",`+
		`"cwd":"/work/app","prompt":"go","permission_mode":"plan"}`))
	if err != nil {
		t.Fatal(err)
	}

	driver := New(home)

	_, accepted := driver.Handle(t.Context(), wrapped)
	if !accepted {
		t.Fatal("Handle() gave no event")
	}

	err = root.WriteFile(".claude/projects/-work-app/s1.jsonl", []byte(
		`{"type":"assistant","effort":"low","message":{"model":"claude-sonnet-5-5"}}`+"\n"+
			`{"type":"permission-mode","permissionMode":"auto"}`+"\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	first := driver.Sessions(t.Context())
	second := driver.Sessions(t.Context())

	want := owned.SettingLabels{Model: sonnetName, Effort: lowLevel, Mode: "Plan"}

	if len(first) != 1 || len(second) != 1 ||
		first[0].SettingLabels != want || second[0].SettingLabels != want {
		t.Fatalf("Sessions() = %+v, then %+v, want status %+v", first, second, want)
	}
}

func TestTheStatusOfASessionIsDroppedWhenItEndsOrLeavesTheList(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		leave func(t *testing.T, driver *Driver, root *os.Root, end []byte)
	}{
		{
			name: "the session ends",
			leave: func(_ *testing.T, driver *Driver, _ *os.Root, end []byte) {
				driver.Handle(context.Background(), end)
			},
		},
		{
			name: "the record is gone at a list",
			leave: func(t *testing.T, driver *Driver, root *os.Root, _ []byte) {
				t.Helper()

				err := root.Rename(".claude/sessions/4242.json", "kept.json")
				if err != nil {
					t.Fatal(err)
				}

				driver.Sessions(context.Background())

				err = root.Rename("kept.json", ".claude/sessions/4242.json")
				if err != nil {
					t.Fatal(err)
				}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()

			root, err := os.OpenRoot(home)
			if err == nil {
				err = root.MkdirAll(".claude/sessions", 0o750)
			}

			if err == nil {
				err = root.WriteFile(".claude/sessions/4242.json", []byte(deskRecord), 0o600)
			}

			if err != nil {
				t.Fatal(err)
			}

			mode, err := Wrap(testPID, []byte(`{"hook_event_name":"UserPromptSubmit",`+
				`"session_id":"s1","cwd":"/work/app","prompt":"go","permission_mode":"plan"}`))
			if err != nil {
				t.Fatal(err)
			}

			end, err := Wrap(testPID, []byte(
				`{"hook_event_name":"SessionEnd","session_id":"s1","cwd":"/work/app"}`))
			if err != nil {
				t.Fatal(err)
			}

			driver := New(home)
			driver.Handle(context.Background(), mode)

			test.leave(t, driver, root, end)

			stop, err := Wrap(testPID, []byte(stopPayload))
			if err != nil {
				t.Fatal(err)
			}

			event, ok := driver.Handle(context.Background(), stop)
			if !ok || event.SettingLabels != (owned.SettingLabels{Model: "", Effort: "", Mode: ""}) {
				t.Fatalf("event = %+v, want no status", event)
			}
		})
	}
}

func TestModelNameShowsTheFamilyAndTheVersionOfAnID(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"claude-opus-5-6":            "Opus 5.6",
		"claude-haiku-4-5-20251001":  "Haiku 4.5",
		"claude-sonnet-5-6[1m]":      "Sonnet 5.6",
		"claude-opus-4-20250514":     "Opus 4",
		"claude-3-5-sonnet-20241022": "claude-3-5-sonnet-20241022",
		"gateway/other":              "gateway/other",
	}

	for id, want := range tests {
		got := modelName(id)

		if got != want {
			t.Errorf("modelName(%q) = %q, want %q", id, got, want)
		}
	}
}
