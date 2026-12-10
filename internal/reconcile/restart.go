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
	conversationID, prompted := ended.ID, ended.Prompted
	if ended.Desk {
		conversationID, prompted = ended.ConversationID, true
	}

	resumed := l.openContinued(ctx, ended, conversationID, prompted, staysEndedText)
	if resumed.session == nil {
		return
	}

	topic := topicKey{chatID: ended.ChatID, threadID: ended.ThreadID}

	err := l.sends.ReopenTopic(topic.chatID, topic.threadID)
	if err != nil {
		l.reportf("Cannot reopen the topic: %v", err)
	}

	live := l.adopt(topic, resumed.session, prompted)

	if ended.Desk {
		l.takeFromDesk(ended.ID, conversationID)
		l.markRunning(conversationID, resumed.session.ProcessID())
		l.send(topic, runsInTgcText)
	} else {
		l.markRunning(ended.ID, resumed.session.ProcessID())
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
