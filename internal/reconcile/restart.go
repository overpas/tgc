package reconcile

import (
	"context"
	"slices"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/store"
)

const (
	endedCommandText   = "This session ended. Write a message here to continue it."
	noConversationText = "This session cannot continue from Telegram. Open it at the desk."
	runsInTgcText      = "This session now runs in tgc. To continue at the desk, open it there again."
	staysEndedText     = " The session stays ended."
	anotherTopicText   = "Cannot continue this session. Another topic holds it."
)

func (l *loop) handleEndedMessage(
	message bot.Message, route promptRoute, command string, isCommand bool,
) {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}

	switch {
	case route.refusesEveryMessage():
		l.refuse(topic, route)
	case message.Text == "":
		l.sendNotice(topic, onlyTextAndFilesText)
	case isCommand && isTopicCommand(command):
		l.sendNotice(topic, endedCommandText)
	case route.deliver == nil:
		l.refuse(topic, route)
	default:
		route.deliver(message.Text, nameFromPrompt(message.Text))
	}
}

func (l *loop) restartSession(ctx context.Context, ended store.Session, text, name string) {
	conversationID, prompted := ended.ID, ended.Prompted
	if ended.Desk {
		conversationID, prompted = ended.ConversationID, true
	}

	topic := topicKey{chatID: ended.ChatID, threadID: ended.ThreadID}

	holder := l.record(conversationID)
	if holder != nil && holder.ID != ended.ID {
		l.sendNotice(topic, anotherTopicText+" "+topicLink(holder.ChatID, holder.ThreadID)+staysEndedText)

		return
	}

	live := l.openContinued(ctx, topic, ended.RunFolder(), conversationID, prompted, staysEndedText)
	if live == nil {
		return
	}

	l.reopenTopic(topic.chatID, topic.threadID)

	if ended.Desk {
		l.takeFromDesk(ended.ID, conversationID)
	}

	l.markRunning(conversationID, live.session.ProcessID())

	if ended.Desk {
		l.sendNotice(topic, runsInTgcText)
	}

	l.prompt(live, text, name)
}

func (l *loop) takeFromDesk(deskID, conversationID string) {
	found := l.record(deskID)
	if found == nil {
		return
	}

	l.desks.clearRetry(deskID)

	if folders, has := l.files.folders[deskID]; has {
		l.files.folders[conversationID] = slices.Concat(l.files.folders[conversationID], folders)

		delete(l.files.folders, deskID)
	}

	found.ID = conversationID
	found.Desk = false
	found.ConversationID = ""
	found.Prompted = true
}
