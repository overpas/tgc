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
	question  *pendingQuestion
	plan      *pendingPlan
}

func (l *loop) releaseRequest(requestID string) {
	if l.options.DeskRelease == nil {
		return
	}

	_ = l.options.DeskRelease(requestID)
}

func (l *loop) releaseUnseen(event attached.Event) {
	if isAsk(event) {
		l.releaseRequest(event.RequestID)
	}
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
		inputKey: event.InputKey, receipt: receipt, question: nil, plan: nil,
	}

	l.showDeskProgress(desk)
}

func (l *loop) tapDeskRequest(
	ctx context.Context, callback bot.Callback, request *deskRequest, allow bool,
) {
	if l.options.DeskAllow == nil || l.options.DeskRefuse == nil {
		l.answer(ctx, callback.ID, noLongerOpenText)

		return
	}

	verdict, reason := verdictOf(allow)

	var err error

	if allow {
		err = l.options.DeskAllow(request.requestID)
	} else {
		err = l.options.DeskRefuse(request.requestID, reason)
	}

	if err != nil {
		l.answer(ctx, callback.ID, noLongerOpenText)

		return
	}

	l.answer(ctx, callback.ID, verdict)
	l.closeDeskRequest(request, verdict, false)
	l.settleDeskWait(request.deskKey, false)
}

func (r *deskRequest) outcomeOf(outcome string) string {
	if outcome != answeredAtDeskText {
		return outcome
	}

	switch {
	case r.question != nil:
		return closedAtDeskText
	case r.plan != nil:
		return notApprovedAtDeskText
	}

	return outcome
}

func (l *loop) closeDeskRequest(request *deskRequest, outcome string, release bool) {
	delete(l.desks.requests, request.key)

	switch {
	case request.question != nil:
		l.closeQuestion(request.question, request.outcomeOf(outcome), request.question.index)
	case request.plan != nil:
		l.settlePlan(request.plan, request.outcomeOf(outcome))
	default:
		l.noteRequest(request.receipt, outcome)
	}

	if release {
		l.releaseRequest(request.requestID)
	}
}

func (l *loop) settleDeskWait(deskKey string, waitsAtDesk bool) {
	desk := l.desks.sessions[deskKey]
	if desk == nil || l.hasOpenRequests(desk) {
		return
	}

	desk.waiting = waitsAtDesk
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

func (l *loop) deskRequestEnded(desk *deskSession, requestID, outcome string, waitsAtDesk bool) {
	for _, request := range l.requestsOf(desk.key) {
		if request.requestID != requestID {
			continue
		}

		l.closeDeskRequest(request, outcome, false)
		l.settleDeskWait(desk.key, waitsAtDesk)

		return
	}
}

func (l *loop) deskFinished(desk *deskSession, event attached.Event) {
	if event.Dialog != nil && l.deskAskFinished(desk, event.Dialog) {
		return
	}

	inputKey := event.InputKey

	for _, request := range l.requestsOf(desk.key) {
		if inputKey != "" && request.inputKey == inputKey {
			l.closeDeskRequest(request, answeredAtDeskText, true)
			l.settleDeskWait(desk.key, false)

			return
		}
	}
}

func (l *loop) discardDeskRequests(match func(topic topicKey) bool) {
	for key, request := range maps.All(l.desks.requests) {
		if match(request.topic) {
			delete(l.desks.requests, key)
			delete(l.questions, key)
			delete(l.plans, key)

			l.releaseRequest(request.requestID)
		}
	}

	l.discardApprovedPlans(match)
}
