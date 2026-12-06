package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	slowDelay    = 1500 * time.Millisecond
	gapDelay     = 3200 * time.Millisecond
	shortDelay   = 300 * time.Millisecond
	longLines    = 300
	logMode      = 0o600
	exitEarly    = 3
	openTries    = 50
	openWait     = 10 * time.Millisecond
	keyEvent     = "event"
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
)

type fake struct {
	logFile   *os.File
	sessionID string
	writer    *bufio.Writer
	reader    *bufio.Reader
	asked     int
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

	instance := &fake{
		logFile:   logFile,
		sessionID: "",
		writer:    bufio.NewWriter(os.Stdout),
		reader:    bufio.NewReader(os.Stdin),
		asked:     0,
	}

	for index, arg := range os.Args {
		if arg == "--session-id" && index+1 < len(os.Args) {
			instance.sessionID = os.Args[index+1]
		}
	}

	folder, _ := os.Getwd()
	instance.record(map[string]any{keyEvent: "args", "args": os.Args[1:], "cwd": folder})

	os.Exit(instance.serve())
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

func (f *fake) next() (map[string]any, bool) {
	for {
		line, err := f.reader.ReadBytes('\n')
		if len(line) > 0 {
			var message map[string]any
			if json.Unmarshal(line, &message) == nil {
				return message, true
			}
		}

		if err != nil {
			return nil, false
		}
	}
}

func (f *fake) serve() int {
	initialized := false

	for {
		message, more := f.next()
		if !more {
			f.record(map[string]any{keyEvent: "eof"})

			return 0
		}

		kind, _ := message[keyType].(string)

		switch kind {
		case "control_request":
			request, _ := message["request"].(map[string]any)
			if request[keySubtype] == "initialize" {
				initialized = true

				f.record(map[string]any{keyEvent: "in", keyType: "initialize"})
				f.emit(map[string]any{
					keyType: typeResponse,
					"response": map[string]any{
						keySubtype: "success", "request_id": message["request_id"],
						"response": map[string]any{},
					},
				})
			}
		case "user":
			if !initialized {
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

func (f *fake) turn(message map[string]any) bool {
	body, _ := message["message"].(map[string]any)
	text, _ := body["content"].(string)

	f.record(map[string]any{keyEvent: "in", keyType: "user", keyText: text})
	f.emit(map[string]any{keyType: "system", keySubtype: "init", "session_id": f.sessionID})
	f.emit(map[string]any{keyType: "mystery_event", "payload": 1})

	result := "You said: " + text
	failed := false

	switch {
	case strings.Contains(text, "exit now"):
		return true
	case strings.Contains(text, "slow"):
		time.Sleep(slowDelay)
	case strings.Contains(text, "fail turn"):
		result, failed = "Boom", true
	case strings.Contains(text, "run bash"):
		result = f.askBash()
	case strings.Contains(text, "use tools"):
		result = f.useTools()
	case strings.Contains(text, "rich markdown"):
		result = richMarkdown
	case strings.Contains(text, "long answer"):
		result = longAnswer()
	case strings.Contains(text, "steps then ask"):
		f.step("Read", map[string]any{keyFilePath: f.file("main.go")})
		time.Sleep(gapDelay)
		f.step("Bash", map[string]any{keyCommand: "go test ./..."})
		time.Sleep(shortDelay)

		result = f.askBash()
	case strings.Contains(text, "steps and pause"):
		f.step("Read", map[string]any{keyFilePath: f.file("main.go")})
		time.Sleep(slowDelay)
	}

	subtype := "success"
	if failed {
		subtype = "error_during_execution"
	}

	f.record(map[string]any{keyEvent: "out", keyType: typeResult, keyText: result})
	f.emit(map[string]any{
		keyType: typeResult, keySubtype: subtype, "is_error": failed, "result": result,
		"session_id": f.sessionID,
	})

	return false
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

func (f *fake) file(name string) string {
	folder, _ := os.Getwd()

	return filepath.Join(folder, name)
}

func (f *fake) assistant(parent any, blocks ...map[string]any) {
	f.emit(map[string]any{
		keyType: "assistant", "parent_tool_use_id": parent,
		"message": map[string]any{"role": "assistant", "content": blocks},
	})
}

func (f *fake) step(name string, input map[string]any) {
	f.assistant(nil, map[string]any{
		keyType: typeToolUse, "id": "toolu_" + name, keyName: name, keyInput: input,
	})
}

func (f *fake) useTools() string {
	f.step("Read", map[string]any{keyFilePath: f.file("main.go")})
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
	time.Sleep(shortDelay)

	return "Built it"
}

func (f *fake) askBash() string {
	f.asked++

	input := map[string]any{
		keyCommand: fmt.Sprintf("touch /tmp/fakeclaude-file-%d", f.asked), "description": "Make a file",
	}

	f.emit(map[string]any{
		keyType: "control_request", "request_id": "perm-1",
		"request": map[string]any{
			keySubtype: "can_use_tool", "tool_name": "Bash", keyInput: input,
			"description": "Make a file", "tool_use_id": "toolu_1",
		},
	})

	for {
		answer, more := f.next()
		if !more {
			return "no answer"
		}

		if answer[keyType] != typeResponse {
			continue
		}

		response, _ := answer["response"].(map[string]any)
		decision, _ := response["response"].(map[string]any)
		behavior, _ := decision["behavior"].(string)

		updated, marshalErr := json.Marshal(decision["updatedInput"])
		if marshalErr != nil {
			return "no answer"
		}

		reason, _ := decision["message"].(string)

		f.record(map[string]any{
			keyEvent: "in", keyType: typeResponse, "behavior": behavior,
			"updatedInput": string(updated), "message": reason,
		})

		return "Permission " + behavior + " " + reason + string(updated)
	}
}
