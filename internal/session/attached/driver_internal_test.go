package attached

import (
	"context"
	"os"
	"strconv"
	"testing"

	"github.com/overpas/tgc/internal/session/owned"
)

const (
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
				got.Folder != testFolder || got.Name != "Desk work" || got.ProcessID != testPID) {
				t.Fatalf("Handle() = %+v, want kind %d", got, test.wantKind)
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
			name: "desktop record", record: deskRecord, command: "anything", wantKey: deskHostID,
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
			command: "claude -p --input-format stream-json --output-format stream-json --verbose",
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
				return owned.Process{Parent: 0, CommandLine: test.command}, true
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
		return owned.Process{Parent: 0, CommandLine: ""}, false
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
		{name: "name from the owner", record: deskRecord, want: "Desk work"},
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
			return owned.Process{Parent: testPID, CommandLine: "hook"}, true
		}

		return owned.Process{Parent: 0, CommandLine: ""}, false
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
		return owned.Process{Parent: 0, CommandLine: ""}, false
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

		return owned.Process{Parent: 0, CommandLine: termCommand}, true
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
		got := driver.Alive(test.pid, test.key)
		if got != test.want {
			t.Fatalf("%s: Alive() = %v, want %v", test.name, got, test.want)
		}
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
