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

			node, _ := wire.Parse(scanner.Bytes())
			if node.Path("request", "subtype").Text() == initializer {
				_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")
			}

			if node.Path("request", "subtype").Text() == getSettings {
				_, _ = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
					`"subtype":"success","request_id":"`+node.Key("request_id").Text()+`"}}`+"\n")
			}
		}

		close(lines)

		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	err := session.initialize()
	if err != nil {
		t.Fatal(err)
	}

	err = session.Send("Read go.mod")
	if err != nil {
		t.Fatal(err)
	}

	first := <-lines
	<-lines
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

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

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

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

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

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	answerErr := session.Allow("no-such-id")

	session.Stop()

	if !errors.Is(answerErr, ErrUnknownRequest) {
		t.Fatalf("Allow() error = %v, want ErrUnknownRequest", answerErr)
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

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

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

	session := newSession("sid", "/work", stdinWriter, stdoutReader, func() error { return nil },
		func() { killed <- struct{}{} })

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

func TestResumeCommandQuotesTheFolder(t *testing.T) {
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

			command := ResumeCommand(test.folder, "sid-1")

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

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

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

const compactingLine = `{"type":"system","subtype":"status","status":"compacting"}`

func TestSessionReportsOneStepForEachCompactionStart(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		_, _ = io.Copy(io.Discard, stdinReader)
		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	lines := []string{
		`{"type":"system","subtype":"status","status":null,"permissionMode":"acceptEdits"}`,
		compactingLine,
		compactingLine,
		`{"type":"system","subtype":"status","status":null}`,
		`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"manual"}}`,
		compactingLine,
		`{"type":"result","subtype":"success","is_error":false,"result":"ok"}`,
		compactingLine,
	}

	for _, line := range lines {
		_, _ = io.WriteString(stdoutWriter, line+"\n")
	}

	got := make([]Event, 0, 4)

	for range 4 {
		got = append(got, <-session.Events())
	}

	session.Stop()

	compaction := Step{Tool: "Compact", Detail: "conversation"}

	if got[0].Kind != EventStep || got[0].Step != compaction ||
		got[1].Kind != EventStep || got[1].Step != compaction ||
		got[2].Kind != EventResult ||
		got[3].Kind != EventStep || got[3].Step != compaction {
		t.Fatalf("events = %+v, want a step for each start of a compaction, also after a lost end", got)
	}
}

func TestSessionReportsQuestionsAndAnswersThemByQuestionText(t *testing.T) {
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

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"q1","request":{`+
		`"subtype":"can_use_tool","tool_name":"AskUserQuestion","input":{"questions":[`+
		`{"question":"Which color?","header":"Color","options":[`+
		`{"label":"Red","description":"Warm"},{"label":"Blue","description":"Cool"}],`+
		`"multiSelect":false},`+
		`{"question":"Which fruits?","header":"Fruit","options":[`+
		`{"label":"Apple","description":"Round"},{"label":"Plum","description":"Purple"}],`+
		`"multiSelect":true}]},"tool_use_id":"toolu_1","requires_user_interaction":true}}`+"\n")

	event := <-session.Events()

	err := session.AnswerQuestion("q1", [][]string{{blue}, {"Apple", "Plum"}})
	if err != nil {
		t.Fatal(err)
	}

	answered := <-lines
	repeat := session.AnswerQuestion("q1", [][]string{{blue}})

	session.Stop()

	wantQuestions := []Question{
		{
			Header: "Color", Text: "Which color?", Multi: false,
			Options: []Option{{Label: "Red", Description: "Warm"}, {Label: blue, Description: "Cool"}},
		},
		{
			Header: "Fruit", Text: "Which fruits?", Multi: true,
			Options: []Option{
				{Label: "Apple", Description: "Round"}, {Label: "Plum", Description: "Purple"},
			},
		},
	}

	if event.Kind != EventQuestion || event.Request.ID != "q1" ||
		!reflect.DeepEqual(event.Questions, wantQuestions) {
		t.Fatalf("event = %+v, want a question event with both questions", event)
	}

	wantLine := `{"response":{"request_id":"q1","response":{"behavior":"allow","updatedInput":` +
		`{"answers":{"Which color?":"Blue","Which fruits?":"Apple, Plum"},"questions":[` +
		`{"header":"Color","multiSelect":false,"options":[{"description":"Warm","label":"Red"},` +
		`{"description":"Cool","label":"Blue"}],"question":"Which color?"},` +
		`{"header":"Fruit","multiSelect":true,"options":[{"description":"Round","label":"Apple"},` +
		`{"description":"Purple","label":"Plum"}],"question":"Which fruits?"}]}},` +
		`"subtype":"success"},"type":"control_response"}`

	if answered != wantLine || repeat == nil {
		t.Fatalf("answer line = %s, repeat = %v, want\n%s and a failure", answered, repeat, wantLine)
	}
}

func TestSessionReportsPlansAndAnswersApprovalOrRevision(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	lines := make(chan string, 8)

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			lines <- scanner.Text()

			node, _ := wire.Parse(scanner.Bytes())
			if node.Path("request", "subtype").Text() == initializer {
				_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")
			}

			if node.Path("response", "request_id").Text() == "p1" {
				_, _ = io.WriteString(stdoutWriter, `{"type":"system","subtype":"status",`+
					`"status":null,"permissionMode":"acceptEdits"}`+"\n")
			}

			if node.Key("type").Text() != "control_request" ||
				node.Path("request", "subtype").Text() == initializer {
				continue
			}

			_, _ = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
				`"subtype":"success","request_id":"`+node.Key("request_id").Text()+`"}}`+"\n")
		}

		close(lines)

		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	err := session.initialize()
	if err != nil {
		t.Fatal(err)
	}

	<-lines
	<-lines

	_, modeErr := session.Change(SettingMode, "plan")

	<-lines

	_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"p1","request":{`+
		`"subtype":"can_use_tool","tool_name":"ExitPlanMode","input":{"plan":"# Plan\n\nDo it",`+
		`"planFilePath":"/x/plan.md"},"tool_use_id":"toolu_2"}}`+"\n")
	_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"p2","request":{`+
		`"subtype":"can_use_tool","tool_name":"ExitPlanMode","input":{"plan":"Again"}}}`+"\n")

	first := <-session.Events()
	second := <-session.Events()

	returned, approveErr := session.ApprovePlan("p1")
	approved := <-lines
	reviseErr := session.RevisePlan("p2", "Use less code")
	revised := <-lines

	session.Stop()

	if modeErr != nil || first.Kind != EventPlan || first.Text != "# Plan\n\nDo it" ||
		first.Request.ID != "p1" || second.Request.ID != "p2" {
		t.Fatalf("plans = %+v, %+v, want plan events and the status line mode", first, second)
	}

	if approveErr != nil || reviseErr != nil || returned != acceptEditsText ||
		approved != `{"response":{"request_id":"p1","response":{"behavior":"allow","updatedInput":`+
			`{"plan":"# Plan\n\nDo it","planFilePath":"/x/plan.md"}},"subtype":"success"},`+
			`"type":"control_response"}` ||
		revised != `{"response":{"request_id":"p2","response":{"behavior":"deny","message":`+
			`"Use less code"},"subtype":"success"},"type":"control_response"}` {
		t.Fatalf("lines = %s, %s", approved, revised)
	}
}

func TestSessionNamesTheModeBeforePlanWhenNoStatusLineComes(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			node, _ := wire.Parse(scanner.Bytes())

			switch {
			case node.Path("request", "subtype").Text() == initializer:
				_, _ = io.WriteString(stdoutWriter, startAnswer+"\n")
			case node.Key("type").Text() == "control_request":
				_, _ = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
					`"subtype":"success","request_id":"`+node.Key("request_id").Text()+`"}}`+"\n")
			}
		}

		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	err := session.initialize()
	if err != nil {
		t.Fatal(err)
	}

	_, modeErr := session.Change(SettingMode, "plan")

	_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"p1","request":{`+
		`"subtype":"can_use_tool","tool_name":"ExitPlanMode","input":{"plan":"Do it"}}}`+"\n")

	plan := <-session.Events()
	returned, approveErr := session.ApprovePlan("p1")

	session.Stop()

	if modeErr != nil || approveErr != nil || plan.Kind != EventPlan || returned != dontAskText {
		t.Fatalf("plan = %+v, mode %q, %v, %v, want the mode before Plan",
			plan, returned, modeErr, approveErr)
	}
}

