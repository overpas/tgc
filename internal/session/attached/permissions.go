package attached

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/overpas/tgc/internal/ipc"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/wire"
)

const (
	askPath        = "/ask"
	askRoute       = "POST " + askPath
	askHost        = "http://tgc"
	askMargin      = time.Minute
	askLimit       = askTimeout*time.Second - askMargin
	allowBehavior  = "allow"
	denyBehavior   = "deny"
	askConnectWait = 500 * time.Millisecond
	toolQuestion   = "AskUserQuestion"
	toolPlan       = "ExitPlanMode"
	emptyInput     = "{}"
	refusalFrame   = "The user doesn't want to proceed with this tool use. The tool use was " +
		"rejected (eg. if it was a file edit, the new_string was NOT written to the file). " +
		"To tell you how to proceed, the user said:\n"
)

var errUnknownRequest = errors.New("the request is not open")

type verdictKind int

const (
	verdictNone verdictKind = iota
	verdictAllow
	verdictRefuse
)

type verdict struct {
	kind   verdictKind
	reason string
	input  json.RawMessage
	stop   bool
}

type waitingRequest struct {
	base   Event
	input  json.RawMessage
	answer chan verdict
}

type waitingRequests struct {
	mutex sync.Mutex
	open  map[string]*waitingRequest
	limit time.Duration
}

func newWaitingRequests() *waitingRequests {
	return &waitingRequests{mutex: sync.Mutex{}, open: map[string]*waitingRequest{}, limit: askLimit}
}

func (w *waitingRequests) add(id string, request *waitingRequest) {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	w.open[id] = request
}

func (w *waitingRequests) take(requestID string) *waitingRequest {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	request := w.open[requestID]

	delete(w.open, requestID)

	return request
}

func (w *waitingRequests) takeOnly(requestID string, only EventKind) *waitingRequest {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	request := w.open[requestID]
	if request == nil || only != EventNone && request.base.Kind != only {
		return nil
	}

	delete(w.open, requestID)

	return request
}

func (w *waitingRequests) takeAll() []*waitingRequest {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	taken := make([]*waitingRequest, 0, len(w.open))

	for id, request := range w.open {
		taken = append(taken, request)

		delete(w.open, id)
	}

	return taken
}

func (d *Driver) Allow(requestID string) error {
	return d.settle(requestID, EventRequest, func(json.RawMessage) verdict {
		return verdict{kind: verdictAllow, reason: "", input: nil, stop: false}
	})
}

func (d *Driver) Refuse(requestID, reason string) error {
	return d.settle(requestID, EventRequest, func(json.RawMessage) verdict {
		return verdict{kind: verdictRefuse, reason: reason, input: nil, stop: false}
	})
}

func (d *Driver) Release(requestID string) error {
	return d.settle(requestID, EventNone, func(json.RawMessage) verdict {
		return verdict{kind: verdictNone, reason: "", input: nil, stop: false}
	})
}

func (d *Driver) Answer(requestID string, answers [][]string) error {
	return d.settle(requestID, EventQuestion, func(input json.RawMessage) verdict {
		return verdict{
			kind: verdictAllow, reason: "", input: answeredInput(input, answers), stop: false,
		}
	})
}

func (d *Driver) Approve(requestID string) error {
	return d.settle(requestID, EventPlan, func(input json.RawMessage) verdict {
		return verdict{kind: verdictAllow, reason: "", input: input, stop: false}
	})
}

func (d *Driver) Revise(requestID, text string, stop bool) error {
	return d.settle(requestID, EventPlan, func(json.RawMessage) verdict {
		return verdict{kind: verdictRefuse, reason: refusalFrame + text, input: nil, stop: stop}
	})
}

func (d *Driver) settle(
	requestID string, only EventKind, build func(input json.RawMessage) verdict,
) error {
	request := d.requests.takeOnly(requestID, only)
	if request == nil {
		return errUnknownRequest
	}

	request.answer <- build(request.input)

	return nil
}

func answeredInput(input json.RawMessage, answers [][]string) json.RawMessage {
	updated := map[string]any{}

	_ = json.Unmarshal(input, &updated)

	parsed, err := wire.Parse(input)
	if err != nil {
		return input
	}

	given := map[string]any{}

	for index, question := range owned.ParseQuestions(parsed) {
		if index < len(answers) {
			given[question.Text] = strings.Join(answers[index], ", ")
		}
	}

	updated["answers"] = given

	data, err := json.Marshal(updated)
	if err != nil {
		return input
	}

	return data
}

func (d *Driver) releaseRequests() {
	for _, request := range d.requests.takeAll() {
		request.answer <- verdict{kind: verdictNone, reason: "", input: nil, stop: false}
	}
}

type decisionBody struct {
	Behavior     string          `json:"behavior"`
	Message      string          `json:"message,omitempty"`
	UpdatedInput json.RawMessage `json:"updatedInput,omitempty"`
	Interrupt    bool            `json:"interrupt,omitempty"`
}

