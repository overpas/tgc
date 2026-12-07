package reconcile

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	stopPrefix       = "x:"
	stopButton       = "Stop"
	commandStop      = "stop"
	nothingRunsText  = "Nothing runs in this session."
	turnEndedText    = "This turn already ended."
	stoppedText      = "Stopped."
	turnStoppedText  = "Not answered: the turn stopped."
	stopFields       = 3
	oneWaitingText   = " 1 waiting message was not sent."
	manyWaitingText  = " waiting messages were not sent."
	stopRequestError = "Cannot stop the turn: "
)

func stopRows(key topicKey, number int) [][]bot.Button {
	data := stopPrefix + strconv.FormatInt(key.chatID, 10) + ":" +
		strconv.FormatInt(key.threadID, 10) + ":" + strconv.Itoa(number)

	return [][]bot.Button{{{Text: stopButton, Data: data}}}
}

func droppedText(count int) string {
	switch count {
	case 0:
		return ""
	case 1:
		return oneWaitingText
	}

	return " " + strconv.Itoa(count) + manyWaitingText
}

func outcomeOf(err error) string {
	if errors.Is(err, owned.ErrUnknownRequest) {
		return turnStoppedText
	}

	return sessionEndedOutcome
}

func (l *loop) stopTurn(live *liveSession) {
	if !live.busy {
		l.send(live.key.chatID, live.key.threadID, nothingRunsText)

		return
	}

	err := live.session.Interrupt()
	if err != nil {
		l.send(live.key.chatID, live.key.threadID, stopRequestError+err.Error())

		return
	}

	live.dropped += len(live.queue)
	live.queue = nil
}

func (l *loop) tapStop(ctx context.Context, callback bot.Callback) {
	fields := strings.Split(strings.TrimPrefix(callback.Data, stopPrefix), ":")
	if len(fields) != stopFields {
		l.answer(ctx, callback.ID, turnEndedText)

		return
	}

	chatID, chatErr := strconv.ParseInt(fields[0], 10, 64)
	threadID, threadErr := strconv.ParseInt(fields[1], 10, 64)
	live, found := l.live[topicKey{chatID: chatID, threadID: threadID}]

	if chatErr != nil || threadErr != nil || !found || callback.ChatID != chatID ||
		!live.busy || live.turn == nil || strconv.Itoa(live.turn.number) != fields[2] {
		l.answer(ctx, callback.ID, turnEndedText)

		return
	}

	l.answer(ctx, callback.ID, "")
	l.stopTurn(live)
}
