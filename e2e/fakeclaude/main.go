package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	slowDelay    = 1500 * time.Millisecond
	gapDelay     = 3200 * time.Millisecond
	longGapDelay = 6400 * time.Millisecond
	shortDelay   = 300 * time.Millisecond
	leftoverWait = time.Minute
	longLines    = 300
	logMode      = 0o600
	folderMode   = 0o750
	cacheMode    = 0o750
	exitEarly    = 3
	openTries    = 50
	openWait     = 10 * time.Millisecond
	keyEvent     = "event"
	keyArgs      = "args"
	keyText      = "text"
	keyFilePath  = "file_path"
	keyCommand   = "command"
	keyInput     = "input"
	keyName      = "name"
	typeToolUse  = "tool_use"
	keyType      = "type"
	keySubtype   = "subtype"
	typeResponse = "control_response"
	typeResult   = "result"
	linesBuffer  = 64
	typeSystem   = "system"
	keyLabel     = "label"
	typeControl  = "control_request"
	typeUser     = "user"
	keyDesc      = "description"
	keyMessage   = "message"
	keyPlan      = "plan"
	keyStatus    = "status"
	keySession   = "session_id"
	noAnswer     = "no answer"
	modeAuto     = "auto"
	modelDefault = "default"
	modeDefault  = "default"
	modePlan     = "plan"
	keyRequestID = "request_id"
	keyResponse  = "response"
	keyMode      = "mode"
	keyModel     = "model"
	keyEffort    = "effort"
	keyTitle     = "title"
)

type fake struct {
	logFile   *os.File
	logRoot   *os.Root
	sessionID string
	writer    *bufio.Writer
	lines     chan map[string]any
	asked     int
	mode      string
	prePlan   string
	model     string
	effort    string
	inTurn    bool

	blockDefault bool

	initialized bool

	givenTools  bool
	servesTools bool
	toolCalls   int
}

func main() {
	logPath := filepath.Clean(os.Getenv("FAKECLAUDE_LOG"))

	root, err := os.OpenRoot(filepath.Dir(logPath))
	if err != nil {
		os.Exit(1)
	}

	var logFile *os.File

	for range openTries {
		logFile, err = root.OpenFile(
			filepath.Base(logPath), os.O_CREATE|os.O_APPEND|os.O_WRONLY, logMode,
		)
		if err == nil {
			break
		}

		time.Sleep(openWait)
	}

	if err != nil {
		os.Exit(1)
	}

	if len(os.Args) > 1 && os.Args[1] == "plugin" {
		os.Exit(runPlugin(logFile, root, filepath.Base(logPath)+".plugins"))
	}

	markerName := filepath.Base(logPath) + ".marker"

	err = root.WriteFile(markerName, []byte(os.Getenv("TGC_BACKGROUND")), logMode)
	if err != nil {
		os.Exit(1)
	}

	instance := &fake{
		logFile:   logFile,
		logRoot:   root,
		sessionID: "",
		writer:    bufio.NewWriter(os.Stdout),
		lines:     make(chan map[string]any, linesBuffer),
		asked:     0,
		mode:      modeAuto,
		prePlan:   modeAuto,
		model:     modelDefault,
		effort:    "",
		inTurn:    false,

		blockDefault: false,
		initialized:  false,
		givenTools:   false,
		servesTools:  false,
		toolCalls:    0,
	}

	go instance.read(bufio.NewReader(os.Stdin))

	os.Exit(instance.start())
}

func (f *fake) start() int {
	resuming := false

	for index, arg := range os.Args {
		if arg == "--mcp-config" {
			f.givenTools = true
		}

		if arg == "--model" && index+1 < len(os.Args) {
			f.model = os.Args[index+1]
		}

		if (arg == "--session-id" || arg == "--resume") && index+1 < len(os.Args) {
			f.sessionID = os.Args[index+1]
			resuming = arg == "--resume"
		}
	}

	folder, _ := os.Getwd()
	f.record(map[string]any{
		keyEvent: "args", keyArgs: os.Args[1:], "cwd": folder, "pid": os.Getpid(),
	})

	if !resuming && f.hasConversation() {
		_, _ = fmt.Fprintln(os.Stderr, "Error: Session ID "+f.sessionID+" is already in use.")

		return 1
	}

	if resuming && !f.served() {
		_, _ = fmt.Fprintln(os.Stderr, "No conversation found with session ID: "+f.sessionID)

		return 1
	}

	return f.serve()
}