func TestSessionNamesTheModeThatClaudeReportsAfterAPlanThatStartedInPlanMode(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			node, _ := wire.Parse(scanner.Bytes())

			switch {
			case node.Path("request", "subtype").Text() == initializer:
				_, _ = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
					`"subtype":"success","request_id":"req_1","response":{`+
					`"current_permission_mode":"plan","models":[]}}}`+"\n")
			case node.Path("request", "subtype").Text() == getSettings:
				_, _ = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
					`"subtype":"success","request_id":"`+node.Key("request_id").Text()+`"}}`+"\n")
			case node.Path("response", "request_id").Text() == "p1":
				_, _ = io.WriteString(stdoutWriter, `{"type":"system","subtype":"status",`+
					`"status":null,"permissionMode":"acceptEdits"}`+"\n")
			}
		}

		_ = stdoutWriter.Close()
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	err := session.initialize()
	if err != nil {
		t.Fatal(err)
	}

	_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"p1","request":{`+
		`"subtype":"can_use_tool","tool_name":"ExitPlanMode","input":{"plan":"Do it"}}}`+"\n")

	plan := <-session.Events()
	returned, approveErr := session.ApprovePlan("p1")

	session.Stop()

	if approveErr != nil || plan.Kind != EventPlan ||
		returned != acceptEditsText {
		t.Fatalf("plan = %+v, mode %q, %v, want the mode that Claude Code reports",
			plan, returned, approveErr)
	}
}

func TestSessionReportsCancelAndStoppedResultAfterInterrupt(t *testing.T) {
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

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"b1","request":{`+
		`"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"ls"}}}`+"\n")

	<-session.Events()

	interruptErr := session.Interrupt()
	interrupt := <-lines

	_, _ = io.WriteString(stdoutWriter, `{"type":"control_cancel_request","request_id":"b1"}`+"\n")
	_, _ = io.WriteString(stdoutWriter, `{"type":"user","isReplay":true,"message":{"role":"user",`+
		`"content":"<local-command-stdout>Set model</local-command-stdout>"}}`+"\n")
	_, _ = io.WriteString(stdoutWriter, `{"type":"result","subtype":"error_during_execution",`+
		`"is_error":true,"terminal_reason":"aborted_streaming","errors":[]}`+"\n")
	_, _ = io.WriteString(stdoutWriter, `{"type":"result","subtype":"error_during_execution",`+
		`"is_error":true,"result":"Boom"}`+"\n")

	cancel := <-session.Events()
	stopped := <-session.Events()
	failed := <-session.Events()
	allowErr := session.Allow("b1")

	session.Stop()

	if interruptErr != nil || !strings.Contains(interrupt, `"request":{"subtype":"interrupt"}`) {
		t.Fatalf("interrupt = %v, %s, want the interrupt request", interruptErr, interrupt)
	}

	if cancel.Kind != EventCancel || cancel.Request.ID != "b1" || allowErr == nil {
		t.Fatalf("cancel = %+v, %v, want a cancel event and a forgotten request", cancel, allowErr)
	}

	if stopped.Kind != EventResult || !stopped.Stopped || failed.Kind != EventResult ||
		failed.Stopped || !failed.Failed {
		t.Fatalf("results = %+v, %+v, want a stopped one, then a failed one", stopped, failed)
	}
}

