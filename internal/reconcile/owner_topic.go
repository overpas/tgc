package reconcile

import (
	"context"
	"os"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

type startCause int

const (
	causeCreation startCause = iota
	causeCommand
	causeMessage
)

const (
	lostMessageText = " Your message did not reach a session."
	tryAgainText    = " Write a message here to try again."
	emptyTopicText  = "This topic has no session. Write a message here to start one."
)

func (l *loop) handleCreatedTopic(ctx context.Context, created bot.CreatedTopic) {
	topic := topicKey{chatID: created.ChatID, threadID: created.ThreadID}

	folder, empty := l.emptyTopicFolder(topic)
	if empty {
		l.startInTopic(ctx, folder, topic, created.Name, causeCreation)
	}
}

func (l *loop) emptyTopicFolder(topic topicKey) (string, bool) {
	folder, found := l.projectFolder(topic.chatID)

	return folder, found && topic.threadID != 0 && !l.hasSession(topic) && !l.openings.holds(topic)
}

func (l *loop) handleEmptyTopic(
	ctx context.Context, route promptRoute, message bot.Message, command string, isCommand bool,
) {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}

	switch {
	case message.Service:
	case message.Text == "":
		l.sendNotice(topic, onlyTextAndFilesText)
	case isCommand && isTopicCommand(command):
		l.refuse(topic, route)
	default:
		live := l.startInTopic(ctx, route.folder, topic, message.TopicName, causeMessage)
		if live != nil {
			l.prompt(live, message.ID, plainPrompt(message.Text))
		}
	}
}

func (l *loop) startInTopic(
	ctx context.Context, folder string, topic topicKey, name string, cause startCause,
) *liveSession {
	sessionID, err := owned.NewID()
	if err != nil {
		l.sendNotice(topic, failedStartText(err.Error(), cause))

		return nil
	}

	_, err = os.Stat(folder)
	if err != nil {
		l.sendNotice(topic, failedStartText(folderGoneText(folder), cause))

		return nil
	}

	if cause != causeCreation && name == newSessionTitle {
		name = ""
	}

	record := newRecord(sessionID, folder, topic, cleanTopicName(name))
	record.OwnerNamed = true

	live, err := l.launchSession(ctx, record)
	if err != nil {
		if ctx.Err() == nil {
			l.sendNotice(topic, failedStartText(err.Error(), cause))
		}

		return nil
	}

	if cause != causeCreation {
		l.reopenTopic(topic.chatID, topic.threadID)
	}

	return live
}

func failedStartText(reason string, cause startCause) string {
	text := startFailureText(reason)
	if cause == causeMessage {
		text += lostMessageText
	}

	return text + tryAgainText
}
