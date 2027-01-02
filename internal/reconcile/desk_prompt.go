package reconcile

import (
	"context"
	"fmt"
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
	command      bool
}

func (l *loop) handleDeskMessage(
	ctx context.Context, message bot.Message, route promptRoute, command string, isCommand bool,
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
	case isCommand && command == commandCommands:
		l.showDeskCommands(ctx, route.session.ID, topic, commandArgs(text))
	case strings.HasPrefix(text, "/"):
		l.handleDeskCommand(ctx, message, route, command, isCommand)
	case route.deliver == nil:
		l.refuse(topic, route)
	default:
		route.deliver(typedMessage(text))
	}
}

func (l *loop) showDeskCommands(ctx context.Context, id string, topic topicKey, query string) {
	var session topicSession

	if desk := l.desks.sessions[id]; desk != nil {
		session = desk
	}

	l.showCommands(ctx, session, topic, query)
}

func (l *loop) handleDeskCommand(
	ctx context.Context, message bot.Message, route promptRoute, command string, isCommand bool,
) {
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}
	desk := l.desks.sessions[route.session.ID]

	switch {
	case isCommand && isTopicCommand(command) || l.options.DeskCommands == nil:
		l.sendNotice(topic, deskCommandText)
	case route.deliver == nil || desk == nil:
		l.refuse(topic, route)
	default:
		line := strings.TrimPrefix(withoutEscape(strings.TrimSpace(message.Text)), "/")
		l.runDeskCommand(ctx, desk, message.ID, line)
	}
}

func (l *loop) promptDesk(
	ctx context.Context, desk *deskSession, messageID int64, prompt sessionPrompt,
) bool {
	key, text := desk.key, prompt.text

	return l.handOver(desk, handedText{
		text: text, messageID: messageID, marked: false, entered: false, forgetAtTurn: 0,
		origin: prompt.origin, command: false,
	}, func() error {
		err := l.options.DeskHandOver(ctx, key, text, func(result attached.PromptResult) {
			l.post(func() { l.handedResult(desk, text, messageID, result) })
		})
		if err != nil {
			return fmt.Errorf("hand over the message: %w", err)
		}

		return nil
	})
}

func (l *loop) handOver(desk *deskSession, entry handedText, offer func() error) bool {
	queued := desk.working() || desk.waiting || len(desk.handed) > 0

	desk.handed = append(desk.handed, entry)

	err := offer()
	if err != nil {
		l.removeHanded(desk, len(desk.handed)-1)
		l.sendNotice(desk.topic, runFailureText(err, deskNotReachedText))

		return false
	}

	if queued {
		desk.handed[len(desk.handed)-1].marked = true
		l.markWaitingMessage(desk.topic, entry.messageID)
	}

	return true
}

func (l *loop) removeHanded(desk *deskSession, index int) {
	removed := desk.handed[index]
	desk.handed = slices.Delete(desk.handed, index, index+1)

	l.unmarkHanded(desk, removed)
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
	l.removeHanded(desk, index)

	return taken, true
}

func (l *loop) dropHanded(desk *deskSession, text string, messageID int64) {
	index := desk.firstNotEntered(text, messageID)
	if index >= 0 {
		l.removeHanded(desk, index)
	}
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

func (l *loop) handedResult(
	desk *deskSession, text string, messageID int64, result attached.PromptResult,
) {
	if l.desks.sessions[desk.key] != desk {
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

	if index < 0 {
		index = slices.IndexFunc(d.handed, func(handed handedText) bool {
			return handed.command && handed.text == text
		})
	}

	if index < 0 {
		index = slices.IndexFunc(d.handed, func(handed handedText) bool {
			return handed.command && commandName(handed.text) == commandName(text)
		})
	}

	return index
}