func encode(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}

	return string(data)
}

func (f *fake) record(entry map[string]any) {
	data, err := json.Marshal(entry)
	if err != nil {
		return
	}

	_, _ = f.logFile.Write(append(data, '\n'))
}

func (f *fake) emit(message map[string]any) {
	data, err := json.Marshal(message)
	if err != nil {
		return
	}

	_, _ = f.writer.Write(append(data, '\n'))
	_ = f.writer.Flush()
}

func (f *fake) read(reader *bufio.Reader) {
	defer close(f.lines)

	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			var message map[string]any
			if json.Unmarshal(line, &message) == nil {
				f.lines <- message
			}
		}

		if err != nil {
			return
		}
	}
}

func (f *fake) next() (map[string]any, bool) {
	message, more := <-f.lines

	return message, more
}

func (f *fake) serve() int {
	for {
		message, more := f.next()
		if !more {
			f.record(map[string]any{keyEvent: "eof"})

			return 0
		}

		kind, _ := message[keyType].(string)

		switch kind {
		case typeControl:
			f.control(message, "")
		case typeUser:
			if !f.initialized {
				_, _ = fmt.Fprintln(os.Stderr, "a user message came before initialize")

				return exitEarly
			}

			if f.turn(message) {
				f.record(map[string]any{keyEvent: "exit"})

				return 0
			}
		}
	}
}

func (f *fake) servedName() string {
	return "served-" + filepath.Base(f.sessionID)
}

func (f *fake) served() bool {
	_, err := f.logRoot.Stat(f.servedName())

	return err == nil
}

func (f *fake) markServed() {
	marker, err := f.logRoot.OpenFile(f.servedName(), os.O_CREATE|os.O_WRONLY, logMode)
	if err == nil {
		_ = marker.Close()
	}
}

func (f *fake) turn(message map[string]any) bool {
	f.markServed()

	body, _ := message[keyMessage].(map[string]any)
	text, _ := body["content"].(string)

	f.record(map[string]any{keyEvent: "in", keyType: typeUser, keyText: text})
	f.emit(map[string]any{keyType: typeSystem, keySubtype: "init", keySession: f.sessionID})
	f.emit(map[string]any{keyType: "mystery_event", "payload": 1})

	f.inTurn = true
	defer func() { f.inTurn = false }()

	if text == "/clear" {
		f.clear()

		return false
	}

	if strings.Contains(text, "compact") {
		f.compact()
		f.finish("", false, false)

		return false
	}

	var reply outcome

	if f.servesTools {
		reply = f.assist(text)
	} else {
		reply = f.run(text)
	}

	if reply.exit {
		return true
	}

	f.finish(reply.result, reply.failed, reply.interrupted)

	return false
}

type outcome struct {
	result      string
	failed      bool
	interrupted bool
	exit        bool
}

func (f *fake) run(text string) outcome {
	result := "You said: " + text
	failed := false
	interrupted := false

	switch {
	case strings.Contains(text, "exit now"):
		return outcome{result: "", failed: false, interrupted: false, exit: true}
	case strings.Contains(text, "slow"):
		time.Sleep(slowDelay)
	case strings.Contains(text, "fail turn"):
		result, failed = "Boom", true
	case strings.Contains(text, "run bash"):
		result, interrupted = f.askBash()
	case strings.Contains(text, "use tools"):
		result = f.useTools()
	case strings.Contains(text, "rich markdown"):
		result = richMarkdown
	case strings.Contains(text, "long answer"):
		result = longAnswer()
	case strings.Contains(text, "steps then ask"):
		f.step("Read", map[string]any{keyFilePath: f.mainFile()})
		time.Sleep(gapDelay)
		f.step("Bash", map[string]any{keyCommand: "go test ./..."})
		time.Sleep(shortDelay)

		result, interrupted = f.askBash()
	case strings.Contains(text, "steps and pause"):
		f.stepAndWait(slowDelay)
	case strings.Contains(text, "keep working"):
		f.stepAndWait(leftoverWait)
	case strings.Contains(text, "block the default mode"):
		f.blockDefault = true
	case strings.Contains(text, "ask one question"):
		result, interrupted = f.askQuestions(oneQuestion())
	case strings.Contains(text, "ask two questions"):
		result, interrupted = f.askQuestions(twoQuestions())
	case strings.Contains(text, "make a plan"):
		result, interrupted = f.makePlan()
	case strings.Contains(text, "work until stopped"):
		f.step("Read", map[string]any{keyFilePath: f.mainFile()})

		interrupted = f.waitForInterrupt()
	}

	return outcome{result: result, failed: failed, interrupted: interrupted, exit: false}
}

