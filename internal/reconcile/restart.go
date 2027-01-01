package reconcile

import (
	"context"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/store"
)

const (
	endedCommandText   = "This session ended. Write a message here to continue it."
	noConversationText = "This session cannot continue from Telegram. Open it at the desk."
	runsInTgcText      = "The session continues here, and your message went to it. " +
		"To use it at the desk again, open it there."
	staysEndedText   = " The session stays ended."
	anotherTopicText = "Cannot continue this session. Another topic holds it."
)

func (l *loop) handleEndedMessage(
	ctx context.Context, message bot.Message, route promptRoute, command string, isCommand bool,
) {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}

	switch {
	case route.refusesAll:
		l.refuse(topic, route)
	case message.Text == "":
		l.sendNotice(topic, onlyTextAndFilesText)
	case isCommand && command == commandDesk:
		l.openAtDesk(ctx, topic, 0)
	case isCommand && command == commandCommands:
		l.sendNotice(topic, commandsNeedRunning)
	case isCommand && isTopicCommand(command):
		l.sendNotice(topic, endedCommandText)
	case route.deliver == nil:
		l.refuse(topic, route)
	default:
		route.deliver(typedMessage(message.Text))
	}
}

func (l *loop) restartSession(
	ctx context.Context, ended store.Session, messageID int64, prompt sessionPrompt,
) {
	if found := l.record(ended.ID); found != nil {
		l.confirmStoredConversation(found)
		ended = *found
	}

	conversationID, prompted := ended.Conversation()

	topic := topicKey{chatID: ended.ChatID, threadID: ended.ThreadID}

	held := l.heldElsewhereText(conversationID, ended)
	if held != "" {
		l.sendNotice(topic, held)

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
	l.refreshStatusLine(topic)

	if ended.Desk {
		l.sendNotice(topic, runsInTgcText)
	}

	l.prompt(live, messageID, prompt)
}

func (l *loop) heldElsewhereText(conversationID string, found store.Session) string {
	holder := l.record(conversationID)
	if holder == nil || holder.ID == found.ID {
		return ""
	}

	return anotherTopicText + " " + topicLink(holder.ChatID, holder.ThreadID) + staysEndedText
}

func (l *loop) takeFromDesk(deskID, conversationID string) {
	found := l.record(deskID)
	if found == nil {
		return
	}

	l.desks.clearRetry(deskID)

	l.files.move(deskID, conversationID)

	found.ID = conversationID
	found.Desk = false
	found.ConversationID = ""
	found.Prompted = !found.FreshConversation
}
