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
	kind       routeKind
	session    store.Session
	deliver    func(text, name string)
	refusal    string
	refusesAll bool
}

func (r promptRoute) refusesEveryMessage() bool {
	return r.deliver == nil && r.refusesAll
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
			kind: routeLive, session: session, refusal: "", refusesAll: false,
			deliver: func(text, name string) { l.handleFreeText(live, text, name) },
		}
	}

	found := l.recordAt(topic)

	switch {
	case found == nil:
		return promptRoute{
			kind: routeNone, session: none, deliver: nil, refusal: notRunningText, refusesAll: false,
		}
	case found.Status == store.StatusEnded:
		return l.endedRoute(ctx, *found)
	case found.Desk:
		return l.deskRoute(ctx, *found, messageID)
	case found.Status == store.StatusPaused:
		return promptRoute{
			kind: routePaused, session: *found, refusal: "", refusesAll: false,
			deliver: func(text, name string) { l.continueSession(ctx, *found, text, name) },
		}
	}

	return promptRoute{
		kind: routeNone, session: none, deliver: nil, refusal: notRunningText, refusesAll: false,
	}
}

func (l *loop) endedRoute(ctx context.Context, ended store.Session) promptRoute {
	route := promptRoute{
		kind: routeEnded, session: ended, deliver: nil, refusal: "", refusesAll: false,
	}

	switch {
	case l.deletions.inProgress[ended.ID]:
		route.refusesAll = true

		return route
	case ended.Desk && ended.ConversationID == "":
		route.refusal = noConversationText

		return route
	}

	route.deliver = func(text, name string) { l.restartSession(ctx, ended, text, name) }

	return route
}

func (l *loop) deskRoute(ctx context.Context, found store.Session, messageID int64) promptRoute {
	route := promptRoute{
		kind: routeDesk, session: found, deliver: nil, refusal: "", refusesAll: false,
	}

	desk := l.desks.sessions[found.ID]

	switch {
	case desk == nil:
		route.refusal, route.refusesAll = notRunningText, true

		return route
	case l.options.DeskHandOver == nil:
		route.refusal = deskNotReachedText

		return route
	}

	route.deliver = func(text, _ string) { l.promptDesk(ctx, desk, messageID, text) }

	return route
}
