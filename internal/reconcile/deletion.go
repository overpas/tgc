package reconcile

import (
	"errors"
	"slices"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/received"
	"github.com/overpas/tgc/internal/store"
)

const (
	dayFormat       = "2 Jan"
	deleteRetryWait = time.Hour
)

type deletionTracker struct {
	inProgress map[string]bool
	retryAt    map[string]time.Time
}

func newDeletionTracker() deletionTracker {
	return deletionTracker{inProgress: map[string]bool{}, retryAt: map[string]time.Time{}}
}

func dueForDeletion(found store.Session, now time.Time, settings store.Settings) bool {
	day, scheduled := settings.DeletionDay(found.EndedAt)

	return scheduled && found.Status == store.StatusEnded && !now.Before(day)
}

func deletionSentence(found store.Session, settings store.Settings) string {
	day, scheduled := settings.DeletionDay(found.EndedAt)
	if !scheduled {
		return ""
	}

	return " This topic will be deleted on " + day.Format(dayFormat) + "."
}

func (l *loop) endNote(reason string, found store.Session) string {
	return resumeNote(
		reason+deletionSentence(found, l.settings.inUse), found.RunFolder(), found.ID,
	)
}

func (l *loop) deleteDue() {
	settings := l.settings.inUse
	now := time.Now()

	for _, found := range slices.Clone(l.state.Sessions) {
		if dueForDeletion(found, now, settings) {
			l.deleteTopic(found, now)
		}
	}
}

func (l *loop) deleteTopic(found store.Session, now time.Time) {
	if l.deletions.inProgress[found.ID] || now.Before(l.deletions.retryAt[found.ID]) ||
		l.openings.holds(topicKey{chatID: found.ChatID, threadID: found.ThreadID}) {
		return
	}

	l.deletions.inProgress[found.ID] = true

	sessionID, chatID := found.ID, found.ChatID

	err := l.sends.DeleteTopic(found.ChatID, found.ThreadID, func(err error) {
		l.post(func() { l.finishDeletion(sessionID, chatID, err) })
	})
	if err != nil {
		delete(l.deletions.inProgress, sessionID)
		l.reportf("Cannot delete the topic: %v", err)
	}
}

func (l *loop) finishDeletion(sessionID string, chatID int64, err error) {
	delete(l.deletions.inProgress, sessionID)

	switch {
	case errors.Is(err, bot.ErrChatGone):
		delete(l.deletions.retryAt, sessionID)
		l.dropChat(chatID)
	case err == nil || errors.Is(err, bot.ErrTopicGone):
		delete(l.deletions.retryAt, sessionID)
		l.removeFiles(sessionID)
		l.forget(sessionID)
	default:
		l.deletions.retryAt[sessionID] = time.Now().Add(deleteRetryWait)
	}
}

func (l *loop) removeFiles(sessionID string) {
	found := l.record(sessionID)
	if found == nil {
		return
	}

	err := received.RemoveTopic(*found, l.files.take(found.ID))
	if err != nil {
		l.reportf("Cannot delete the received files of a topic: %v", err)
	}
}
