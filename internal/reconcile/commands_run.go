package reconcile

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	clearCommand       = "clear"
	clearedText        = "Claude started fresh. It no longer knows the earlier conversation."
	unknownCommandText = "This session has no command /"
	commandDoneText    = " is done."
	commandWait        = 3 * time.Second
)

type DeskCommander interface {
	Commands(ctx context.Context, key string) ([]owned.Command, error)
	RunCommand(
		ctx context.Context, key, line string, done func(attached.CommandResult),
	) error
}

type clearRun struct {
	terminal bool
	missed   bool
}

func sessionText(text string) string {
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
	queued := desk.working() || desk.waiting || len(desk.handed) > 0

	desk.handed = append(desk.handed, handedText{
		text: text, messageID: messageID, marked: false, entered: false, forgetAtTurn: 0,
		origin: typed(), command: true,
	})

	if commandName(line) == clearCommand {
		found := l.record(desk.key)
		l.desks.clearing[desk] = &clearRun{
			terminal: found != nil && found.ConversationID == desk.key, missed: false,
		}
	}

	err := l.options.DeskCommands.RunCommand(
		ctx, desk.key, line, func(result attached.CommandResult) {
			l.post(func() { l.commandResult(desk, messageID, text, result) })
		},
	)
	if err != nil {
		l.dropHandedCommand(desk, text, messageID)
		delete(l.desks.clearing, desk)
		l.sendNotice(desk.topic, runFailureText(err))

		return
	}

	if queued {
		desk.handed[len(desk.handed)-1].marked = true
		l.markWaitingMessage(desk.topic, messageID)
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

	name := commandName(strings.TrimPrefix(text, "/"))

	var run *clearRun
	if name == clearCommand {
		run = l.desks.clearing[desk]
		delete(l.desks.clearing, desk)
	}

	switch {
	case !result.Entered:
		l.dropHandedCommand(desk, text, messageID)

		failure := deskNotReachedText
		if result.Unknown {
			failure = unknownCommandText + name + "."
		}

		l.sendNotice(desk.topic, failure)
	case name == clearCommand:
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

	dropped := desk.handed[index]
	desk.handed = slices.Delete(desk.handed, index, index+1)

	l.unmarkHanded(desk, dropped)

	return true
}

func (l *loop) finishDeskClear(desk *deskSession, run *clearRun, sessionID string) {
	if sessionID != "" && run != nil && run.terminal {
		l.rekeyDesk(desk, sessionID)
	}

	found := l.record(desk.key)
	if found != nil {
		if sessionID != "" {
			found.ConversationID = sessionID
		}

		found.Prompted = false

		l.saveState()
	}

	l.sendNotice(desk.topic, clearedText)
}

func (l *loop) rekeyDesk(desk *deskSession, key string) {
	old := desk.key
	if old == key {
		return
	}

	if found := l.record(old); found != nil {
		found.ID = key
		found.ConversationID = key
		found.Prompted = false
	}

	desk.key = key

	delete(l.desks.sessions, old)
	l.desks.sessions[key] = desk

	if l.desks.unlisted[old] {
		l.desks.relist(old)
		l.desks.unlist(key)
	}

	l.desks.clearRetry(old)
	l.files.move(old, key)

	for _, request := range l.desks.permissions {
		if request.deskKey == old {
			request.deskKey = key
		}
	}

	l.saveState()
}

func (l *loop) adoptCleared(event attached.Event) {
	if event.Kind == attached.EventEnd || event.ProcessID == 0 ||
		l.desks.sessions[event.Key] != nil {
		return
	}

	for desk, run := range l.desks.clearing {
		found := l.record(desk.key)
		if run.terminal && found != nil && found.ProcessID == event.ProcessID {
			l.rekeyDesk(desk, event.Key)

			return
		}
	}
}

func (l *loop) endsClearedConversation(desk *deskSession, event attached.Event) bool {
	if event.Kind != attached.EventEnd || event.Text != attached.EndedByClear {
		return false
	}

	found := l.record(desk.key)

	return l.desks.clearing[desk] != nil || found != nil && found.ConversationID != event.SessionID
}

func (l *loop) toleratesMissingDesk(desk *deskSession) bool {
	run := l.desks.clearing[desk]
	if run == nil || run.missed {
		return false
	}

	run.missed = true

	return true
}

func (l *loop) followClear(live *liveSession, sessionID string) {
	old := live.id
	live.id = sessionID
	live.prompted = false
	live.cleared = true

	found := l.record(old)
	if found == nil {
		return
	}

	if found.StartID == "" {
		found.StartID = old
	}

	found.ID = sessionID
	found.Prompted = false
	found.OwnerNamed = found.OwnerNamed ||
		found.TopicName != "" && found.TopicName != newSessionTitle

	l.files.move(old, sessionID)
	l.saveState()
}
