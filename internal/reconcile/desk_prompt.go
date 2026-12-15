package reconcile

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
)

const (
	deskCommandText    = "This command works only at the desk for this session."
	deskNotReachedText = "The message did not reach the session."
)

type handedText struct {
	text         string
	messageID    int64
	entered      bool
	forgetAtTurn int
}

func (l *loop) handleDeskMessage(message bot.Message, route promptRoute) {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}
	text := strings.TrimSpace(message.Text)

	switch {
	case route.refusesAll:
		l.refuse(topic, route)
	case text == "":
		l.sendNotice(topic, onlyTextAndFilesText)
	case strings.HasPrefix(text, "/"):
		l.sendNotice(topic, deskCommandText)
	case route.deliver == nil:
		l.refuse(topic, route)
	default:
		route.deliver(text)
	}
}

func (l *loop) promptDesk(
	ctx context.Context, desk *deskSession, messageID int64, text string,
) bool {
	key := desk.key
	queued := desk.working() || desk.waiting || len(desk.handed) > 0

	handed := handedText{text: text, messageID: 0, entered: false, forgetAtTurn: 0}
	if queued {
		handed.messageID = messageID
	}

	desk.handed = append(desk.handed, handed)

	err := l.options.DeskHandOver(ctx, key, text, func(result attached.PromptResult) {
		l.post(func() { l.handedResult(key, text, result) })
	})
	if err != nil {
		desk.dropHanded(text)

		refusal, refused := errors.AsType[attached.RefusalError](err)
		if refused {
			l.sendNotice(desk.topic, refusal.Text)
		} else {
			l.sendNotice(desk.topic, deskNotReachedText)
		}

		return false
	}

	if queued {
		l.markWaiting(desk.topic, messageID)
	}

	return true
}

func (l *loop) unmarkHanded(desk *deskSession, handed ...handedText) {
	for _, waiting := range handed {
		l.unmarkWaiting(desk.topic, waiting.messageID)
	}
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

	l.unmarkHanded(desk, desk.dropHanded(text)...)
	l.sendNotice(desk.topic, deskNotReachedText)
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

func (d *deskSession) forgetTurnOfEntered() int {
	if d.working() {
		return d.turns + 1
	}

	return d.turns
}

func (d *deskSession) dropHanded(text string) []handedText {
	index := d.firstNotEntered(text)
	if index < 0 {
		return nil
	}

	dropped := d.handed[index]
	d.handed = slices.Delete(d.handed, index, index+1)

	return []handedText{dropped}
}

func (d *deskSession) takeHanded(text string) (handedText, bool) {
	text = strings.TrimSpace(text)

	index := slices.IndexFunc(d.handed, func(handed handedText) bool {
		return handed.text == text && handed.entered
	})
	if index < 0 && !d.working() {
		index = d.firstNotEntered(text)
	}

	if index < 0 {
		return handedText{text: "", messageID: 0, entered: false, forgetAtTurn: 0}, false
	}

	taken := d.handed[index]
	d.handed = slices.Delete(d.handed, index, index+1)

	return taken, true
}

func (d *deskSession) forgetEnteredHanded() []handedText {
	forgotten := slices.DeleteFunc(slices.Clone(d.handed), func(handed handedText) bool {
		return !handed.entered || d.turns < handed.forgetAtTurn
	})

	d.handed = slices.DeleteFunc(d.handed, func(handed handedText) bool {
		return handed.entered && d.turns >= handed.forgetAtTurn
	})

	return forgotten
}
