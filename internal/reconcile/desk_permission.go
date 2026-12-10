package reconcile

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
)

const (
	answeredAtDeskText    = "Answered at the desk."
	notAnsweredInTimeText = "Not answered here in time. Answer at the desk."
)

type deskRequest struct {
	key       string
	order     int
	requestID string
	deskKey   string
	topic     topicKey
	inputKey  string
	receipt   *bot.Receipt
}

func (l *loop) releaseRequest(requestID string) {
	if l.options.DeskRelease == nil {
		return
	}

	_ = l.options.DeskRelease(requestID)
}

func (l *loop) releaseUnseen(event attached.Event) {
	if event.Kind == attached.EventRequest {
		l.releaseRequest(event.RequestID)
	}
}

func isPrompt(event attached.Event) bool {
	return event.Kind == attached.EventPrompt
}

func (l *loop) skipToFirstPrompt(events []attached.Event) []attached.Event {
	index := slices.IndexFunc(events, isPrompt)
	if index < 0 {
		index = len(events)
	}

	for _, skipped := range events[:index] {
		l.releaseUnseen(skipped)
	}

	return events[index:]
}

func (l *loop) requestsOf(deskKey string) []*deskRequest {
	var found []*deskRequest

	for _, request := range l.desks.requests {
		if request.deskKey == deskKey {
			found = append(found, request)
		}
	}

	slices.SortFunc(found, func(first, second *deskRequest) int { return first.order - second.order })

	return found
}

func (l *loop) hasOpenRequests(desk *deskSession) bool {
	return len(l.requestsOf(desk.key)) > 0
}

func (l *loop) deskWaiting(desk *deskSession) bool {
	return desk.waiting || l.hasOpenRequests(desk)
}

func (l *loop) deskProgressState(desk *deskSession) bot.ProgressState {
	switch {
	case l.hasOpenRequests(desk):
		return bot.ProgressWaitsForYou
	case desk.waiting:
		return bot.ProgressWaitsAtDesk
	}

	return bot.ProgressWorking
}

func (l *loop) showDeskProgress(desk *deskSession) {
	if desk.turn != nil {
		l.showProgress(desk.turn, desk.topic, l.deskProgressState(desk))
	}
}

func (l *loop) deskAsks(desk *deskSession, event attached.Event) {
	desk.ensureTurn()

	key, order := l.newButtonKey()

	receipt, err := l.sends.Send(permissionOutgoing(desk.topic, event.Step.Tool, event.Text, key))
	if err != nil {
		l.reportf("Cannot send a permission request: %v", err)
		l.releaseRequest(event.RequestID)

		return
	}

	l.desks.requests[key] = &deskRequest{
		key: key, order: order, requestID: event.RequestID, deskKey: desk.key, topic: desk.topic,
		inputKey: event.InputKey, receipt: receipt,
	}

	l.showDeskProgress(desk)
}

func (l *loop) tapDeskRequest(
	ctx context.Context, callback bot.Callback, request *deskRequest, allow bool,
) {
	verdict, reason := verdictOf(allow)

	if l.options.DeskAnswer == nil {
		l.answer(ctx, callback.ID, noLongerOpenText)

		return
	}

	err := l.options.DeskAnswer(request.requestID, allow, reason)
	if err != nil {
		l.answer(ctx, callback.ID, noLongerOpenText)

		return
	}

	l.answer(ctx, callback.ID, verdict)
	l.closeDeskRequest(request, verdict, false)
	l.resumeWorking(request.deskKey)
}

func (l *loop) closeDeskRequest(request *deskRequest, outcome string, release bool) {
	delete(l.desks.requests, request.key)

	l.noteRequest(request.receipt, outcome)

	if release {
		l.releaseRequest(request.requestID)
	}
}

func (l *loop) resumeWorking(deskKey string) {
	desk := l.desks.sessions[deskKey]
	if desk == nil || l.hasOpenRequests(desk) {
		return
	}

	desk.waiting = false
	desk.changed = time.Now()

	l.showDeskProgress(desk)
}

func (l *loop) keepWaitingAtDesk(deskKey string) {
	desk := l.desks.sessions[deskKey]
	if desk == nil || l.hasOpenRequests(desk) {
		return
	}

	desk.waiting = true
	desk.changed = time.Now()

	l.showDeskProgress(desk)
}

func (l *loop) closeDeskRequests(desk *deskSession, outcome string) {
	for _, request := range l.requestsOf(desk.key) {
		l.closeDeskRequest(request, outcome, true)
	}
}

func (l *loop) closeAllDeskRequests(outcome string) {
	for _, desk := range l.desks.sessions {
		l.closeDeskRequests(desk, outcome)
	}
}

func (l *loop) deskRequestEnded(requestID, outcome string, stillWaiting bool) {
	for _, request := range l.desks.requests {
		if request.requestID != requestID {
			continue
		}

		l.closeDeskRequest(request, outcome, false)

		if stillWaiting {
			l.keepWaitingAtDesk(request.deskKey)
		} else {
			l.resumeWorking(request.deskKey)
		}

		return
	}
}

func (l *loop) deskFinished(desk *deskSession, inputKey string) {
	for _, request := range l.requestsOf(desk.key) {
		if inputKey != "" && request.inputKey == inputKey {
			l.closeDeskRequest(request, answeredAtDeskText, true)
			l.resumeWorking(desk.key)

			return
		}
	}
}

func (l *loop) discardDeskRequests(match func(topic topicKey) bool) {
	for key, request := range maps.All(l.desks.requests) {
		if match(request.topic) {
			delete(l.desks.requests, key)

			l.releaseRequest(request.requestID)
		}
	}
}
