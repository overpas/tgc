package reconcile

import (
	"slices"

	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const clearedText = "Claude started fresh. It no longer knows the earlier conversation."

type clearRun struct {
	missed  bool
	pending int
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
		run = &clearRun{missed: false, pending: 0}
		l.desks.clearing[desk] = run
	}

	run.pending++
}

func (l *loop) endClearRun(desk *deskSession) {
	run := l.desks.clearing[desk]
	if run == nil {
		return
	}

	run.pending--
	run.missed = false

	if run.pending == 0 {
		delete(l.desks.clearing, desk)
	}
}

func (l *loop) finishDeskClear(desk *deskSession, result attached.CommandResult) {
	if result.Key != "" {
		l.rekeyDesk(desk, result.Key)
	}

	found := l.record(desk.key)
	if found != nil && result.SessionID != "" && found.ConversationID != result.SessionID {
		startFresh(found, result.SessionID)
		l.saveState()
	}

	l.sendNotice(desk.topic, clearedText)
}

func (l *loop) confirmConversation(desk *deskSession, event attached.Event) {
	found := l.record(desk.key)
	if found != nil && found.FreshConversation && found.ConversationID == event.SessionID &&
		event.WorkFolder != "" {
		l.markPrompted(desk.key)
	}
}

func (l *loop) confirmStoredConversation(found *store.Session) {
	if found.Desk && found.FreshConversation &&
		owned.HasConversation(l.options.Home, found.ConversationID) {
		l.markPrompted(found.ID)
	}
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

	for desk := range l.desks.clearing {
		found := l.record(desk.key)
		if found != nil && found.ProcessID == event.ProcessID {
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
	startFresh(found, found.ConversationID)

	l.files.move(old, sessionID)
	l.saveState()
}