type permissionOutput struct {
	HookEventName string       `json:"hookEventName"`
	Decision      decisionBody `json:"decision"`
}

type permissionAnswer struct {
	HookSpecificOutput permissionOutput `json:"hookSpecificOutput"`
}

func (v verdict) body() []byte {
	decision := decisionBody{
		Behavior: allowBehavior, Message: "", UpdatedInput: v.input, Interrupt: false,
	}
	if v.kind == verdictRefuse {
		decision = decisionBody{
			Behavior: denyBehavior, Message: v.reason, UpdatedInput: nil, Interrupt: v.stop,
		}
	}

	data, err := json.Marshal(permissionAnswer{
		HookSpecificOutput: permissionOutput{HookEventName: hookPermission, Decision: decision},
	})
	if err != nil {
		return nil
	}

	return data
}

func (d *Driver) requestEvent(ctx context.Context, data []byte) (Event, json.RawMessage, bool) {
	var (
		none    Event
		noInput json.RawMessage
	)

	wrapped, payload, valid := unwrap(data)
	if !valid || payload.Key("hook_event_name").Text() != hookPermission {
		return none, noInput, false
	}

	tool := payload.Key("tool_name").Text()
	if tool == "" {
		return none, noInput, false
	}

	base, _, ok := d.deskEvent(ctx, wrapped.PID, payload)
	if !ok {
		return none, noInput, false
	}

	input := payload.Key("tool_input")

	base.Step = Step{Tool: tool, Detail: ""}
	base.InputKey = inputKey(payload)

	base, shown := askEvent(base, tool, input)

	return base, rawInput(input), shown
}

func askEvent(base Event, tool string, input wire.Node) (Event, bool) {
	switch tool {
	case toolQuestion:
		questions := owned.ParseQuestions(input)

		base.Kind = EventQuestion
		base.Dialog = &Dialog{Questions: questions, Answers: nil, Plan: false, Mode: ""}

		return base, len(questions) > 0
	case toolPlan:
		base.Kind = EventPlan
		base.Text = input.Key("plan").Text()

		return base, true
	}

	base.Kind = EventRequest
	base.Text = owned.Summarize(input, input.Key("description").Text())

	return base, true
}

func rawInput(input wire.Node) json.RawMessage {
	if !input.Exists() {
		return json.RawMessage(emptyInput)
	}

	data, err := json.Marshal(input.Raw())
	if err != nil {
		return json.RawMessage(emptyInput)
	}

	return data
}

func (d *Driver) askHandler(emit func(Event)) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		data, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, ipc.MaxEvent))
		if err != nil {
			writer.WriteHeader(http.StatusNoContent)

			return
		}

		event, input, ok := d.requestEvent(request.Context(), data)
		if !ok {
			writer.WriteHeader(http.StatusNoContent)

			return
		}

		event.RequestID = rand.Text()[:idLength]
		waiting := &waitingRequest{base: event, input: input, answer: make(chan verdict, 1)}

		d.requests.add(event.RequestID, waiting)
		emit(event)

		d.awaitAnswer(writer, request, waiting, emit)
	})
}

func (d *Driver) awaitAnswer(
	writer http.ResponseWriter, request *http.Request, waiting *waitingRequest, emit func(Event),
) {
	expiry := time.NewTimer(d.requests.limit)
	defer expiry.Stop()

	requestID := waiting.base.RequestID

	select {
	case given := <-waiting.answer:
		writeVerdict(writer, given)
	case <-request.Context().Done():
		if d.requests.take(requestID) != nil {
			emit(endedRequest(waiting.base, EventRequestGone))
		}
	case <-expiry.C:
		if d.requests.take(requestID) != nil {
			emit(endedRequest(waiting.base, EventRequestExpired))
			writer.WriteHeader(http.StatusNoContent)

			return
		}

		writeVerdict(writer, <-waiting.answer)
	}
}

func endedRequest(base Event, kind EventKind) Event {
	base.Kind = kind

	return base
}

func writeVerdict(writer http.ResponseWriter, given verdict) {
	if given.kind == verdictNone {
		writer.WriteHeader(http.StatusNoContent)

		return
	}

	writer.Header().Set("Content-Type", "application/json")

	_, _ = writer.Write(given.body())
}

func Ask(ctx context.Context, socketPath string, wrapped []byte) ([]byte, error) {
	transport := new(http.Transport)
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer

		dialer.Timeout = askConnectWait

		return dialer.DialContext(ctx, "unix", socketPath)
	}

	defer transport.CloseIdleConnections()

	request, err := http.NewRequestWithContext(
		ctx, http.MethodPost, askHost+askPath, bytes.NewReader(wrapped),
	)
	if err != nil {
		return nil, fmt.Errorf("build the request: %w", err)
	}

	client := new(http.Client)
	client.Transport = transport

	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("send the request: %w", err)
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return nil, nil
	}

	answer, err := io.ReadAll(io.LimitReader(response.Body, ipc.MaxEvent))
	if err != nil {
		return nil, fmt.Errorf("read the answer: %w", err)
	}

	return answer, nil
}
