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
	"sync"
	"time"

	"github.com/overpas/tgc/internal/ipc"
	"github.com/overpas/tgc/internal/session/owned"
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
}

type waitingRequest struct {
	base   Event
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
	return d.settle(requestID, verdict{kind: verdictAllow, reason: ""})
}

func (d *Driver) Refuse(requestID, reason string) error {
	return d.settle(requestID, verdict{kind: verdictRefuse, reason: reason})
}

func (d *Driver) Release(requestID string) error {
	return d.settle(requestID, verdict{kind: verdictNone, reason: ""})
}

func (d *Driver) settle(requestID string, given verdict) error {
	request := d.requests.take(requestID)
	if request == nil {
		return errUnknownRequest
	}

	request.answer <- given

	return nil
}

func (d *Driver) releaseRequests() {
	for _, request := range d.requests.takeAll() {
		request.answer <- verdict{kind: verdictNone, reason: ""}
	}
}

type decisionBody struct {
	Behavior string `json:"behavior"`
	Message  string `json:"message,omitempty"`
}

type permissionOutput struct {
	HookEventName string       `json:"hookEventName"`
	Decision      decisionBody `json:"decision"`
}

type permissionAnswer struct {
	HookSpecificOutput permissionOutput `json:"hookSpecificOutput"`
}

func (v verdict) body() []byte {
	decision := decisionBody{Behavior: allowBehavior, Message: ""}
	if v.kind == verdictRefuse {
		decision = decisionBody{Behavior: denyBehavior, Message: v.reason}
	}

	data, err := json.Marshal(permissionAnswer{
		HookSpecificOutput: permissionOutput{HookEventName: hookPermission, Decision: decision},
	})
	if err != nil {
		return nil
	}

	return data
}

func (d *Driver) requestEvent(ctx context.Context, data []byte) (Event, bool) {
	wrapped, payload, valid := unwrap(data)
	if !valid || payload.Key("hook_event_name").Text() != hookPermission {
		return dropped()
	}

	tool := payload.Key("tool_name").Text()
	if tool == "" || staysAtDesk(tool) {
		return dropped()
	}

	base, _, ok := d.deskEvent(ctx, wrapped.PID, payload)
	if !ok {
		return dropped()
	}

	input := payload.Key("tool_input")

	base.Kind = EventRequest
	base.Step = toolStep(payload.Key("cwd").Text(), payload)
	base.InputKey = inputKey(payload)
	base.Text = owned.Summarize(input, input.Key("description").Text())

	return base, true
}

func (d *Driver) askHandler(emit func(Event)) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		data, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, ipc.MaxEvent))
		if err != nil {
			writer.WriteHeader(http.StatusNoContent)

			return
		}

		event, ok := d.requestEvent(request.Context(), data)
		if !ok {
			writer.WriteHeader(http.StatusNoContent)

			return
		}

		event.RequestID = rand.Text()[:idLength]
		waiting := &waitingRequest{base: event, answer: make(chan verdict, 1)}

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
