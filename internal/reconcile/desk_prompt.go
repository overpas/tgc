package reconcile

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/store"
)

const (
	deskCommandText     = "This command works only at the desk for this session."
	deskNotReachedText  = "The message did not reach the session."
	deskWaitsText       = "Waits: Claude finishes the current turn first."
	deskEndedAnswerText = "This session ended at the desk."
)

type handedText struct {
	text    string
	entered bool
}

func (l *loop) handleDeskMessage(ctx context.Context, found store.Session, message bot.Message) {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}
	desk := l.desks.sessions[found.ID]
	text := strings.TrimSpace(message.Text)

	switch {
	case desk == nil:
		l.send(topic, deskEndedAnswerText)
	case text == "":
		l.send(topic, onlyTextText)
	case strings.HasPrefix(text, "/"):
		l.send(topic, deskCommandText)
	default:
		l.promptDesk(ctx, desk, message.ID, text)
	}
}

func (l *loop) promptDesk(ctx context.Context, desk *deskSession, messageID int64, text string) {
	if l.options.DeskHandOver == nil {
		l.send(desk.topic, deskNotReachedText)

		return
	}

	key := desk.key
	waits := desk.turn != nil || desk.busy || desk.waiting || len(desk.handed) > 0

	desk.handed = append(desk.handed, handedText{text: text, entered: false})

	err := l.options.DeskHandOver(ctx, key, text, func(result attached.PromptResult) {
		l.post(func() { l.handedResult(key, text, result) })
	})
	if err != nil {
		l.dropHanded(desk, text)

		refusal, refused := errors.AsType[attached.RefusalError](err)
		if refused {
			l.send(desk.topic, refusal.Text)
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
	_, err := l.sends.Send(bot.Outgoing{
		ChatID: target.chatID, ThreadID: target.threadID, Text: text, Markdown: false,
		Urgent: false, Silent: true, ReplyTo: messageID, Rows: nil,
	})
	if err != nil {
		l.reportf("Cannot send a message: %v", err)
	}
}

func (l *loop) handedResult(key, text string, result attached.PromptResult) {
	desk := l.desks.sessions[key]
	if desk == nil {
		return
	}

	if result == attached.PromptEntered {
		index := slices.IndexFunc(desk.handed, func(handed handedText) bool {
			return handed.text == text && !handed.entered
		})
		if index >= 0 {
			desk.handed[index].entered = true
		}

		return
	}

	l.dropHanded(desk, text)
	l.send(desk.topic, deskNotReachedText)
}

func (l *loop) dropHanded(desk *deskSession, text string) {
	index := slices.IndexFunc(desk.handed, func(handed handedText) bool {
		return handed.text == text && !handed.entered
	})
	if index >= 0 {
		desk.handed = slices.Delete(desk.handed, index, index+1)
	}
}

func (l *loop) takeHanded(desk *deskSession, text string) bool {
	index := slices.IndexFunc(desk.handed, func(handed handedText) bool {
		return handed.text == strings.TrimSpace(text)
	})
	if index < 0 {
		return false
	}

	desk.handed = slices.Delete(desk.handed, index, index+1)

	return true
}

func (d *deskSession) forgetEnteredHanded() {
	d.handed = slices.DeleteFunc(d.handed, func(handed handedText) bool { return handed.entered })
}
