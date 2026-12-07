package owned

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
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
	planWait     = 2 * time.Second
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
	EventQuestion
	EventPlan
	EventCancel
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

type Option struct {
	Label       string
	Description string
}

type Question struct {
	Header  string
	Text    string
	Options []Option
	Multi   bool
}

type Event struct {
	Kind      EventKind
	Text      string
	Failed    bool
	Stopped   bool
	Request   Request
	Step      Step
	Questions []Question
	ModeLabel string
}

type waiter struct {
	input     any
	questions []string
}

var ErrUnknownRequest = errors.New("no such waiting request")

type Session struct {
	id      string
	folder  string
	stdin   io.WriteCloser
	events  chan Event
	quit    chan struct{}
	done    chan struct{}
	kill    func()
	mutex   sync.Mutex
	waiting map[string]waiter
	stopped sync.Once

	queueMutex  sync.Mutex
	queued      []Event
	finished    bool
	wake        chan struct{}
	replies     map[string]pending
	planExit    chan string
	calls       int
	interrupted bool
	catalog     catalog
}

func newSession(
	id, folder string, stdin io.WriteCloser, stdout io.Reader, wait func() error, kill func(),
) *Session {
	session := &Session{
		id:      id,
		folder:  folder,
		stdin:   stdin,
		events:  make(chan Event, eventBuffer),
		quit:    make(chan struct{}),
		done:    make(chan struct{}),
		kill:    kill,
		mutex:   sync.Mutex{},
		waiting: map[string]waiter{},
		stopped: sync.Once{},

		queueMutex:  sync.Mutex{},
		queued:      nil,
		finished:    false,
		wake:        make(chan struct{}, 1),
		replies:     map[string]pending{},
		planExit:    nil,
		calls:       0,
		interrupted: false,
		catalog:     catalog{models: nil, mode: "", prePlan: "", modelKey: "", effort: ""},
	}

	go session.pump()
	go session.read(stdout, wait)

	return session
}

func (s *Session) ResumeCommand() string {
	quoted := "'" + strings.ReplaceAll(s.folder, "'", `'\''`) + "'"

	return "cd " + quoted + " && claude --resume " + s.id
}

func (s *Session) Events() <-chan Event {
	return s.events
}

func (s *Session) Send(text string) error {
	s.mutex.Lock()
	s.interrupted = false
	s.mutex.Unlock()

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

func (s *Session) ApprovePlan(requestID string) (string, error) {
	exit := make(chan string, 1)

	s.mutex.Lock()
	s.planExit = exit
	s.mutex.Unlock()

	err := s.answer(requestID, true, "")
	if err != nil {
		s.forgetPlanExit()

		return "", err
	}

	select {
	case label := <-exit:
		return label, nil
	case <-time.After(planWait):
	case <-s.done:
	}

	s.forgetPlanExit()

	return "", nil
}

func (s *Session) RevisePlan(requestID, text string) error {
	return s.answer(requestID, false, text)
}

func (s *Session) AnswerQuestion(requestID string, answers [][]string) error {
	s.mutex.Lock()
	found, ok := s.waiting[requestID]
	delete(s.waiting, requestID)
	s.mutex.Unlock()

	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownRequest, requestID)
	}

	updated := map[string]any{}

	if input, isMap := found.input.(map[string]any); isMap {
		maps.Copy(updated, input)
	}

	given := map[string]any{}

	for index, text := range found.questions {
		if index < len(answers) {
			given[text] = strings.Join(answers[index], ", ")
		}
	}

	updated["answers"] = given

	return s.respond(requestID, map[string]any{behaviorKey: "allow", "updatedInput": updated})
}

func (s *Session) Interrupt() error {
	s.mutex.Lock()
	s.interrupted = true
	s.mutex.Unlock()

	return s.write(map[string]any{
		typeKey: typeControl, keyRequestID: s.nextCallID(),
		keyRequest: map[string]any{keySubtype: "interrupt"},
	})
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

func (s *Session) forgetPlanExit() {
	s.mutex.Lock()
	s.planExit = nil
	s.mutex.Unlock()
}

func (s *Session) answer(requestID string, allow bool, message string) error {
	s.mutex.Lock()
	found, ok := s.waiting[requestID]
	delete(s.waiting, requestID)
	s.mutex.Unlock()

	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownRequest, requestID)
	}

	body := map[string]any{behaviorKey: "deny", "message": message}
	if allow {
		body = map[string]any{behaviorKey: "allow", "updatedInput": found.input}
	}

	return s.respond(requestID, body)
}

