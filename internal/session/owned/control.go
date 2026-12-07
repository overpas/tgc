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
	startID      = "req_init"
	typeControl  = "control_request"
	behaviorKey  = "behavior"
	keySubtype   = "subtype"
	keyRequest   = "request"
	keyResponse  = "response"
	keyRequestID = "request_id"
	subtypeErr   = "error"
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

func (s *Session) awaitStart() error {
	var answer reply

	select {
	case answer = <-s.start:
	case <-time.After(startWait):
		return errNoAnswer
	case <-s.done:
		return errSessionEnded
	}

	if answer.failure != "" {
		return refusal(answer.failure)
	}

	s.loadStart(answer.body)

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
	answer := make(chan reply, 1)
	callID := s.nextCallID()

	s.mutex.Lock()
	s.replies[callID] = pending{answer: answer, apply: apply}
	s.mutex.Unlock()

	err := s.write(map[string]any{typeKey: typeControl, keyRequestID: callID, keyRequest: request})
	if err != nil {
		s.forget(callID)

		return wire.Node{}, err
	}

	select {
	case received := <-answer:
		if received.failure != "" {
			return wire.Node{}, refusal(received.failure)
		}

		return received.body, nil
	case <-time.After(controlWait):
		return wire.Node{}, errNoAnswer
	case <-s.done:
		return wire.Node{}, errSessionEnded
	}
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

	if response.Key(keySubtype).Text() == subtypeErr {
		received.failure = response.Key(subtypeErr).Text()
		if received.failure == "" {
			received.failure = "Claude Code refused the request."
		}
	} else if waiting.apply != nil {
		waiting.apply(received.body)
	}

	waiting.answer <- received
}
