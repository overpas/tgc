package reconcile

import (
	"context"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/store"
)

type promptRoute struct {
	session store.Session
	deliver func(text, name string)
}

func (l *loop) promptRoute(
	ctx context.Context, topic topicKey, messageID int64,
) (promptRoute, string) {
	var none store.Session

	refused := promptRoute{session: none, deliver: nil}

	if live := l.live[topic]; live != nil {
		var session store.Session

		if found := l.record(live.id); found != nil {
			session = *found
		}

		return promptRoute{
			session: session,
			deliver: func(text, name string) { l.handleFreeText(live, text, name) },
		}, ""
	}

	found := l.recordAt(topic)

	switch {
	case found == nil:
		return refused, notRunningText
	case l.deletions.inProgress[found.ID]:
		return refused, ""
	case found.Status == store.StatusEnded:
		if found.Desk && found.ConversationID == "" {
			return refused, noConversationText
		}

		return promptRoute{
			session: *found,
			deliver: func(text, name string) { l.restartSession(ctx, *found, text, name) },
		}, ""
	case found.Desk:
		desk := l.desks.sessions[found.ID]

		switch {
		case desk == nil:
			return refused, notRunningText
		case l.options.DeskHandOver == nil:
			return refused, deskNotReachedText
		}

		return promptRoute{
			session: *found,
			deliver: func(text, _ string) { l.promptDesk(ctx, desk, messageID, text) },
		}, ""
	case found.Status == store.StatusPaused:
		return promptRoute{
			session: *found,
			deliver: func(text, name string) { l.continueSession(ctx, *found, text, name) },
		}, ""
	}

	return refused, notRunningText
}

func (l *loop) promptTopic(ctx context.Context, message bot.Message, text, name string) {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}

	route, refusal := l.promptRoute(ctx, topic, message.ID)
	if route.deliver == nil {
		if refusal != "" {
			l.sendNotice(topic, refusal)
		}

		return
	}

	route.deliver(text, name)
}
