package reconcile

import (
	"context"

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
	ctx context.Context, ended store.Session, message bot.Message, command string, isCommand bool,
) {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}

	switch {
	case l.deletions.inProgress[ended.ID] || l.deletions.inProgress[ended.ConversationID]:
	case message.Text == "":
		l.send(topic, onlyTextText)
	case isCommand && isTopicCommand(command):
		l.send(topic, endedCommandText)
	case ended.Desk && ended.ConversationID == "":
		l.send(topic, noConversationText)
	default:
		l.restartSession(ctx, ended, message.Text)
	}
}

func (l *loop) restartSession(ctx context.Context, ended store.Session, text string) {
	conversationID, prompted := ended.ID, ended.Prompted
	if ended.Desk {
		conversationID, prompted = ended.ConversationID, true
	}

	topic := topicKey{chatID: ended.ChatID, threadID: ended.ThreadID}

	holder := l.record(conversationID)
	if holder != nil && holder.ID != ended.ID {
		l.send(topic, anotherTopicText+staysEndedText)

		return
	}

	live := l.openContinued(ctx, topic, runFolder(ended), conversationID, prompted, staysEndedText)
	if live == nil {
		return
	}

	l.reopenTopic(topic.chatID, topic.threadID)

	if ended.Desk {
		l.takeFromDesk(ended.ID, conversationID)
	}

	l.markRunning(conversationID, live.session.ProcessID())

	if ended.Desk {
		l.send(topic, runsInTgcText)
	}

	l.prompt(live, text)
}

func (l *loop) takeFromDesk(deskID, conversationID string) {
	found := l.record(deskID)
	if found == nil {
		return
	}

	l.desks.clearRetry(deskID)

	found.ID = conversationID
	found.Desk = false
	found.ConversationID = ""
	found.Prompted = true
}
