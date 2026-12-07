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
		delete(l.deleteRetry, done.id)
		l.forget(done.id)

		return
	}

	l.deleteRetry[done.id] = time.Now().Add(deleteRetryWait)
}
