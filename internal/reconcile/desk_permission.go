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
	tgcStoppedOutcome     = "Not answered: tgc stopped."
	allowedText           = "Allowed."
	refusedText           = "Refused."
)

type deskRequest struct {
	key       string
	order     int
	requestID string
	deskKey   string
	topic     topicKey
	tool      string
	detail    string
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

func (l *loop) skipToFirstPrompt(events []attached.Event) []attached.Event {
	kept := fromFirstPrompt(events)

	for _, skipped := range events[:len(events)-len(kept)] {
		l.releaseUnseen(skipped)
	}

	return kept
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

func (l *loop) deskProgressState(desk *deskSession) bot.ProgressState {
	if l.hasOpenRequests(desk) {
		return bot.ProgressWaitsForYou
	}

	return bot.ProgressWorking
}

func (l *loop) deskAsks(desk *deskSession, event attached.Event) {
	if desk.turn == nil {
		desk.openTurn()
		desk.busy = false
		desk.changed = time.Now()
	}

	key, order := l.newButtonKey()

	receipt, err := l.sends.Send(permissionOutgoing(desk.topic, event.Step.Tool, event.Text, key))
	if err != nil {
		l.reportf("Cannot send a permission request: %v", err)
		l.releaseRequest(event.RequestID)

		return
	}

	l.desks.requests[key] = &deskRequest{
		key: key, order: order, requestID: event.RequestID, deskKey: desk.key, topic: desk.topic,
		tool: event.Step.Tool, detail: event.Step.Detail, receipt: receipt,
	}

	desk.waiting = true

	l.showProgress(desk.turn, desk.topic, bot.ProgressWaitsForYou)
}

func (l *loop) tapDeskRequest(
	ctx context.Context, callback bot.Callback, request *deskRequest, allow bool,
) {
	verdict, reason := refusedText, refuseMessage
	if allow {
		verdict, reason = allowedText, ""
	}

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

	if desk.turn != nil {
		l.showProgress(desk.turn, desk.topic, bot.ProgressWorking)
	}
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

func (l *loop) deskRequestEnded(requestID, outcome string) {
	for _, request := range l.desks.requests {
		if request.requestID == requestID {
			l.closeDeskRequest(request, outcome, false)
			l.resumeWorking(request.deskKey)

			return
		}
	}
}

func (l *loop) deskFinished(desk *deskSession, step attached.Step) {
	for _, request := range l.requestsOf(desk.key) {
		if request.tool == step.Tool && request.detail == step.Detail {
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