func TestSessionAsksForATitleOnItsPipeAndReportsItAsAnEvent(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	lines := make(chan string, 8)

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	t.Cleanup(func() {
		_ = stdoutWriter.Close()

		session.Stop()
	})

	err := session.RequestTitle("Why does the nightly invoice export duplicate rows?")
	if err != nil {
		t.Fatal(err)
	}

	line := <-lines

	_, err = io.WriteString(stdoutWriter, `{"type":"control_response","response":{`+
		`"subtype":"success","request_id":"req_1",`+
		`"response":{"title":"Nightly invoice export duplicate rows"}}}`+"\n")
	if err != nil {
		t.Fatal(err)
	}

	event := <-session.Events()

	want := `{"request":{"description":"Why does the nightly invoice export duplicate rows?",` +
		`"persist":true,"subtype":"generate_session_title"},"request_id":"req_1",` +
		`"type":"control_request"}`
	if line != want {
		t.Fatalf("line = %s, want %s", line, want)
	}

	if event.Kind != EventTitle || event.Text != "Nightly invoice export duplicate rows" {
		t.Fatalf("event = %+v, want the title", event)
	}
}

func TestSessionReportsNoTitleWhenNoneComes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		answer string
	}{
		{"null title", `"subtype":"success","request_id":"req_1","response":{"title":null}`},
		{"empty title", `"subtype":"success","request_id":"req_1","response":{"title":""}`},
		{"no title", `"subtype":"success","request_id":"req_1","response":{}`},
		{"error", `"subtype":"error","request_id":"req_1","error":"unknown request"`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			stdoutReader, stdoutWriter := io.Pipe()
			stdinReader, stdinWriter := io.Pipe()

			go func() { _, _ = io.Copy(io.Discard, stdinReader) }()

			session := newSession(
				"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
			)
			t.Cleanup(session.Stop)

			err := session.RequestTitle("hi")
			if err != nil {
				t.Fatal(err)
			}

			_, err = io.WriteString(stdoutWriter,
				`{"type":"control_response","response":{`+test.answer+"}}\n")
			if err != nil {
				t.Fatal(err)
			}

			_ = stdoutWriter.Close()

			event := <-session.Events()

			if event.Kind != EventEnded {
				t.Fatalf("event = %+v, want only the end of the session", event)
			}
		})
	}
}

func TestSessionSendsTheNextMessageWhileNoTitleAnswerComes(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	lines := make(chan string, 8)

	go func() {
		scanner := bufio.NewScanner(stdinReader)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)

	t.Cleanup(func() {
		_ = stdoutWriter.Close()

		session.Stop()
	})

	titleErr := session.RequestTitle("hello")
	sendErr := session.Send("next")

	<-lines

	second := <-lines

	err := errors.Join(titleErr, sendErr)
	if err != nil || second != `{"message":{"content":"next","role":"user"},"type":"user"}` {
		t.Fatalf("second line = %s, %v", second, err)
	}
}
