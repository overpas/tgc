package reconcile

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const dayFormat = "2 Jan"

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

func (l *loop) setStatus(id string, status store.SessionStatus) {
	found := l.record(id)
	if found == nil {
		return
	}

	found.Status = status
	found.ProcessID = 0
	found.ProgressMessageID = 0

	if status == store.StatusEnded {
		found.EndedAt = time.Now()
	}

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

func deletionTime(ended time.Time, keepDays int) time.Time {
	return ended.AddDate(0, 0, keepDays)
}

func dueForDeletion(found store.Session, now time.Time, keepDays int) bool {
	return keepDays > 0 && found.Status == store.StatusEnded &&
		!now.Before(deletionTime(found.EndedAt, keepDays))
}

func deletionSentence(found store.Session, keepDays int) string {
	if keepDays == 0 {
		return ""
	}

	return " This topic will be deleted on " +
		deletionTime(found.EndedAt, keepDays).Format(dayFormat) + "."
}

func (l *loop) endNote(reason string, found store.Session) string {
	return resumeNote(
		reason+deletionSentence(found, l.options.Settings.KeepDays), found.Folder, found.ID,
	)
}

func (l *loop) pauseSession(live *liveSession) {
	delete(l.live, live.key)

	l.closeRequests(live, tgcStoppedText)
	l.endProgress(live, bot.ProgressStopped)
	l.send(
		live.key.chatID, live.key.threadID, pausedText+droppedText(live.dropped+len(live.queue)),
	)
	l.setStatus(live.id, store.StatusPaused)
}

func (l *loop) recoverSessions(ctx context.Context) {
	for index := range l.state.Sessions {
		found := &l.state.Sessions[index]
		if found.Status != store.StatusOpen {
			continue
		}

		if found.ProcessID != 0 {
			owned.StopLeftover(ctx, found.ProcessID, found.ID)
		}

		if found.ProgressMessageID != 0 {
			err := l.sends.EditMessage(found.ChatID, found.ProgressMessageID, crashedProgress)
			if err != nil {
				l.reportf("Cannot edit the progress message: %v", err)
			}
		}

		l.send(found.ChatID, found.ThreadID, pausedText)

		found.Status = store.StatusPaused
		found.ProcessID = 0
		found.ProgressMessageID = 0
	}

	l.saveState()
}

func (l *loop) deleteDue() {
	keep := l.options.Settings.KeepDays
	now := time.Now()

	for _, found := range slices.Clone(l.state.Sessions) {
		if !dueForDeletion(found, now, keep) || l.deleting[found.ID] {
			continue
		}

		l.deleting[found.ID] = true

		sessionID := found.ID

		err := l.sends.DeleteTopic(found.ChatID, found.ThreadID, func(err error) {
			select {
			case l.deletions <- deletion{id: sessionID, err: err}:
			case <-l.quit:
			}
		})
		if err != nil {
			delete(l.deleting, sessionID)
			l.reportf("Cannot delete the topic: %v", err)
		}
	}
}

func (l *loop) finishDeletion(done deletion) {
	delete(l.deleting, done.id)

	if done.err == nil || errors.Is(done.err, bot.ErrTopicGone) ||
		errors.Is(done.err, bot.ErrChatGone) {
		l.forget(done.id)
	}
}

func (l *loop) dropTopic(key topicKey) {
	live := l.live[key]

	if live != nil {
		live.closing = true
		live.session.Stop()

		delete(l.live, key)
		l.discardRequests(live)
		l.forget(live.id)

		return
	}

	found := l.recordAt(key)
	if found != nil {
		l.forget(found.ID)
	}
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
