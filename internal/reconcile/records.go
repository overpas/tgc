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

func (l *loop) hasSession(topic topicKey) bool {
	return l.live[topic] != nil || l.recordAt(topic) != nil
}

func newRecord(sessionID, folder string, topic topicKey, name string) store.Session {
	return store.Session{
		ID: sessionID, Folder: folder, ChatID: topic.chatID, ThreadID: topic.threadID,
		TopicName: name, Status: store.StatusOpen, StartedAt: time.Now(), EndedAt: time.Time{},
		ProcessID: 0, ProgressMessageID: 0, Prompted: false, Desk: false,
		ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}
}

func shownName(found store.Session) string {
	if found.TopicName == "" {
		return newSessionTitle
	}

	return found.TopicName
}

func (l *loop) saveState() {
	err := l.options.SaveState(l.state)
	if err != nil {
		l.reportf("Cannot save the state: %v", err)
	}
}

func (l *loop) forget(sessionID string) {
	if found := l.record(sessionID); found != nil {
		topic := topicKey{chatID: found.ChatID, threadID: found.ThreadID}
		delete(l.renamedByTgc, topic)
		delete(l.statuses.messages, topic)
	}

	l.state.Sessions = slices.DeleteFunc(l.state.Sessions, func(other store.Session) bool {
		return other.ID == sessionID
	})

	l.saveState()
}

func (l *loop) forgetChat(chatID int64) {
	maps.DeleteFunc(l.renamedByTgc, func(topic topicKey, _ bool) bool {
		return topic.chatID == chatID
	})
	maps.DeleteFunc(l.statuses.messages, func(topic topicKey, _ *statusMessage) bool {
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
	found.StartID = ""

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
	if found == nil || found.Prompted && !found.FreshConversation {
		return
	}

	found.Prompted = true
	found.FreshConversation = false

	l.saveState()
}
