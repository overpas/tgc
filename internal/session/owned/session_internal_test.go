package owned

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/overpas/tgc/internal/wire"
)

const recordPath = "../../../docs/investigations/references/owned-session-record.jsonl"

func TestSessionSendsInitializeFirstThenUserMessage(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	lines := make(chan string, 8)

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			lines <- scanner.Text()
		}

		close(lines)

		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	err = session.Send("Read go.mod")
	if err != nil {
		t.Fatal(err)
	}

	first := <-lines
	second := <-lines

	session.Stop()

	if !strings.Contains(first, `"subtype":"initialize"`) {
		t.Fatalf("first line = %s, want the initialize request", first)
	}

	if second != `{"message":{"content":"Read go.mod","role":"user"},"type":"user"}` {
		t.Fatalf("second line = %s", second)
	}
}

func TestSessionReportsResultAndErrorOfTurns(t *testing.T) {
	t.Parallel()

	record, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatal(err)
	}

	var success, failure, wantText string

	for line := range strings.SplitSeq(string(record), "\n") {
		node, parseErr := wire.Parse([]byte(line))
		if parseErr != nil || node.Path("msg", "type").Text() != "result" {
			continue
		}

		raw, marshalErr := json.Marshal(node.Key("msg").Raw())
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}

		if node.Path("msg", "is_error").Bool() {
			failure = string(raw)
		} else if success == "" {
			success, wantText = string(raw), node.Path("msg", "result").Text()
		}
	}

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		_, _ = io.Copy(io.Discard, stdinReader)
		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _ = io.WriteString(stdoutWriter, success+"\n")
	_, _ = io.WriteString(stdoutWriter, failure+"\n")

	good := <-session.Events()
	bad := <-session.Events()

	session.Stop()

	if good.Kind != EventResult || good.Failed || good.Text != wantText || wantText == "" {
		t.Fatalf("success event = %+v, want text %q", good, wantText)
	}

	if bad.Kind != EventResult || !bad.Failed ||
		!strings.Contains(bad.Text, "error_during_execution") {
		t.Fatalf("error event = %+v", bad)
	}
}

func TestSessionAnswersPermissionRequests(t *testing.T) {
	t.Parallel()

	record, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatal(err)
	}

	var request string

	var wantInput any

	var requestID string

	for line := range strings.SplitSeq(string(record), "\n") {
		node, parseErr := wire.Parse([]byte(line))
		if parseErr != nil || node.Key("dir").Text() != "out" ||
			node.Path("msg", "request", "subtype").Text() != "can_use_tool" {
			continue
		}

		raw, marshalErr := json.Marshal(node.Key("msg").Raw())
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}

		request, wantInput = string(raw), node.Path("msg", "request", "input").Raw()
		requestID = node.Path("msg", "request_id").Text()
	}

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	lines := make(chan string, 8)

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			lines <- scanner.Text()
		}

		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	<-lines

	_, _ = io.WriteString(stdoutWriter, request+"\n")
	event := <-session.Events()

	err = session.Allow(event.Request.ID)
	if err != nil {
		t.Fatal(err)
	}

	allowed, _ := wire.Parse([]byte(<-lines))

	_, _ = io.WriteString(stdoutWriter, request+"\n")

	<-session.Events()

	err = session.Refuse(requestID, "The owner refused this.")
	if err != nil {
		t.Fatal(err)
	}

	refused, _ := wire.Parse([]byte(<-lines))

	session.Stop()

	if event.Kind != EventPermission || event.Request.Tool != "Bash" ||
		event.Request.ID != requestID ||
		event.Request.Summary != "touch /tmp/test/should-not-exist.txt" {
		t.Fatalf("event = %+v", event)
	}

	body := allowed.Path("response", "response")
	if allowed.Path("response", "request_id").Text() != requestID ||
		body.Key("behavior").Text() != "allow" ||
		!reflect.DeepEqual(body.Key("updatedInput").Raw(), wantInput) {
		t.Fatalf("allow line = %v", allowed.Raw())
	}

	body = refused.Path("response", "response")
	if body.Key("behavior").Text() != "deny" ||
		body.Key("message").Text() != "The owner refused this." {
		t.Fatalf("refuse line = %v", refused.Raw())
	}
}

func TestSessionRejectsAnswerToUnknownRequest(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		_, _ = io.Copy(io.Discard, stdinReader)
		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	answerErr := session.Allow("no-such-id")

	session.Stop()

	if !errors.Is(answerErr, errUnknownRequest) {
		t.Fatalf("Allow() error = %v, want errUnknownRequest", answerErr)
	}
}

func TestSessionIgnoresUnknownLines(t *testing.T) {
	t.Parallel()

	record, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatal(err)
	}

	var limit, result string

	for line := range strings.SplitSeq(string(record), "\n") {
		node, _ := wire.Parse([]byte(line))

		raw, marshalErr := json.Marshal(node.Key("msg").Raw())
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}

		switch {
		case node.Path("msg", "type").Text() == "rate_limit_event" && limit == "":
			limit = string(raw)
		case node.Path("msg", "type").Text() == "result" && result == "":
			result = string(raw)
		}
	}

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		_, _ = io.Copy(io.Discard, stdinReader)
		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _ = io.WriteString(stdoutWriter, limit+"\n")
	_, _ = io.WriteString(stdoutWriter, `{"type":"something_new","x":1}`+"\n")
	_, _ = io.WriteString(stdoutWriter, "not json at all\n")
	_, _ = io.WriteString(stdoutWriter, result+"\n")

	event := <-session.Events()

	session.Stop()

	if limit == "" || event.Kind != EventResult {
		t.Fatalf("first event = %+v, want the result after the ignored lines", event)
	}
}

