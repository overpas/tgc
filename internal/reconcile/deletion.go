package reconcile

import (
	"errors"
	"slices"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/store"
)

const (
	dayFormat       = "2 Jan"
	deleteRetryWait = time.Hour
)

func deletionDay(ended time.Time, keepDays int) (time.Time, bool) {
	if keepDays == 0 {
		return time.Time{}, false
	}

	return ended.AddDate(0, 0, keepDays), true
}

func dueForDeletion(found store.Session, now time.Time, keepDays int) bool {
	day, scheduled := deletionDay(found.EndedAt, keepDays)

	return scheduled && found.Status == store.StatusEnded && !now.Before(day)
}

func deletionSentence(found store.Session, keepDays int) string {
	day, scheduled := deletionDay(found.EndedAt, keepDays)
	if !scheduled {
		return ""
	}

	return " This topic will be deleted on " + day.Format(dayFormat) + "."
}

func (l *loop) endNote(reason string, found store.Session) string {
	return resumeNote(
		reason+deletionSentence(found, l.options.Settings.KeepDays), found.Folder, found.ID,
	)
}

func (l *loop) deleteDue() {
	keep := l.options.Settings.KeepDays
	now := time.Now()

	for _, found := range slices.Clone(l.state.Sessions) {
		if !dueForDeletion(found, now, keep) || l.deleting[found.ID] ||
			now.Before(l.deleteRetry[found.ID]) {
			continue
		}

		l.deleting[found.ID] = true

		sessionID, chatID := found.ID, found.ChatID

		err := l.sends.DeleteTopic(found.ChatID, found.ThreadID, func(err error) {
			l.post(func() { l.finishDeletion(sessionID, chatID, err) })
		})
		if err != nil {
			delete(l.deleting, sessionID)
			l.reportf("Cannot delete the topic: %v", err)
		}
	}
}

func (l *loop) finishDeletion(sessionID string, chatID int64, err error) {
	delete(l.deleting, sessionID)

	switch {
	case errors.Is(err, bot.ErrChatGone):
		delete(l.deleteRetry, sessionID)
		l.dropChat(chatID)
	case err == nil || errors.Is(err, bot.ErrTopicGone):
		delete(l.deleteRetry, sessionID)
		l.forget(sessionID)
	default:
		l.deleteRetry[sessionID] = time.Now().Add(deleteRetryWait)
	}
}
