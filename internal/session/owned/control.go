package owned

import (
	"errors"
	"strconv"
	"time"

	"github.com/overpas/tgc/internal/wire"
)

const (
	startWait    = 30 * time.Second
	controlWait  = 10 * time.Second
	typeControl  = "control_request"
	behaviorKey  = "behavior"
	keySubtype   = "subtype"
	keyRequest   = "request"
	keyResponse  = "response"
	keyRequestID = "request_id"
	subtypeError = "error"
	keyError     = "error"
)

type refusal string

func (r refusal) Error() string {
	return string(r)
}

var (
	errNoAnswer     = errors.New("the session did not answer in time, so the result is unknown")
	errSessionEnded = errors.New("the session ended")
)

type reply struct {
	failure string
	body    wire.Node
}

type pending struct {
	answer chan reply
	apply  func(wire.Node)
}

func (s *Session) initialize() error {
	request := map[string]any{keySubtype: "initialize", "hooks": nil}
	if len(s.servedTools()) > 0 {
		request["sdkMcpServers"] = []string{toolServerName}
	}

	_, err := s.callWithin(request, s.loadStart, startWait)
	if err != nil {
		return err
	}

	_ = s.refreshSettings()

	return nil
}

func (s *Session) nextCallID() string {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.calls++

	return "req_" + strconv.Itoa(s.calls)
}

func (s *Session) call(request map[string]any, apply func(wire.Node)) (wire.Node, error) {
	return s.callWithin(request, apply, controlWait)
}

func (s *Session) callWithin(
	request map[string]any, apply func(wire.Node), wait time.Duration,
) (wire.Node, error) {
	answer := make(chan reply, 1)

	err := s.sendRequest(request, pending{answer: answer, apply: apply})
	if err != nil {
		return wire.Node{}, err
	}

	select {
	case received := <-answer:
		if received.failure != "" {
			return wire.Node{}, refusal(received.failure)
		}

		return received.body, nil
	case <-time.After(wait):
		return wire.Node{}, errNoAnswer
	case <-s.done:
		return wire.Node{}, errSessionEnded
	}
}

func (s *Session) requestWithoutWait(request map[string]any, apply func(wire.Node)) error {
	return s.sendRequest(request, pending{answer: make(chan reply, 1), apply: apply})
}

func (s *Session) sendRequest(request map[string]any, waiting pending) error {
	callID := s.nextCallID()

	s.mutex.Lock()
	s.replies[callID] = waiting
	s.mutex.Unlock()

	err := s.write(map[string]any{typeKey: typeControl, keyRequestID: callID, keyRequest: request})
	if err != nil {
		s.forget(callID)

		return err
	}

	return nil
}

func (s *Session) forget(id string) {
	s.mutex.Lock()
	delete(s.replies, id)
	s.mutex.Unlock()
}

func (s *Session) handleControlResponse(node wire.Node) {
	response := node.Key(keyResponse)
	id := response.Key(keyRequestID).Text()

	s.mutex.Lock()
	waiting, found := s.replies[id]
	delete(s.replies, id)
	s.mutex.Unlock()

	if !found {
		return
	}

	received := reply{failure: "", body: response.Key(keyResponse)}

	if response.Key(keySubtype).Text() == subtypeError {
		received.failure = response.Key(keyError).Text()
		if received.failure == "" {
			received.failure = "Claude Code refused the request."
		}
	} else if waiting.apply != nil {
		waiting.apply(received.body)
	}

	waiting.answer <- received
}