func (f *fake) assist(text string) outcome {
	f.request("initialize", map[string]any{"protocolVersion": "2025-11-25"})
	f.request("tools/list", map[string]any{})

	result := "You said: " + text

	switch {
	case strings.Contains(text, "start a session"):
		var projects []map[string]any

		_ = json.Unmarshal([]byte(f.callTool("list_projects", map[string]any{})), &projects)

		if len(projects) > 0 {
			_, task, _ := strings.Cut(text, " and ")
			result = f.callTool("start_session", map[string]any{
				"project": projects[0]["project"], "task": task,
			})
		}
	case strings.Contains(text, "stop the session"):
		var sessions []map[string]any

		_ = json.Unmarshal([]byte(f.callTool("list_sessions", map[string]any{})), &sessions)

		for _, session := range sessions {
			if session["state"] != "Ended" {
				result = f.callTool("stop_session", map[string]any{"session": session["session"]})

				break
			}
		}
	}

	return outcome{result: result, failed: false, interrupted: false, exit: false}
}

func (f *fake) callTool(name string, arguments map[string]any) string {
	answer := f.request("tools/call", map[string]any{keyName: name, "arguments": arguments})

	content, _ := answer["content"].([]any)
	if len(content) == 0 {
		return noAnswer
	}

	first, _ := content[0].(map[string]any)
	text, _ := first[keyText].(string)

	return text
}

func (f *fake) request(method string, params map[string]any) map[string]any {
	f.toolCalls++
	requestID := fmt.Sprintf("mcp-%d", f.toolCalls)

	f.emit(map[string]any{
		keyType: typeControl, keyRequestID: requestID,
		"request": map[string]any{
			keySubtype: "mcp_message", "server_name": "tgc",
			keyMessage: map[string]any{
				"jsonrpc": "2.0", "id": f.toolCalls, "method": method, "params": params,
			},
		},
	})

	for {
		message, more := f.next()
		if !more {
			return nil
		}

		if message[keyType] == typeControl {
			f.control(message, "")

			continue
		}

		response, _ := message[keyResponse].(map[string]any)
		if message[keyType] != typeResponse || response[keyRequestID] != requestID {
			continue
		}

		body, _ := response[keyResponse].(map[string]any)
		answer, _ := body["mcp_response"].(map[string]any)
		result, _ := answer["result"].(map[string]any)

		return result
	}
}

func (f *fake) compact() {
	f.emit(map[string]any{keyType: typeSystem, keySubtype: keyStatus, keyStatus: "compacting"})
	time.Sleep(longGapDelay)
	f.emit(map[string]any{keyType: typeSystem, keySubtype: keyStatus, keyStatus: nil})
	f.emit(map[string]any{
		keyType: typeSystem, keySubtype: "compact_boundary",
		"compact_metadata": map[string]any{"trigger": "manual"},
	})
}

func (f *fake) stepAndWait(wait time.Duration) {
	f.step("Read", map[string]any{keyFilePath: f.mainFile()})
	time.Sleep(wait)
}

func (f *fake) finish(result string, failed, interrupted bool) {
	if interrupted {
		f.record(map[string]any{keyEvent: "out", keyType: typeResult, keyText: "aborted"})
		f.emit(map[string]any{
			keyType: typeResult, keySubtype: "error_during_execution", "is_error": true,
			"terminal_reason": "aborted_streaming", "errors": []string{}, keySession: f.sessionID,
		})

		return
	}

	subtype := "success"
	if failed {
		subtype = "error_during_execution"
	}

	f.record(map[string]any{keyEvent: "out", keyType: typeResult, keyText: result})
	f.emit(map[string]any{
		keyType: typeResult, keySubtype: subtype, "is_error": failed, "result": result,
		keySession: f.sessionID,
	})
}

func (f *fake) waitForInterrupt() bool {
	for {
		message, more := f.next()
		if !more {
			return false
		}

		if message[keyType] == typeControl && f.control(message, "") {
			return true
		}
	}
}

