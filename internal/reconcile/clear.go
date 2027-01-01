package reconcile

import (
	"slices"

	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const clearedText = "Claude started fresh. It no longer knows the earlier conversation."

type clearRun struct {
	terminal bool
	missed   bool
	pending  int
}

func startsFresh(commands []owned.Command, text string) bool {
	name := commandName(text)

	return slices.ContainsFunc(commands, func(command owned.Command) bool {
		return command.StartsFresh() && name == "/"+command.Name
	})
}

func startFresh(found *store.Session, conversationID string) {
	found.ConversationID = conversationID
	found.Prompted = false
	found.FreshConversation = true
}

func (l *loop) beginClear(desk *deskSession) {
	run := l.desks.clearing[desk]
	if run == nil {
		found := l.record(desk.key)
		run = &clearRun{
			terminal: found != nil && found.ConversationID == desk.key, missed: false, pending: 0,
		}
		l.desks.clearing[desk] = run
	}

	run.pending++
}

func (l *loop) endClearRun(desk *deskSession) *clearRun {
	run := l.desks.clearing[desk]
	if run == nil {
		return nil
	}

	run.pending--
	run.missed = false

	if run.pending == 0 {
		delete(l.desks.clearing, desk)
	}

	return run
}

func (l *loop) finishDeskClear(desk *deskSession, run *clearRun, sessionID string) {
	if sessionID != "" && run != nil && run.terminal {
		l.rekeyDesk(desk, sessionID)
	}

	found := l.record(desk.key)
	if found != nil && sessionID != "" && found.ConversationID != sessionID {
		startFresh(found, sessionID)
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
		startFresh(found, key)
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

func endsDesk(event attached.Event) bool {
	return event.Kind == attached.EventEnd || event.Kind == attached.EventClearEnd
}

func (l *loop) adoptCleared(event attached.Event) {
	if endsDesk(event) || event.ProcessID == 0 || l.desks.sessions[event.Key] != nil {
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
	if event.Kind != attached.EventClearEnd {
		return false
	}

	found := l.record(desk.key)

	return l.desks.clearing[desk] != nil || found != nil && found.ConversationID != event.SessionID
}

func (l *loop) useToleratedMiss(desk *deskSession) bool {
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
	found.FreshConversation = true

	l.files.move(old, sessionID)
	l.saveState()
}
