package reconcile

import (
	"maps"
	"slices"
	"time"

	"github.com/overpas/tgc/internal/store"
)

func (l *loop) record(id string) *store.Session {
	for index := range l.state.Sessions {
		if l.state.Sessions[index].ID == id {
			return &l.state.Sessions[index]
		}
	}

	return nil
}

func (l *loop) recordAt(key topicKey) *store.Session {
	for index := range l.state.Sessions {
		found := &l.state.Sessions[index]
		if found.ChatID == key.chatID && found.ThreadID == key.threadID {
			return found
		}
	}

	return nil
}

func (l *loop) saveState() {
	err := l.options.SaveState(l.state)
	if err != nil {
		l.reportf("Cannot save the state: %v", err)
	}
}

func (l *loop) forget(id string) {
	l.state.Sessions = slices.DeleteFunc(l.state.Sessions, func(other store.Session) bool {
		return other.ID == id
	})

	l.saveState()
}

func (l *loop) forgetChat(chatID int64) {
	for key, live := range maps.All(l.live) {
		if key.chatID == chatID {
			l.dropLive(live)
		}
	}

	l.state.Sessions = slices.DeleteFunc(l.state.Sessions, func(other store.Session) bool {
		return other.ChatID == chatID
	})

	l.saveState()
}

func applyStatus(found *store.Session, status store.SessionStatus, processID int) {
	found.Status = status
	found.ProcessID = processID
	found.ProgressMessageID = 0

	if status == store.StatusEnded {
		found.EndedAt = time.Now()
	}
}

func (l *loop) setStatus(id string, status store.SessionStatus) {
	found := l.record(id)
	if found == nil {
		return
	}

	applyStatus(found, status, 0)

	l.saveState()
}

func (l *loop) reopen(id string, processID int) {
	found := l.record(id)
	if found == nil {
		return
	}

	applyStatus(found, store.StatusOpen, processID)

	l.saveState()
}

func (l *loop) recordProgress(sent progressSent) {
	live := l.live[sent.key]
	if live == nil || live.turn != sent.turn {
		return
	}

	found := l.record(live.id)
	if found == nil {
		return
	}

	found.ProgressMessageID = sent.messageID

	l.saveState()
}

func (l *loop) clearProgress(id string) {
	found := l.record(id)
	if found == nil || found.ProgressMessageID == 0 {
		return
	}

	found.ProgressMessageID = 0

	l.saveState()
}

func (l *loop) dropTopic(key topicKey) {
	live := l.live[key]

	if live != nil {
		l.dropLive(live)
		l.forget(live.id)

		return
	}

	found := l.recordAt(key)
	if found != nil {
		l.forget(found.ID)
	}
}

func (l *loop) dropLive(live *liveSession) {
	live.closing = true
	live.session.Stop()

	delete(l.live, live.key)
	l.discardRequests(live)
}

func (l *loop) discardRequests(live *liveSession) {
	maps.DeleteFunc(l.pending, func(_ string, request *pendingRequest) bool {
		return request.live == live
	})
	maps.DeleteFunc(l.questions, func(_ string, asked *pendingQuestion) bool {
		return asked.live == live
	})
	maps.DeleteFunc(l.plans, func(_ string, asked *pendingPlan) bool { return asked.live == live })
	maps.DeleteFunc(l.pickers, func(_ string, chosen *picker) bool { return chosen.live == live })
}