func oneQuestion() []map[string]any {
	return []map[string]any{{
		"question": "Which color?", "header": "Color", "multiSelect": false,
		"options": []map[string]any{
			{keyLabel: "Red", keyDesc: "Warm"}, {keyLabel: "Blue", keyDesc: "Cool"},
		},
	}}
}

func twoQuestions() []map[string]any {
	return append(oneQuestion(), map[string]any{
		"question": "Which fruits?", "header": "Fruit", "multiSelect": true,
		"options": []map[string]any{
			{keyLabel: "Apple", keyDesc: "Round"},
			{keyLabel: "Plum", keyDesc: "Purple"},
			{keyLabel: "Cherry", keyDesc: "Small"},
		},
	})
}

func (f *fake) askQuestions(questions []map[string]any) (string, bool) {
	decision, interrupted := f.ask(
		"ask-1", "AskUserQuestion", map[string]any{"questions": questions}, "",
	)
	if interrupted || decision == nil {
		return noAnswer, interrupted
	}

	if decision["behavior"] == "deny" {
		reason, _ := decision[keyMessage].(string)

		return "Question refused: " + reason, false
	}

	updated, _ := decision["updatedInput"].(map[string]any)
	answers := encode(updated["answers"])

	return "Answers " + answers, false
}

func (f *fake) makePlan() (string, bool) {
	input := map[string]any{
		keyPlan: "# The plan\n\n- step **one**\n- step two", "planFilePath": "/tmp/plan.md",
	}

	decision, interrupted := f.ask("plan-1", "ExitPlanMode", input, "")
	if interrupted || decision == nil {
		return noAnswer, interrupted
	}

	if decision["behavior"] == "deny" {
		reason, _ := decision[keyMessage].(string)

		return "Plan not approved: " + reason, false
	}

	f.mode = f.prePlan
	f.emit(map[string]any{
		keyType: typeSystem, keySubtype: keyStatus, keyStatus: nil, "permissionMode": f.mode,
	})

	return "Plan approved", false
}

const richMarkdown = "**Bold** & <tag>\n\n| name | n |\n|---|---|\n| a | 100 |\n\n" +
	"```go\nx := 1\n```"

func longAnswer() string {
	var out strings.Builder

	out.WriteString("Intro paragraph.\n\n```go\n")

	for index := range longLines {
		_, _ = fmt.Fprintf(&out, "line %03d: some code that fills the block\n", index)
	}

	out.WriteString("```\n\nThe end.")

	return out.String()
}

func (f *fake) mainFile() string {
	folder, _ := os.Getwd()

	return filepath.Join(folder, "main.go")
}

func (f *fake) assistant(parent any, blocks ...map[string]any) {
	f.emit(map[string]any{
		keyType: "assistant", "parent_tool_use_id": parent,
		keyMessage: map[string]any{"role": "assistant", "content": blocks},
	})
}

func (f *fake) step(name string, input map[string]any) {
	f.assistant(nil, map[string]any{
		keyType: typeToolUse, "id": "toolu_" + name, keyName: name, keyInput: input,
	})
}

func (f *fake) useTools() string {
	f.step("Read", map[string]any{keyFilePath: f.mainFile()})
	time.Sleep(gapDelay)

	f.assistant(nil,
		map[string]any{keyType: keyText, keyText: "Now building the project"},
		map[string]any{
			keyType: typeToolUse, "id": "toolu_b", keyName: "Bash",
			keyInput: map[string]any{keyCommand: "go build ./... && echo <ok>"},
		},
	)
	f.assistant("toolu_b", map[string]any{
		keyType: typeToolUse, "id": "toolu_c", keyName: "Grep",
		keyInput: map[string]any{"pattern": "hidden"},
	})
	time.Sleep(longGapDelay)

	return "Built it"
}

func (f *fake) askBash() (string, bool) {
	f.asked++

	input := map[string]any{
		keyCommand: fmt.Sprintf("touch /tmp/fakeclaude-file-%d", f.asked), keyDesc: "Make a file",
	}

	decision, interrupted := f.ask("perm-1", "Bash", input, "Make a file")
	if interrupted || decision == nil {
		return noAnswer, interrupted
	}

	behavior, _ := decision["behavior"].(string)
	reason, _ := decision[keyMessage].(string)
	updated := encode(decision["updatedInput"])

	return "Permission " + behavior + " " + reason + updated, false
}

