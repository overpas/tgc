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

func (l *loop) forget(sessionID string) {
	if found := l.record(sessionID); found != nil {
		delete(l.renamedTopics, topicKey{chatID: found.ChatID, threadID: found.ThreadID})
	}

	l.state.Sessions = slices.DeleteFunc(l.state.Sessions, func(other store.Session) bool {
		return other.ID == sessionID
	})

	l.saveState()
}

func (l *loop) forgetChat(chatID int64) {
	maps.DeleteFunc(l.renamedTopics, func(topic topicKey, _ bool) bool {
		return topic.chatID == chatID
	})

	l.state.Sessions = slices.DeleteFunc(l.state.Sessions, func(other store.Session) bool {
		return other.ChatID == chatID
	})

	l.saveState()
}

func applyStatus(found *store.Session, status store.SessionStatus, processID int) {
	found.Status = status
	found.ProcessID = processID
	found.ProgressMessageID = 0

	found.EndedAt = time.Time{}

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

func (l *loop) markRunning(id string, processID int) {
	found := l.record(id)
	if found == nil {
		return
	}

	applyStatus(found, store.StatusOpen, processID)

	l.saveState()
}

func (l *loop) recordProgress(key topicKey, current *turn, messageID int64) {
	id := l.turnOwner(key, current)
	if id == "" {
		return
	}

	found := l.record(id)
	if found == nil {
		return
	}

	found.ProgressMessageID = messageID

	l.saveState()
}

func (l *loop) turnOwner(key topicKey, current *turn) string {
	live := l.live[key]
	if live != nil && live.turn == current {
		return live.id
	}

	for _, desk := range l.desks.sessions {
		if desk.topic == key && desk.turn == current {
			return desk.key
		}
	}

	return ""
}

func (l *loop) clearProgress(id string) {
	found := l.record(id)
	if found == nil || found.ProgressMessageID == 0 {
		return
	}

	found.ProgressMessageID = 0

	l.saveState()
}

func (l *loop) markPrompted(id string) {
	found := l.record(id)
	if found == nil || found.Prompted {
		return
	}

	found.Prompted = true

	l.saveState()
}
