package owned

import (
	"bufio"
	"errors"
	"io"
	"reflect"
	"sync"
	"testing"
)

const wantFormat = "stream-json"

func TestAssistantDriverAnswersTheProtocolMessagesOfItsToolServer(t *testing.T) {
	t.Parallel()

	tools := []Tool{{
		Name: "stop", Description: "Stop it.",
		Parameters: []Parameter{{Name: "session", Description: "The id.", Required: true}},
	}}
	tests := []struct {
		name string
		line string
		want string
	}{
		{
			name: "initialize with the id zero",
			line: `{"method":"initialize","id":0,"params":{"protocolVersion":"2025-11-25"}}`,
			want: `"id":0,"jsonrpc":"2.0","result":{"capabilities":{"tools":{}},` +
				`"protocolVersion":"2025-11-25","serverInfo":{"name":"tgc","version":"1"}}`,
		},
		{
			name: "a notification",
			line: `{"method":"notifications/initialized","jsonrpc":"2.0"}`,
			want: `"id":0,"jsonrpc":"2.0","result":{}`,
		},
		{
			name: "the tool list",
			line: `{"method":"tools/list","id":1}`,
			want: `"id":1,"jsonrpc":"2.0","result":{"tools":[{"description":"Stop it.",` +
				`"inputSchema":{"properties":{"session":{"description":"The id.","type":"string"}},` +
				`"required":["session"],"type":"object"},"name":"stop"}]}`,
		},
		{
			name: "an unknown method",
			line: `{"method":"resources/list","id":2}`,
			want: `"error":{"code":-32601,"message":"Method not found"},"id":2,"jsonrpc":"2.0"`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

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
			session.serveTools(tools)

			_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"r1",`+
				`"request":{"subtype":"mcp_message","server_name":"tgc","message":`+test.line+"}}\n")

			got := <-lines

			session.Stop()

			want := `{"response":{"request_id":"r1","response":{"mcp_response":{` + test.want +
				`}},"subtype":"success"},"type":"control_response"}`
			if got != want {
				t.Fatalf("answer = %s, want %s", got, want)
			}
		})
	}
}

func TestAssistantDriverReportsAToolCallAndSendsItsAnswer(t *testing.T) {
	t.Parallel()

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
	session.serveTools([]Tool{{Name: "start", Description: "", Parameters: nil}})

	_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"r2",`+
		`"request":{"subtype":"mcp_message","server_name":"tgc","message":{"method":"tools/call",`+
		`"id":3,"params":{"name":"start","arguments":{"project":"/p","count":2}}}}}`+"\n")

	event := <-session.Events()

	err := session.AnswerTool(event.Request.ID, "Started.", true)
	if err != nil {
		t.Fatal(err)
	}

	answer := <-lines
	again := session.AnswerTool(event.Request.ID, "Started.", false)

	session.Stop()

	want := `{"response":{"request_id":"r2","response":{"mcp_response":{"id":3,"jsonrpc":"2.0",` +
		`"result":{"content":[{"text":"Started.","type":"text"}],"isError":true}}},` +
		`"subtype":"success"},"type":"control_response"}`

	if event.Kind != EventToolCall || event.Request.Tool != "start" ||
		!reflect.DeepEqual(event.Arguments, map[string]string{"project": "/p"}) {
		t.Fatalf("event = %+v, want the tool call with its text arguments", event)
	}

	if answer != want || !errors.Is(again, ErrUnknownRequest) {
		t.Fatalf("answer = %s, second = %v, want %s and an unknown request", answer, again, want)
	}
}

func TestAssistantDriverRefusesTheAnswerOfACancelledToolCall(t *testing.T) {
	t.Parallel()

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	var drained sync.WaitGroup

	drained.Go(func() {
		_, _ = io.Copy(io.Discard, stdinReader)
		_ = stdoutWriter.Close()
	})

	session := newSession(
		"sid", "/work", stdinWriter, stdoutReader, func() error { return nil }, func() {},
	)
	session.serveTools([]Tool{{Name: "halt", Description: "", Parameters: nil}})

	_, _ = io.WriteString(stdoutWriter, `{"type":"control_request","request_id":"r3",`+
		`"request":{"subtype":"mcp_message","server_name":"tgc","message":{"method":"tools/call",`+
		`"id":4,"params":{"name":"halt","arguments":{}}}}}`+"\n"+
		`{"type":"control_cancel_request","request_id":"r3"}`+"\n")

	call := <-session.Events()
	cancelled := <-session.Events()

	err := session.AnswerTool(call.Request.ID, "Started.", false)

	session.Stop()
	drained.Wait()

	if cancelled.Kind != EventCancel || !errors.Is(err, ErrUnknownRequest) {
		t.Fatalf("event = %+v, answer = %v, want the cancel and an unknown request", cancelled, err)
	}
}

func TestAssistantProcessGetsOnlyTheGivenToolsAndNoSettingsOrSavedConversation(t *testing.T) {
	t.Parallel()

	spec := AssistantSpec{
		Instructions: "Be short.",
		Tools: []Tool{
			{Name: "a", Description: "", Parameters: nil},
			{Name: "b", Description: "", Parameters: nil},
		},
	}

	args, err := assistantArgs("sid", spec)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		"-p", "--input-format", wantFormat, "--output-format", wantFormat, "--verbose",
		"--permission-prompt-tool", "stdio", "--session-id", "sid",
		"--model", "haiku", "--tools", "", "--strict-mcp-config",
		"--setting-sources", "", "--no-session-persistence",
		"--allowedTools", "mcp__tgc__a,mcp__tgc__b", "--system-prompt", "Be short.",
		"--mcp-config", `{"mcpServers":{"tgc":{"name":"tgc","type":"sdk"}}}`,
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %q, want %q", args, want)
	}
}

func TestUsualSessionProcessGetsNoAssistantArguments(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		resume   bool
		identity string
	}{
		{name: "a new session", resume: false, identity: "--session-id"},
		{name: "a continued session", resume: true, identity: "--resume"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			args := sessionArgs(test.resume, "sid")

			want := []string{
				"-p", "--input-format", wantFormat, "--output-format", wantFormat, "--verbose",
				"--permission-prompt-tool", "stdio", test.identity, "sid",
			}
			if !reflect.DeepEqual(args, want) {
				t.Fatalf("args = %q, want %q", args, want)
			}
		})
	}
}

func TestInitializeRequestNamesTheToolServerOnlyForASessionWithTools(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		tools []Tool
		want  string
	}{
		{
			name: "a usual session", tools: nil,
			want: `{"hooks":null,"subtype":"initialize"}`,
		},
		{
			name:  "the assistant",
			tools: []Tool{{Name: "a", Description: "", Parameters: nil}},
			want:  `{"hooks":null,"sdkMcpServers":["tgc"],"subtype":"initialize"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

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
			session.serveTools(test.tools)

			var starting sync.WaitGroup

			starting.Go(func() { _ = session.initialize() })

			got := <-lines

			session.Stop()
			starting.Wait()

			want := `{"request":` + test.want + `,"request_id":"req_1","type":"control_request"}`
			if got != want {
				t.Fatalf("request = %s, want %s", got, want)
			}
		})
	}
}