func TestSessionStopClosesInputAndKeepsEndedProcess(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		_, _ = io.Copy(io.Discard, stdinReader)
		_ = stdoutWriter.Close()
	}()

	killed := make(chan struct{}, 1)

	session, err := newSession("sid", "/work", stdinWriter, stdoutReader, func() error { return nil },
		func() { killed <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}

	session.Stop()

	for event := range session.Events() {
		t.Fatalf("event = %+v, want none after Stop()", event)
	}

	select {
	case <-killed:
		t.Fatal("Stop() killed a process that ended when its input closed")
	case <-time.After(10 * time.Millisecond):
	}
}

func TestSessionGivesResumeCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		folder string
		want   string
	}{
		{"plain", "/work/project", "cd '/work/project' && claude --resume sid-1"},
		{
			"space", "/Users/x/Other Projects/tgc",
			"cd '/Users/x/Other Projects/tgc' && claude --resume sid-1",
		},
		{"quote", "/work/it's", `cd '/work/it'\''s' && claude --resume sid-1`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			stdinReader, stdinWriter := io.Pipe()
			stdoutReader, stdoutWriter := io.Pipe()

			go func() {
				_, _ = io.Copy(io.Discard, stdinReader)
				_ = stdoutWriter.Close()
			}()

			session, err := newSession(
				"sid-1", test.folder, stdinWriter, stdoutReader, func() error { return nil }, func() {},
			)
			if err != nil {
				t.Fatal(err)
			}

			command := session.ResumeCommand()

			session.Stop()

			if command != test.want {
				t.Fatalf("ResumeCommand() = %q, want %q", command, test.want)
			}
		})
	}
}

func TestSummarizeCutsOnRuneBoundary(t *testing.T) {
	t.Parallel()

	input := map[string]any{"note": strings.Repeat("é", 400)}

	request, err := json.Marshal(map[string]any{"input": input})
	if err != nil {
		t.Fatal(err)
	}

	node, err := wire.Parse(request)
	if err != nil {
		t.Fatal(err)
	}

	got := summarize(node)

	if !utf8.ValidString(got) || len(got) > summaryLimit {
		t.Fatalf("summarize() = %d bytes, valid = %v", len(got), utf8.ValidString(got))
	}
}

func TestSummarizeCutsALongCommand(t *testing.T) {
	t.Parallel()

	request, err := json.Marshal(map[string]any{
		"input": map[string]any{"command": strings.Repeat("é", 3000)},
	})
	if err != nil {
		t.Fatal(err)
	}

	node, err := wire.Parse(request)
	if err != nil {
		t.Fatal(err)
	}

	got := summarize(node)

	if !utf8.ValidString(got) || len(got) > summaryLimit || got == "" {
		t.Fatalf("summarize() = %d bytes, valid = %v", len(got), utf8.ValidString(got))
	}
}

func TestSessionReportsTextsAndStepsOfTheMainAgent(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		_, _ = io.Copy(io.Discard, stdinReader)
		_ = stdoutWriter.Close()
	}()

	session, err := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	if err != nil {
		t.Fatal(err)
	}

	lines := []string{
		`{"type":"assistant","parent_tool_use_id":null,"message":{"content":[` +
			`{"type":"text","text":"Reading the file"},` +
			`{"type":"tool_use","name":"Read","input":{"file_path":"/work/internal/a.go"}}]}}`,
		`{"type":"assistant","parent_tool_use_id":"toolu_9","message":{"content":[` +
			`{"type":"tool_use","name":"Grep","input":{"pattern":"hidden"}}]}}`,
		`{"type":"assistant","parent_tool_use_id":null,"message":{"content":[` +
			`{"type":"tool_use","name":"Bash","input":{"command":"ls /etc"}},` +
			`{"type":"tool_use","name":"Shell","input":{"command":"/work/run.sh --flag"}},` +
			`{"type":"tool_use","name":"TodoWrite","input":{}}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"ok"}`,
	}

	for _, line := range lines {
		_, _ = io.WriteString(stdoutWriter, line+"\n")
	}

	got := make([]Event, 0, 6)

	for range 6 {
		got = append(got, <-session.Events())
	}

	session.Stop()

	if got[0].Kind != EventText || got[0].Text != "Reading the file" ||
		got[1].Kind != EventStep || got[1].Step != (Step{Tool: "Read", Detail: "internal/a.go"}) ||
		got[2].Kind != EventStep || got[2].Step != (Step{Tool: "Bash", Detail: "ls /etc"}) ||
		got[3].Kind != EventStep || got[3].Step != (Step{Tool: "Shell", Detail: "/work/run.sh --flag"}) ||
		got[4].Kind != EventStep || got[4].Step != (Step{Tool: "TodoWrite", Detail: ""}) ||
		got[5].Kind != EventResult {
		t.Fatalf("events = %+v, want a text, four steps of the main agent and the result", got)
	}
}
