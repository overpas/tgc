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
	logMode      = 0o600
	exitEarly    = 3
	openTries    = 50
	openWait     = 10 * time.Millisecond
	keyEvent     = "event"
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

	f.record(map[string]any{keyEvent: "in", keyType: "user", "text": text})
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
	}

	subtype := "success"
	if failed {
		subtype = "error_during_execution"
	}

	f.record(map[string]any{keyEvent: "out", keyType: typeResult, "text": result})
	f.emit(map[string]any{
		keyType: typeResult, keySubtype: subtype, "is_error": failed, "result": result,
		"session_id": f.sessionID,
	})

	return false
}

func (f *fake) askBash() string {
	f.asked++

	input := map[string]any{
		"command": fmt.Sprintf("touch /tmp/fakeclaude-file-%d", f.asked), "description": "Make a file",
	}

	f.emit(map[string]any{
		keyType: "control_request", "request_id": "perm-1",
		"request": map[string]any{
			keySubtype: "can_use_tool", "tool_name": "Bash", "input": input,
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
