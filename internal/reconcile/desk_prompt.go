package reconcile

import (
	"errors"
	"slices"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/store"
)

const (
	deskNoAddOnText = "This session cannot take messages from Telegram yet. " +
		"At the desk, type /reload-plugins or start the session again."
	deskCommandText    = "This command works only at the desk for this session."
	deskNotReachedText = "The message did not reach the session."
	deskWaitsText      = "Waits: Claude finishes the current turn first."
	deskEndedText      = "This session ended at the desk."
)

func (l *loop) handleDeskMessage(found store.Session, message bot.Message) {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}
	desk := l.desks.sessions[found.ID]
	text := strings.TrimSpace(message.Text)

	switch {
	case desk == nil:
		l.send(topic, deskEndedText)
	case text == "":
		l.send(topic, onlyTextText)
	case strings.HasPrefix(text, "/"):
		l.send(topic, deskCommandText)
	default:
		l.promptDesk(desk, message.ID, text)
	}
}

func (l *loop) promptDesk(desk *deskSession, messageID int64, text string) {
	key := desk.key
	waits := desk.turn != nil || desk.busy || desk.waiting || len(l.desks.handed[key]) > 0

	l.desks.handed[key] = append(l.desks.handed[key], text)

	err := attached.ErrNoAddOn

	if l.options.DeskHandOver != nil {
		err = l.options.DeskHandOver(key, text, func(result attached.PromptResult) {
			l.post(func() { l.handedResult(key, text, result) })
		})
	}

	if err != nil {
		l.takeHanded(key, text)

		if errors.Is(err, attached.ErrNoAddOn) {
			l.send(desk.topic, deskNoAddOnText)
		} else {
			l.send(desk.topic, deskNotReachedText)
		}

		return
	}

	if waits {
		l.reply(desk.topic, messageID, deskWaitsText)
	}
}

func (l *loop) reply(target topicKey, messageID int64, text string) {
	_, err := l.sends.Reply(target.chatID, target.threadID, messageID, text)
	if err != nil {
		l.reportf("Cannot send a message: %v", err)
	}
}

func (l *loop) handedResult(key, text string, result attached.PromptResult) {
	if result == attached.PromptEntered {
		return
	}

	l.takeHanded(key, text)

	desk := l.desks.sessions[key]
	if desk != nil {
		l.send(desk.topic, deskNotReachedText)
	}
}

func (l *loop) takeHanded(key, text string) bool {
	texts := l.desks.handed[key]

	index := slices.Index(texts, strings.TrimSpace(text))
	if index < 0 {
		return false
	}

	rest := slices.Delete(slices.Clone(texts), index, index+1)
	if len(rest) == 0 {
		delete(l.desks.handed, key)
	} else {
		l.desks.handed[key] = rest
	}

	return true
}
