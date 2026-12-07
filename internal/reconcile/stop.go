package reconcile

import (
	"context"
	"strconv"
	"strings"

	"github.com/overpas/tgc/internal/bot"
)

const (
	stopPrefix       = "x:"
	stopButton       = "Stop"
	commandStop      = "stop"
	nothingRunsText  = "Nothing runs in this session."
	turnEndedText    = "This turn already ended."
	stoppedText      = "Stopped."
	stopFields       = 2
	oneWaitingText   = " 1 waiting message was not sent."
	manyWaitingText  = " waiting messages were not sent."
	stopRequestError = "Cannot stop the turn: "
)

func stopRows(live *liveSession, number int) [][]bot.Button {
	data := stopPrefix + strconv.Itoa(live.number) + ":" + strconv.Itoa(number)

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

	for _, live := range l.live {
		if strconv.Itoa(live.number) != fields[0] {
			continue
		}

		if !live.busy || live.turn == nil || strconv.Itoa(live.turn.number) != fields[1] {
			break
		}

		l.answer(ctx, callback.ID, "")
		l.stopTurn(live)

		return
	}

	l.answer(ctx, callback.ID, turnEndedText)
}