func (f *fake) ask(
	requestID, tool string, input map[string]any, description string,
) (map[string]any, bool) {
	request := map[string]any{
		keySubtype: "can_use_tool", "tool_name": tool, keyInput: input, "tool_use_id": "toolu_1",
	}
	if description != "" {
		request[keyDesc] = description
	}

	f.emit(map[string]any{keyType: typeControl, keyRequestID: requestID, "request": request})

	for {
		answer, more := f.next()
		if !more {
			return nil, false
		}

		if answer[keyType] == typeControl && f.control(answer, requestID) {
			return nil, true
		}

		if answer[keyType] != typeResponse {
			continue
		}

		response, _ := answer[keyResponse].(map[string]any)
		decision, _ := response[keyResponse].(map[string]any)
		behavior, _ := decision["behavior"].(string)
		updated := encode(decision["updatedInput"])
		reason, _ := decision[keyMessage].(string)

		f.record(map[string]any{
			keyEvent: "in", keyType: typeResponse, "behavior": behavior,
			"updatedInput": updated, keyMessage: reason,
		})

		return decision, false
	}
}

type modelSpec struct {
	value           string
	resolved        string
	display         string
	description     string
	levels          []string
	reportsResolved bool
}

func models() []modelSpec {
	all := []string{"low", "medium", "high", "xhigh", "max"}

	return []modelSpec{
		{
			value: modelDefault, resolved: "claude-opus-5-5", display: "Default (recommended)",
			description: "Opus 5.5 · Best for everyday, complex tasks", levels: all, reportsResolved: true,
		},
		{
			value: "opus", resolved: "claude-opus-5-5", display: "Opus 5.5",
			description: "Most capable", levels: all, reportsResolved: false,
		},
		{
			value: "sonnet", resolved: "claude-sonnet-5-5", display: "Sonnet 5.5",
			description: "Fast and capable", levels: all[:3], reportsResolved: false,
		},
		{
			value: "haiku", resolved: "claude-haiku-5-5", display: "Haiku 5.5",
			description: "Quickest", levels: nil, reportsResolved: false,
		},
		{
			value: "claude-opus-4-8", resolved: "claude-opus-4-8", display: "Opus 4.8",
			description: "Older", levels: all, reportsResolved: false,
		},
	}
}

func (f *fake) current() modelSpec {
	for _, spec := range models() {
		if spec.value == f.model {
			return spec
		}
	}

	return models()[0]
}

func (f *fake) startAnswer() map[string]any {
	specs := models()
	list := make([]map[string]any, 0, len(specs))

	for _, spec := range specs {
		entry := map[string]any{
			"value": spec.value, "displayName": spec.display, keyDesc: spec.description,
			"supportsEffort":        len(spec.levels) > 0,
			"supportedEffortLevels": append([]string{}, spec.levels...),
		}
		if spec.reportsResolved {
			entry["resolvedModel"] = spec.resolved
		}

		list = append(list, entry)
	}

	return map[string]any{
		"models": list, "current_permission_mode": f.mode, "commands": commands(),
	}
}

func commands() []map[string]any {
	return []map[string]any{
		{
			keyName: "deploy", keyDesc: "Deploys the project (project)", "source": "project",
			"descriptionEnding": " (project)",
		},
		{keyName: "list", keyDesc: "Lists the items", "source": "user"},
		{keyName: "ops:ship", keyDesc: "Ships the release"},
		{keyName: "clear", keyDesc: "Starts fresh", "builtin": true},
	}
}

func (f *fake) clear() {
	f.emit(map[string]any{
		keyType: "conversation_reset", keySession: f.sessionID, "new_conversation_id": "unused",
	})

	f.sessionID += "-cleared"
	f.markServed()
	f.writeConversation()
	f.finish("", false, false)
}

func (f *fake) conversationFile() string {
	return filepath.Join(".claude", "projects", "cleared", filepath.Base(f.sessionID)+".jsonl")
}

func (f *fake) hasConversation() bool {
	home, err := os.OpenRoot(os.Getenv("HOME"))
	if err != nil {
		return false
	}

	defer func() { _ = home.Close() }()

	_, err = home.Stat(f.conversationFile())

	return err == nil
}

func (f *fake) writeConversation() {
	home, err := os.OpenRoot(os.Getenv("HOME"))
	if err != nil {
		return
	}

	defer func() { _ = home.Close() }()

	err = home.MkdirAll(filepath.Dir(f.conversationFile()), folderMode)
	if err == nil {
		err = home.WriteFile(f.conversationFile(), nil, logMode)
	}

	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
	}
}

