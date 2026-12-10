package reconcile

import (
	"context"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/store"
)

const (
	endedCommandText   = "This session ended. Write a message here to continue it."
	noConversationText = "This session cannot continue from Telegram. Open it at the desk."
	runsInTgcText      = "This session now runs in tgc. To continue at the desk, open it there again."
)

func (l *loop) handleEndedMessage(
	ctx context.Context, ended store.Session, message bot.Message, command string, isCommand bool,
) {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}

	switch {
	case l.deletions.inProgress[ended.ID]:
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
	conversationID, resume := ended.ID, ended.Prompted
	if ended.Desk {
		conversationID, resume = ended.ConversationID, true
	}

	resumed := l.openContinued(ctx, ended, conversationID, resume)
	if resumed == nil {
		return
	}

	topic := topicKey{chatID: ended.ChatID, threadID: ended.ThreadID}

	err := l.sends.ReopenTopic(topic.chatID, topic.threadID)
	if err != nil {
		l.reportf("Cannot reopen the topic: %v", err)
	}

	live := l.adopt(topic, resumed, ended.Prompted || ended.Desk)

	l.reopenRecord(ended, conversationID, resumed.ProcessID())

	if ended.Desk {
		l.send(topic, runsInTgcText)
	}

	l.prompt(live, text)
}

func (l *loop) reopenRecord(ended store.Session, conversationID string, processID int) {
	found := l.record(ended.ID)
	if found == nil {
		return
	}

	if ended.Desk {
		l.forgetDeskKey(ended.ID)

		found.ID = conversationID
		found.Desk = false
		found.ConversationID = ""
	}

	found.EndedAt = time.Time{}

	applyStatus(found, store.StatusOpen, processID)
	l.saveState()
}

func (l *loop) forgetDeskKey(key string) {
	delete(l.desks.sessions, key)
	delete(l.desks.unlisted, key)
	delete(l.desks.retryAt, key)
}
