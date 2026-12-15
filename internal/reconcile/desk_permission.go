package reconcile

import (
	"context"
	"slices"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
)

type deskPermission struct {
	key       string
	order     int
	requestID string
	deskKey   string
	topic     topicKey
	inputKey  string
	receipt   *bot.Receipt
}

func (l *loop) permissionsOf(deskKey string) []*deskPermission {
	var found []*deskPermission

	for _, request := range l.desks.permissions {
		if request.deskKey == deskKey {
			found = append(found, request)
		}
	}

	slices.SortFunc(found, func(first, second *deskPermission) int {
		return first.order - second.order
	})

	return found
}

func (l *loop) showDeskPermission(desk *deskSession, event attached.Event) {
	desk.ensureTurn()

	key, order := l.newButtonKey()

	receipt, err := l.sends.Send(permissionOutgoing(desk.topic, event.Step.Tool, event.Text, key))
	if err != nil {
		l.reportf("Cannot send a permission request: %v", err)
		l.releaseRequest(event.RequestID)

		return
	}

	l.desks.permissions[key] = &deskPermission{
		key: key, order: order, requestID: event.RequestID, deskKey: desk.key, topic: desk.topic,
		inputKey: event.InputKey, receipt: receipt,
	}

	l.showDeskProgress(desk)
}

func (l *loop) tapDeskPermission(
	ctx context.Context, callback bot.Callback, request *deskPermission, allow bool,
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
	l.closeDeskPermission(request, verdict, false)
	l.settleDeskWait(request.deskKey, false)
}

func (l *loop) closeDeskPermission(request *deskPermission, outcome string, release bool) {
	delete(l.desks.permissions, request.key)

	l.noteRequest(request.receipt, outcome)

	if release {
		l.releaseRequest(request.requestID)
	}
}

func (l *loop) deskFinished(desk *deskSession, event attached.Event) {
	if event.DeskAnswer != nil && l.deskDialogAnswered(desk, event.DeskAnswer) {
		return
	}

	inputKey := event.InputKey

	for _, request := range l.permissionsOf(desk.key) {
		if inputKey != "" && request.inputKey == inputKey {
			l.closeDeskPermission(request, answeredAtDeskText, true)
			l.settleDeskWait(desk.key, false)

			return
		}
	}
}