func (f *fake) respond(requestID any, body any) {
	response := map[string]any{keySubtype: "success", keyRequestID: requestID}
	if body != nil {
		response[keyResponse] = body
	}

	f.emit(map[string]any{keyType: typeResponse, keyResponse: response})
}

func (f *fake) refuse(requestID any, text, code string) {
	f.emit(map[string]any{
		keyType: typeResponse,
		keyResponse: map[string]any{
			keySubtype: "error", keyRequestID: requestID, "error": text, "error_code": code,
		},
	})
}

func (f *fake) control(message map[string]any, waiting string) bool {
	request, _ := message["request"].(map[string]any)
	subtype, _ := request[keySubtype].(string)
	requestID := message[keyRequestID]

	switch subtype {
	case "initialize":
		f.initialized = true
		servers, _ := request["sdkMcpServers"].([]any)
		f.servesTools = f.givenTools && slices.Contains(servers, any("tgc"))

		f.record(map[string]any{keyEvent: "in", keyType: "initialize"})
		f.respond(requestID, f.startAnswer())
	case "get_settings":
		var effort any
		if f.effort != "" {
			effort = f.effort
		}

		f.respond(requestID, map[string]any{
			"applied": map[string]any{keyModel: f.current().resolved, keyEffort: effort},
		})
	case "generate_session_title":
		f.setTitle(requestID, request)
	case "set_permission_mode":
		f.setMode(requestID, request)
	case "set_model":
		f.setModel(requestID, request)
	case "apply_flag_settings":
		f.setEffort(requestID, request)
	case "interrupt":
		f.record(map[string]any{keyEvent: "in", keyType: typeControl, keySubtype: subtype})

		if waiting != "" {
			f.emit(map[string]any{keyType: "control_cancel_request", keyRequestID: waiting})
		}

		f.respond(requestID, map[string]any{"still_queued": []string{}})

		return true
	}

	return false
}

func (f *fake) setTitle(requestID any, request map[string]any) {
	description, _ := request[keyDesc].(string)
	if !strings.Contains(description, "name this") {
		f.respond(requestID, map[string]any{keyTitle: nil})

		return
	}

	f.record(map[string]any{
		keyEvent: "in", keyType: typeControl, keySubtype: "generate_session_title",
		keyDesc: description, "persist": request["persist"],
	})
	f.respond(requestID, map[string]any{keyTitle: "Short generated title"})
}

func (f *fake) setMode(requestID any, request map[string]any) {
	mode, _ := request[keyMode].(string)

	f.record(map[string]any{
		keyEvent: "in", keyType: typeControl, keySubtype: "set_permission_mode", keyMode: mode,
	})

	switch mode {
	case modeDefault, "acceptEdits", modePlan, modeAuto, "dontAsk":
		if mode == modeDefault && f.blockDefault {
			f.refuse(requestID, "The default mode is blocked in this session.", "invalid_mode")

			return
		}

		if mode == modePlan && f.mode != modePlan {
			f.prePlan = f.mode
		}

		f.mode = mode

		f.respond(requestID, map[string]any{keyMode: mode})
		f.emit(map[string]any{
			keyType: typeSystem, keySubtype: keyStatus, keyStatus: nil, "permissionMode": mode,
		})
	case "bypassPermissions":
		f.refuse(requestID, "Bypass permissions was not enabled at the launch.", "bypass_not_launched")
	default:
		f.refuse(requestID, "Invalid permission mode: "+mode, "invalid_mode")
	}
}

func (f *fake) setModel(requestID any, request map[string]any) {
	model, _ := request[keyModel].(string)

	f.record(map[string]any{
		keyEvent: "in", keyType: typeControl, keySubtype: "set_model", keyModel: model,
	})

	for _, spec := range models() {
		if spec.value != model {
			continue
		}

		f.model = model

		if len(spec.levels) == 0 {
			f.effort = ""
		}

		if f.inTurn {
			f.emit(map[string]any{
				keyType: typeUser, "isReplay": true,
				keyMessage: map[string]any{
					"role": typeUser, "content": "<local-command-stdout>Set model</local-command-stdout>",
				},
			})
		}

		f.respond(requestID, map[string]any{keyModel: spec.resolved})

		return
	}

	f.refuse(requestID, "Model '"+model+"' not found", "not_found")
}

