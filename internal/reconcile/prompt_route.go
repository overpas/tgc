package reconcile

import (
	"context"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/store"
)

type routeKind int

const (
	routeNone routeKind = iota
	routeLive
	routeEnded
	routeDesk
	routePaused
	routeEmpty
)

type promptRoute struct {
	kind       routeKind
	session    store.Session
	deliver    func(prompt sessionPrompt) bool
	refusal    string
	refusesAll bool
	folder     string
}

func (l *loop) refuse(topic topicKey, route promptRoute) {
	if route.refusal != "" {
		l.sendNotice(topic, route.refusal)
	}
}

func refusedRoute(refusal string) promptRoute {
	var none store.Session

	return promptRoute{
		kind: routeNone, session: none, deliver: nil, refusal: refusal, refusesAll: false, folder: "",
	}
}

func (l *loop) promptRoute(ctx context.Context, message bot.Message) promptRoute {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}
	messageID := message.ID

	if live := l.live[topic]; live != nil {
		var session store.Session

		if found := l.record(live.id); found != nil {
			session = *found
		}

		return promptRoute{
			kind: routeLive, session: session, refusal: "", refusesAll: false, folder: "",
			deliver: func(prompt sessionPrompt) bool {
				l.handleFreeText(live, messageID, prompt)

				return true
			},
		}
	}

	if l.openings.holds(topic) {
		return refusedRoute(openingText)
	}

	found := l.recordAt(topic)
	folder, empty := l.emptyTopicFolder(topic)

	switch {
	case empty && message.TopicMessage:
		route := refusedRoute(emptyTopicText)
		route.kind, route.folder = routeEmpty, folder

		return route
	case found == nil:
		return refusedRoute(notRunningText)
	case found.Status == store.StatusEnded:
		return l.endedRoute(ctx, *found, messageID)
	case found.Desk:
		return l.deskRoute(ctx, *found, messageID)
	case found.Status == store.StatusPaused:
		return promptRoute{
			kind: routePaused, session: *found, refusal: "", refusesAll: false, folder: "",
			deliver: func(prompt sessionPrompt) bool {
				l.continueSession(ctx, *found, messageID, prompt)

				return true
			},
		}
	}

	return refusedRoute(notRunningText)
}

func (l *loop) endedRoute(ctx context.Context, ended store.Session, messageID int64) promptRoute {
	route := promptRoute{
		kind: routeEnded, session: ended, deliver: nil, refusal: "", refusesAll: false, folder: "",
	}

	switch {
	case l.deletions.inProgress[ended.ID]:
		route.refusesAll = true

		return route
	case ended.Desk && ended.ConversationID == "":
		route.refusal = noConversationText

		return route
	}

	route.deliver = func(prompt sessionPrompt) bool {
		l.restartSession(ctx, ended, messageID, prompt)

		return true
	}

	return route
}

func (l *loop) deskRoute(ctx context.Context, found store.Session, messageID int64) promptRoute {
	route := promptRoute{
		kind: routeDesk, session: found, deliver: nil, refusal: "", refusesAll: false, folder: "",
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

	route.deliver = func(prompt sessionPrompt) bool {
		return l.answerWithText(desk, prompt.text) || l.promptDesk(ctx, desk, messageID, prompt)
	}

	return route
}
