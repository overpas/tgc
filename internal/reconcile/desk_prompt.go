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
	deskQueuedText      = "Waits: Claude finishes the current turn first."
	deskEndedAnswerText = "This session ended at the desk."
)

type handedText struct {
	text         string
	entered      bool
	forgetAtTurn int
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
	queued := desk.working() || desk.waiting || len(desk.handed) > 0

	desk.handed = append(desk.handed, handedText{text: text, entered: false, forgetAtTurn: 0})

	err := l.options.DeskHandOver(ctx, key, text, func(result attached.PromptResult) {
		l.post(func() { l.handedResult(key, text, result) })
	})
	if err != nil {
		desk.dropHanded(text)

		refusal, refused := errors.AsType[attached.RefusalError](err)
		if refused {
			l.send(desk.topic, refusal.Text)
		} else {
			l.send(desk.topic, deskNotReachedText)
		}

		return
	}

	if queued {
		l.replySilently(desk.topic, messageID, deskQueuedText)
	}
}

func (l *loop) replySilently(target topicKey, messageID int64, text string) {
	l.sendOutgoing(bot.Outgoing{
		ChatID: target.chatID, ThreadID: target.threadID, Text: text, Markdown: false,
		Urgent: false, Silent: true, ReplyTo: messageID, Rows: nil,
	})
}

func (l *loop) handedResult(key, text string, result attached.PromptResult) {
	desk := l.desks.sessions[key]
	if desk == nil {
		return
	}

	if result == attached.PromptEntered {
		desk.markEntered(text)

		return
	}

	desk.dropHanded(text)
	l.send(desk.topic, deskNotReachedText)
}

func (d *deskSession) firstNotEntered(text string) int {
	return slices.IndexFunc(d.handed, func(handed handedText) bool {
		return handed.text == text && !handed.entered
	})
}

func (d *deskSession) markEntered(text string) {
	index := d.firstNotEntered(text)
	if index >= 0 {
		d.handed[index].entered = true
		d.handed[index].forgetAtTurn = d.forgetTurnOfEntered()
	}
}

func (d *deskSession) working() bool {
	return d.turn != nil || d.busy
}

func (d *deskSession) forgetTurnOfEntered() int {
	if d.working() {
		return d.turns + 1
	}

	return d.turns
}

func (d *deskSession) dropHanded(text string) {
	index := d.firstNotEntered(text)
	if index >= 0 {
		d.handed = slices.Delete(d.handed, index, index+1)
	}
}

func (d *deskSession) takeHanded(text string, idle bool) bool {
	text = strings.TrimSpace(text)

	index := slices.IndexFunc(d.handed, func(handed handedText) bool {
		return handed.text == text && handed.entered
	})
	if index < 0 && idle {
		index = d.firstNotEntered(text)
	}

	if index < 0 {
		return false
	}

	d.handed = slices.Delete(d.handed, index, index+1)

	return true
}

func (d *deskSession) forgetEnteredHanded() {
	d.handed = slices.DeleteFunc(d.handed, func(handed handedText) bool {
		return handed.entered && d.turns >= handed.forgetAtTurn
	})
}
