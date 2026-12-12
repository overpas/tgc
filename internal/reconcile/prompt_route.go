package reconcile

import (
	"context"

	"github.com/overpas/tgc/internal/store"
)

type routeKind int

const (
	routeNone routeKind = iota
	routeLive
	routeEnded
	routeDesk
	routePaused
)

type promptRoute struct {
	kind    routeKind
	session store.Session
	deliver func(text, name string)
	refusal string
	first   bool
}

func (r promptRoute) refusedFirst() bool {
	return r.deliver == nil && r.first
}

func (l *loop) refuse(topic topicKey, route promptRoute) {
	if route.refusal != "" {
		l.sendNotice(topic, route.refusal)
	}
}

func (l *loop) promptRoute(ctx context.Context, topic topicKey, messageID int64) promptRoute {
	var none store.Session

	if live := l.live[topic]; live != nil {
		var session store.Session

		if found := l.record(live.id); found != nil {
			session = *found
		}

		return promptRoute{
			kind: routeLive, session: session, refusal: "", first: false,
			deliver: func(text, name string) { l.handleFreeText(live, text, name) },
		}
	}

	found := l.recordAt(topic)

	switch {
	case found == nil:
		return promptRoute{
			kind: routeNone, session: none, deliver: nil, refusal: notRunningText, first: false,
		}
	case found.Status == store.StatusEnded:
		return l.endedRoute(ctx, *found)
	case found.Desk:
		return l.deskRoute(ctx, *found, messageID)
	case found.Status == store.StatusPaused:
		return promptRoute{
			kind: routePaused, session: *found, refusal: "", first: false,
			deliver: func(text, name string) { l.continueSession(ctx, *found, text, name) },
		}
	}

	return promptRoute{
		kind: routeNone, session: none, deliver: nil, refusal: notRunningText, first: false,
	}
}

func (l *loop) endedRoute(ctx context.Context, ended store.Session) promptRoute {
	refused := promptRoute{
		kind: routeEnded, session: ended, deliver: nil, refusal: "", first: false,
	}

	switch {
	case l.deletions.inProgress[ended.ID]:
		refused.first = true

		return refused
	case ended.Desk && ended.ConversationID == "":
		refused.refusal = noConversationText

		return refused
	}

	refused.deliver = func(text, name string) { l.restartSession(ctx, ended, text, name) }

	return refused
}

func (l *loop) deskRoute(ctx context.Context, found store.Session, messageID int64) promptRoute {
	refused := promptRoute{
		kind: routeDesk, session: found, deliver: nil, refusal: "", first: false,
	}

	desk := l.desks.sessions[found.ID]

	switch {
	case desk == nil:
		refused.refusal, refused.first = notRunningText, true

		return refused
	case l.options.DeskHandOver == nil:
		refused.refusal = deskNotReachedText

		return refused
	}

	refused.deliver = func(text, _ string) { l.promptDesk(ctx, desk, messageID, text) }

	return refused
}