func (s *Session) respond(requestID string, body map[string]any) error {
	return s.write(map[string]any{
		typeKey: "control_response",
		keyResponse: map[string]any{
			keySubtype:   "success",
			keyRequestID: requestID,
			keyResponse:  body,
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
	defer s.finish()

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
		event := resultEvent(node)

		s.mutex.Lock()
		event.Stopped = event.Failed &&
			(s.interrupted || strings.HasPrefix(node.Key("terminal_reason").Text(), "aborted"))
		s.interrupted = false
		s.mutex.Unlock()

		s.emit(event)
	case "assistant":
		s.handleAssistant(node)
	case "control_request":
		s.handleRequest(node)
	case "control_cancel_request":
		requestID := node.Key(keyRequestID).Text()

		s.mutex.Lock()
		delete(s.waiting, requestID)
		s.mutex.Unlock()

		event := newEvent(EventCancel)
		event.Request.ID = requestID

		s.emit(event)
	case "control_response":
		s.handleControlResponse(node)
	case "system":
		if node.Key(keySubtype).Text() == "status" {
			if mode := node.Key("permissionMode").Text(); mode != "" {
				s.mutex.Lock()
				s.catalog.setMode(mode)

				if s.planExit != nil && mode != modePlan {
					s.planExit <- modeLabel(mode)

					s.planExit = nil
				}

				s.mutex.Unlock()
			}
		}
	}
}

func (s *Session) handleRequest(node wire.Node) {
	request := node.Key(keyRequest)
	if request.Key(keySubtype).Text() != "can_use_tool" {
		return
	}

	requestID := node.Key(keyRequestID).Text()
	input := request.Key("input")
	tool := request.Key("tool_name").Text()

	event := newEvent(EventPermission)
	held := waiter{input: input.Raw(), questions: nil}

	switch tool {
	case "AskUserQuestion":
		event = newEvent(EventQuestion)
		event.Questions = parseQuestions(input)

		for _, question := range event.Questions {
			held.questions = append(held.questions, question.Text)
		}
	case "ExitPlanMode":
		event = newEvent(EventPlan)
		event.Text = input.Key("plan").Text()

		s.mutex.Lock()
		event.ModeLabel = modeLabel(s.catalog.prePlan)
		s.mutex.Unlock()
	default:
		event.Request = Request{ID: "", Tool: tool, Summary: summarize(request)}
	}

	event.Request.ID = requestID

	s.mutex.Lock()
	s.waiting[requestID] = held
	s.mutex.Unlock()

	s.emit(event)
}

func parseQuestions(input wire.Node) []Question {
	items := input.Key("questions").List()
	questions := make([]Question, 0, len(items))

	for _, item := range items {
		listed := item.Key("options").List()
		options := make([]Option, 0, len(listed))

		for _, option := range listed {
			options = append(options, Option{
				Label: option.Key("label").Text(), Description: option.Key("description").Text(),
			})
		}

		questions = append(questions, Question{
			Header: item.Key("header").Text(), Text: item.Key("question").Text(),
			Options: options, Multi: item.Key("multiSelect").Bool(),
		})
	}

	return questions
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
	s.queueMutex.Lock()
	s.queued = append(s.queued, event)
	s.queueMutex.Unlock()

	s.wakePump()
}

func (s *Session) finish() {
	s.queueMutex.Lock()
	s.finished = true
	s.queueMutex.Unlock()

	s.wakePump()
}

func (s *Session) wakePump() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Session) pump() {
	defer close(s.events)

	for {
		s.queueMutex.Lock()
		batch := s.queued
		s.queued = nil
		finished := s.finished
		s.queueMutex.Unlock()

		for _, event := range batch {
			select {
			case s.events <- event:
			case <-s.quit:
				return
			}
		}

		if len(batch) > 0 {
			continue
		}

		if finished {
			return
		}

		select {
		case <-s.wake:
		case <-s.quit:
			return
		}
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
		Kind: kind, Text: "", Failed: false, Stopped: false,
		Request: Request{ID: "", Tool: "", Summary: ""}, Step: Step{Tool: "", Detail: ""},
		Questions: nil, ModeLabel: "",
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
