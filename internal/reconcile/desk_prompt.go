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
	marked       bool
	entered      bool
	forgetAtTurn int
	origin       speechOrigin
}

func (l *loop) handleDeskMessage(
	message bot.Message, route promptRoute, command string, isCommand bool,
) {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}
	text := strings.TrimSpace(message.Text)

	switch {
	case route.refusesAll:
		l.refuse(topic, route)
	case text == "":
		l.sendNotice(topic, onlyTextAndFilesText)
	case isCommand && command == commandDesk:
		l.sendNotice(topic, alreadyAtDeskText)
	case strings.HasPrefix(text, "/"):
		l.sendNotice(topic, deskCommandText)
	case route.deliver == nil:
		l.refuse(topic, route)
	default:
		route.deliver(plainPrompt(text))
	}
}

func (l *loop) promptDesk(
	ctx context.Context, desk *deskSession, messageID int64, prompt sessionPrompt,
) bool {
	key, text := desk.key, prompt.text
	queued := desk.working() || desk.waiting || len(desk.handed) > 0

	desk.handed = append(desk.handed, handedText{
		text: text, messageID: messageID, marked: false, entered: false, forgetAtTurn: 0,
		origin: prompt.origin,
	})

	err := l.options.DeskHandOver(ctx, key, text, func(result attached.PromptResult) {
		l.post(func() { l.handedResult(key, text, messageID, result) })
	})
	if err != nil {
		l.dropHanded(desk, text, messageID)

		refusal, refused := errors.AsType[attached.RefusalError](err)
		if refused {
			l.sendNotice(desk.topic, refusal.Text)
		} else {
			l.sendNotice(desk.topic, deskNotReachedText)
		}

		return false
	}

	if queued {
		desk.handed[len(desk.handed)-1].marked = true
		l.markWaitingMessage(desk.topic, messageID)
	}

	return true
}

func (l *loop) unmarkHanded(desk *deskSession, handed handedText) {
	if handed.marked {
		l.unmarkWaitingMessage(desk.topic, handed.messageID)
	}
}

func (l *loop) takeHanded(desk *deskSession, text string) (handedText, bool) {
	index := desk.echoIndex(text)
	if index < 0 {
		var none handedText

		return none, false
	}

	taken := desk.handed[index]
	desk.handed = slices.Delete(desk.handed, index, index+1)

	l.unmarkHanded(desk, taken)

	return taken, true
}

func (l *loop) dropHanded(desk *deskSession, text string, messageID int64) {
	index := desk.firstNotEntered(text, messageID)
	if index < 0 {
		return
	}

	dropped := desk.handed[index]
	desk.handed = slices.Delete(desk.handed, index, index+1)

	l.unmarkHanded(desk, dropped)
}

func (l *loop) forgetEnteredHanded(desk *deskSession) {
	kept := make([]handedText, 0, len(desk.handed))

	for _, handed := range desk.handed {
		if desk.forgets(handed) {
			l.unmarkHanded(desk, handed)
		} else {
			kept = append(kept, handed)
		}
	}

	desk.handed = kept
}

func (l *loop) endHanded(desk *deskSession) {
	for _, handed := range desk.handed {
		l.unmarkHanded(desk, handed)
	}

	desk.handed = nil
}

func (l *loop) handedResult(key, text string, messageID int64, result attached.PromptResult) {
	desk := l.desks.sessions[key]
	if desk == nil {
		return
	}

	if result == attached.PromptEntered {
		desk.markEntered(text, messageID)

		return
	}

	l.dropHanded(desk, text, messageID)
	l.sendNotice(desk.topic, deskNotReachedText)
}

func (d *deskSession) firstNotEntered(text string, messageID int64) int {
	return slices.IndexFunc(d.handed, func(handed handedText) bool {
		return handed.text == text && handed.messageID == messageID && !handed.entered
	})
}

func (d *deskSession) markEntered(text string, messageID int64) {
	index := d.firstNotEntered(text, messageID)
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

func (d *deskSession) forgets(handed handedText) bool {
	return handed.entered && d.turns >= handed.forgetAtTurn
}

func (d *deskSession) echoIndex(text string) int {
	text = strings.TrimSpace(text)

	index := slices.IndexFunc(d.handed, func(handed handedText) bool {
		return handed.text == text && handed.entered
	})
	if index < 0 && !d.working() {
		index = slices.IndexFunc(d.handed, func(handed handedText) bool {
			return handed.text == text && !handed.entered
		})
	}

	return index
}
