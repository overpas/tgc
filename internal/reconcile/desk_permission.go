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

type deskEnd int

const (
	endAtDesk deskEnd = iota
	endSession
	endStopped
	endExpired
)

type requestKind int

const (
	kindPermission requestKind = iota
	kindQuestion
	kindPlan
)

func (e deskEnd) text(kind requestKind) string {
	switch e {
	case endSession:
		return sessionEndedOutcome
	case endStopped:
		return tgcStoppedText
	case endExpired:
		return notAnsweredInTimeText
	case endAtDesk:
	}

	switch kind {
	case kindQuestion:
		return closedAtDeskText
	case kindPlan:
		return notApprovedAtDeskText
	case kindPermission:
	}

	return answeredAtDeskText
}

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
	if isRequestEvent(event) {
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
	return len(l.requestsOf(desk.key)) > 0 || oldestQuestion(l.questions, desk) != nil ||
		oldestPlan(l.plans, desk) != nil
}

func (l *loop) deskPermission(desk *deskSession, event attached.Event) {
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

func (l *loop) closeDeskRequest(request *deskRequest, outcome string, release bool) {
	delete(l.desks.requests, request.key)

	l.noteRequest(request.receipt, outcome)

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

func (l *loop) closeDeskRequests(desk *deskSession, end deskEnd) {
	for _, request := range l.requestsOf(desk.key) {
		l.closeDeskRequest(request, end.text(kindPermission), true)
	}

	for _, asked := range l.deskQuestions(desk) {
		l.closeQuestion(asked, end.text(kindQuestion), asked.index)
		l.releaseRequest(asked.requestID)
	}

	for _, asked := range l.deskPlans(desk) {
		l.settlePlan(asked, end.text(kindPlan))
		l.releaseRequest(asked.requestID)
	}

	for _, asked := range l.approvedPlans(desk) {
		l.settleApproved(asked, approvalNote(approvedPrefix, ""))
	}
}

func (l *loop) closeAllDeskRequests(end deskEnd) {
	for _, desk := range l.desks.sessions {
		l.closeDeskRequests(desk, end)
	}
}

func (l *loop) deskRequestEnded(
	desk *deskSession, requestID string, end deskEnd, waitsAtDesk bool,
) {
	if l.endDeskRequest(desk, requestID, end) {
		l.settleDeskWait(desk.key, waitsAtDesk)
	}
}

func (l *loop) endDeskRequest(desk *deskSession, requestID string, end deskEnd) bool {
	for _, request := range l.requestsOf(desk.key) {
		if request.requestID == requestID {
			l.closeDeskRequest(request, end.text(kindPermission), false)

			return true
		}
	}

	for _, asked := range l.deskQuestions(desk) {
		if asked.requestID == requestID {
			l.closeQuestion(asked, end.text(kindQuestion), asked.index)

			return true
		}
	}

	for _, asked := range l.deskPlans(desk) {
		if asked.requestID == requestID {
			l.settlePlan(asked, end.text(kindPlan))

			return true
		}
	}

	return false
}

func (l *loop) deskFinished(desk *deskSession, event attached.Event) {
	if event.Finished != nil && l.deskDialogFinished(desk, event.Finished) {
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

			l.releaseRequest(request.requestID)
		}
	}

	for _, desk := range maps.All(l.desks.sessions) {
		if match(desk.topic) {
			l.discardDialogs(desk)
		}
	}
}
