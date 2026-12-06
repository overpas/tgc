package owned

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/overpas/tgc/internal/wire"
)

const (
	typeKey      = "type"
	stopWait     = 5 * time.Second
	eventBuffer  = 64
	summaryLimit = 500
)

type EventKind int

const (
	EventResult EventKind = iota
	EventPermission
	EventEnded
	EventStep
	EventText
)

type Step struct {
	Tool   string
	Detail string
}

type Request struct {
	ID      string
	Tool    string
	Summary string
}

type Event struct {
	Kind    EventKind
	Text    string
	Failed  bool
	Request Request
	Step    Step
}

var errUnknownRequest = errors.New("no such permission request")

type Session struct {
	id      string
	folder  string
	stdin   io.WriteCloser
	events  chan Event
	quit    chan struct{}
	done    chan struct{}
	kill    func()
	mutex   sync.Mutex
	inputs  map[string]any
	stopped sync.Once
}

func newSession(
	id, folder string, stdin io.WriteCloser, stdout io.Reader, wait func() error, kill func(),
) (*Session, error) {
	session := &Session{
		id:      id,
		folder:  folder,
		stdin:   stdin,
		events:  make(chan Event, eventBuffer),
		quit:    make(chan struct{}),
		done:    make(chan struct{}),
		kill:    kill,
		mutex:   sync.Mutex{},
		inputs:  map[string]any{},
		stopped: sync.Once{},
	}

	err := session.write(map[string]any{
		typeKey:      "control_request",
		"request_id": "req_init",
		"request":    map[string]any{"subtype": "initialize", "hooks": nil},
	})
	if err != nil {
		return nil, err
	}

	go session.read(stdout, wait)

	return session, nil
}

func (s *Session) ResumeCommand() string {
	quoted := "'" + strings.ReplaceAll(s.folder, "'", `'\''`) + "'"

	return "cd " + quoted + " && claude --resume " + s.id
}

func (s *Session) Events() <-chan Event {
	return s.events
}

func (s *Session) Send(text string) error {
	return s.write(map[string]any{
		typeKey:   "user",
		"message": map[string]any{"role": "user", "content": text},
	})
}

func (s *Session) Allow(requestID string) error {
	return s.answer(requestID, true, "")
}

func (s *Session) Refuse(requestID, message string) error {
	return s.answer(requestID, false, message)
}

func (s *Session) Stop() {
	s.stopped.Do(func() {
		close(s.quit)

		s.mutex.Lock()
		_ = s.stdin.Close()
		s.mutex.Unlock()

		select {
		case <-s.done:
		case <-time.After(stopWait):
			s.kill()
			<-s.done
		}
	})
}

func (s *Session) answer(requestID string, allow bool, message string) error {
	s.mutex.Lock()
	input, found := s.inputs[requestID]
	delete(s.inputs, requestID)
	s.mutex.Unlock()

	if !found {
		return fmt.Errorf("%w: %s", errUnknownRequest, requestID)
	}

	body := map[string]any{"behavior": "deny", "message": message}
	if allow {
		body = map[string]any{"behavior": "allow", "updatedInput": input}
	}

	return s.write(map[string]any{
		typeKey: "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": requestID,
			"response":   body,
		},
	})
}

func (s *Session) write(message map[string]any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("encode a line for the session: %w", err)
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	_, err = s.stdin.Write(append(data, '\n'))
	if err != nil {
		return fmt.Errorf("write to the session: %w", err)
	}

	return nil
}

func (s *Session) read(stdout io.Reader, wait func() error) {
	defer close(s.done)
	defer close(s.events)

	reader := bufio.NewReader(stdout)

	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			s.handle(line)
		}

		if err != nil {
			break
		}
	}

	_ = wait()

	select {
	case <-s.quit:
	default:
		s.emit(newEvent(EventEnded))
	}
}

func (s *Session) handle(line []byte) {
	node, err := wire.Parse(line)
	if err != nil {
		return
	}

	switch node.Key(typeKey).Text() {
	case "result":
		s.emit(resultEvent(node))
	case "assistant":
		s.handleAssistant(node)
	case "control_request":
		request := node.Key("request")
		if request.Key("subtype").Text() != "can_use_tool" {
			return
		}

		requestID := node.Key("request_id").Text()

		s.mutex.Lock()
		s.inputs[requestID] = request.Key("input").Raw()
		s.mutex.Unlock()

		event := newEvent(EventPermission)
		event.Request = Request{
			ID:      requestID,
			Tool:    request.Key("tool_name").Text(),
			Summary: summarize(request),
		}

		s.emit(event)
	}
}

func (s *Session) handleAssistant(node wire.Node) {
	if node.Key("parent_tool_use_id").Text() != "" {
		return
	}

	for _, block := range node.Path("message", "content").List() {
		switch block.Key(typeKey).Text() {
		case "text":
			text := block.Key("text").Text()
			if strings.TrimSpace(text) == "" {
				continue
			}

			event := newEvent(EventText)
			event.Text = text

			s.emit(event)
		case "tool_use":
			event := newEvent(EventStep)
			event.Step = Step{
				Tool:   block.Key("name").Text(),
				Detail: s.stepDetail(block.Key("input")),
			}

			s.emit(event)
		}
	}
}

func (s *Session) stepDetail(input wire.Node) string {
	key, text := mainInput(input)
	text = cutSummary(text)

	if key == "file_path" || key == "path" {
		return s.relative(text)
	}

	return text
}

func (s *Session) relative(text string) string {
	if !filepath.IsAbs(text) {
		return text
	}

	rel, err := filepath.Rel(s.folder, text)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return text
	}

	return rel
}

func (s *Session) emit(event Event) {
	select {
	case s.events <- event:
	case <-s.quit:
	}
}

func resultEvent(node wire.Node) Event {
	failed := node.Key("is_error").Bool()
	text := node.Key("result").Text()

	if failed && text == "" {
		items := node.Key("errors").List()

		parts := make([]string, 0, len(items)+1)
		parts = append(parts, "The turn ended with "+node.Key("subtype").Text())

		for _, item := range items {
			parts = append(parts, item.Text())
		}

		text = strings.Join(parts, ": ")
	}

	event := newEvent(EventResult)
	event.Text = text
	event.Failed = failed

	return event
}

func newEvent(kind EventKind) Event {
	return Event{
		Kind: kind, Text: "", Failed: false, Request: Request{ID: "", Tool: "", Summary: ""},
		Step: Step{Tool: "", Detail: ""},
	}
}

func mainInput(input wire.Node) (string, string) {
	for _, key := range []string{"command", "file_path", "path", "url", "pattern"} {
		if text := input.Key(key).Text(); text != "" {
			return key, text
		}
	}

	return "", ""
}

func summarize(request wire.Node) string {
	input := request.Key("input")

	if _, text := mainInput(input); text != "" {
		return cutSummary(text)
	}

	if description := request.Key("description").Text(); description != "" {
		return cutSummary(description)
	}

	data, err := json.Marshal(input.Raw())
	if err != nil {
		return ""
	}

	return cutSummary(string(data))
}

func cutSummary(text string) string {
	if len(text) <= summaryLimit {
		return text
	}

	cut := summaryLimit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}

	return text[:cut]
}
