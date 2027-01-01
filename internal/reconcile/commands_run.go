package reconcile

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	commandDoneText = " is done."
	commandWait     = 3 * time.Second
)

type DeskCommander interface {
	Commands(ctx context.Context, key string) ([]owned.Command, error)
	RunCommand(
		ctx context.Context, key, line string, done func(attached.CommandResult),
	) (bool, error)
}

func withoutEscape(text string) string {
	if strings.HasPrefix(text, "//") {
		return text[1:]
	}

	return text
}

func commandName(line string) string {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}

	return fields[0]
}

func (l *loop) runDeskCommand(
	ctx context.Context, desk *deskSession, messageID int64, line string,
) {
	text := "/" + line
	fresh := false

	handed := l.handOver(desk, handedText{
		text: text, messageID: messageID, marked: false, entered: false, forgetAtTurn: 0,
		origin: typed(), command: true,
	}, func() error {
		var err error

		fresh, err = l.options.DeskCommands.RunCommand(
			ctx, desk.key, line, func(result attached.CommandResult) {
				l.post(func() { l.commandResult(desk, messageID, text, result) })
			},
		)
		if err != nil {
			return fmt.Errorf("hand over the command: %w", err)
		}

		return nil
	})

	if handed && fresh {
		l.beginClear(desk)
	}
}

func runFailureText(err error) string {
	refusal, refused := errors.AsType[attached.RefusalError](err)
	if refused {
		return refusal.Text
	}

	return deskNotReachedText
}

func (l *loop) commandResult(
	desk *deskSession, messageID int64, text string, result attached.CommandResult,
) {
	if l.desks.sessions[desk.key] != desk {
		return
	}

	var run *clearRun
	if result.Fresh {
		run = l.endClearRun(desk)
	}

	switch {
	case !result.Entered:
		l.dropHandedCommand(desk, text, messageID)

		failure := deskNotReachedText
		if result.Refusal != "" {
			failure = result.Refusal
		}

		l.sendNotice(desk.topic, failure)
	case result.Fresh:
		l.dropHandedCommand(desk, text, messageID)
		l.finishDeskClear(desk, run, result.SessionID)
	case strings.TrimSpace(result.Text) != "":
		l.dropHandedCommand(desk, text, messageID)
		l.sendMarkdown(desk.topic, result.Text)
	default:
		time.AfterFunc(l.commandWait, func() {
			l.post(func() { l.finishQuietCommand(desk, messageID, text) })
		})
	}
}

func (l *loop) finishQuietCommand(desk *deskSession, messageID int64, text string) {
	if l.desks.sessions[desk.key] == desk && l.dropHandedCommand(desk, text, messageID) {
		l.sendNotice(desk.topic, "/"+commandName(strings.TrimPrefix(text, "/"))+commandDoneText)
	}
}

func (l *loop) dropHandedCommand(desk *deskSession, text string, messageID int64) bool {
	index := slices.IndexFunc(desk.handed, func(handed handedText) bool {
		return handed.command && handed.text == text && handed.messageID == messageID
	})
	if index < 0 {
		return false
	}

	l.removeHanded(desk, index)

	return true
}
