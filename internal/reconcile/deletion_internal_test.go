package reconcile

import (
	"testing"
	"time"

	"github.com/overpas/tgc/internal/store"
)

func TestDueForDeletionNeedsAnEndedSessionPastItsKeepTime(t *testing.T) {
	t.Parallel()

	ended := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		status   store.SessionStatus
		now      time.Time
		keepDays int
		want     bool
	}{
		{"before the day", store.StatusEnded, ended.AddDate(0, 0, 13), 14, false},
		{"at the day", store.StatusEnded, ended.AddDate(0, 0, 14), 14, true},
		{"never", store.StatusEnded, ended.AddDate(0, 0, 400), 0, false},
		{"paused never counts down", store.StatusPaused, ended.AddDate(0, 0, 400), 14, false},
		{"open never counts down", store.StatusOpen, ended.AddDate(0, 0, 400), 14, false},
	}

	for _, test := range tests {
		found := store.Session{
			ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: "n", Status: test.status,
			StartedAt: ended, EndedAt: ended, ProcessID: 0, ProgressMessageID: 0, Prompted: false,
		}

		got := dueForDeletion(found, test.now, test.keepDays)

		if got != test.want {
			t.Fatalf("%s: dueForDeletion() = %v, want %v", test.name, got, test.want)
		}
	}
}