func (f *fake) setEffort(requestID any, request map[string]any) {
	settings, _ := request["settings"].(map[string]any)
	level, _ := settings["effortLevel"].(string)

	f.record(map[string]any{
		keyEvent: "in", keyType: typeControl, keySubtype: "apply_flag_settings",
		keyEffort: level,
	})

	f.effort = level

	f.respond(requestID, nil)
}

type pluginState struct {
	Marketplace     string `json:"marketplace"`
	MarketplacePath string `json:"marketplacePath"`
	Plugin          string `json:"plugin"`
	PluginVersion   string `json:"pluginVersion"`
	PluginPath      string `json:"pluginPath"`
}

func runPlugin(logFile *os.File, root *os.Root, stateName string) int {
	args := os.Args[2:]

	_, _ = logFile.WriteString(encode(map[string]any{keyEvent: "plugin", keyArgs: args}) + "\n")

	var state pluginState

	data, readErr := root.ReadFile(stateName)
	if readErr == nil {
		_ = json.Unmarshal(data, &state)
	}

	command := strings.Join(args, " ")

	switch {
	case command == "marketplace list --json":
		listed := []map[string]string{}
		if state.Marketplace != "" {
			listed = append(listed, map[string]string{
				keyName: state.Marketplace, "path": state.MarketplacePath,
			})
		}

		return printJSON(listed)
	case command == "list --json":
		return printJSON(listPlugins(state))
	case len(args) >= 3 && args[0] == "marketplace" && args[1] == "add":
		state.MarketplacePath = args[2]
		state.Marketplace = "tgc-local"
	case len(args) >= 3 && args[0] == "marketplace" && args[1] == "remove":
		state.Marketplace = ""
		state.MarketplacePath = ""
	case len(args) >= 2 && (args[0] == "install" || args[0] == "update"):
		state.Plugin = args[1]

		cacheErr := cachePlugin(&state)
		if cacheErr != nil {
			return 1
		}
	case len(args) >= 2 && args[0] == "uninstall":
		state.Plugin = ""
		state.PluginVersion = ""
		state.PluginPath = ""
	}

	data, err := json.Marshal(state)
	if err == nil {
		err = root.WriteFile(stateName, data, logMode)
	}

	if err != nil {
		return 1
	}

	return 0
}

func listPlugins(state pluginState) []map[string]string {
	listed := []map[string]string{}
	if state.Plugin != "" {
		listed = append(listed, map[string]string{
			"id": state.Plugin, "scope": "user", "version": state.PluginVersion,
			"installPath": state.PluginPath,
		})
	}

	return listed
}

func cachePlugin(state *pluginState) error {
	source, err := os.OpenRoot(filepath.Join(state.MarketplacePath, "tgc"))
	if err != nil {
		return fmt.Errorf("open the plugin: %w", err)
	}

	defer func() { _ = source.Close() }()

	manifest, err := source.ReadFile(".claude-plugin/plugin.json")
	if err != nil {
		return fmt.Errorf("read the manifest: %w", err)
	}

	var parsed struct {
		Version string `json:"version"`
	}

	err = json.Unmarshal(manifest, &parsed)
	if err != nil {
		return fmt.Errorf("parse the manifest: %w", err)
	}

	register, err := source.ReadFile("hooks/register.ts")
	if err != nil {
		return fmt.Errorf("read the module: %w", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home: %w", err)
	}

	cache, err := os.OpenRoot(home)
	if err != nil {
		return fmt.Errorf("open the home: %w", err)
	}

	defer func() { _ = cache.Close() }()

	versions := ".claude/plugins/cache/tgc-local/tgc"
	target := versions + "/" + parsed.Version

	err = cache.RemoveAll(versions)
	if err == nil {
		err = cache.MkdirAll(target+"/hooks", cacheMode)
	}

	if err == nil {
		err = cache.WriteFile(target+"/hooks/register.ts", register, logMode)
	}

	if err != nil {
		return fmt.Errorf("write the cache: %w", err)
	}

	state.PluginVersion = parsed.Version
	state.PluginPath = filepath.Join(home, target)

	return nil
}

func printJSON(value any) int {
	data, err := json.Marshal(value)
	if err != nil {
		return 1
	}

	_, _ = fmt.Fprintln(os.Stdout, string(data))

	return 0
}
