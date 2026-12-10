package reconcile

import (
	"testing"
	"time"

	"github.com/overpas/tgc/internal/store"
)

func TestDueForDeletionNeedsAnEndedSessionPastItsKeepTime(t *testing.T) {
	t.Parallel()

	ended := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	keep := store.Settings{Folders: 0, KeepDays: 14, KeepForever: false}
	forever := store.Settings{Folders: 0, KeepDays: 14, KeepForever: true}

	tests := []struct {
		name     string
		status   store.SessionStatus
		now      time.Time
		settings store.Settings
		want     bool
	}{
		{"before the day", store.StatusEnded, ended.AddDate(0, 0, 13), keep, false},
		{"at the day", store.StatusEnded, ended.AddDate(0, 0, 14), keep, true},
		{"never", store.StatusEnded, ended.AddDate(0, 0, 400), forever, false},
		{"paused never counts down", store.StatusPaused, ended.AddDate(0, 0, 400), keep, false},
		{"open never counts down", store.StatusOpen, ended.AddDate(0, 0, 400), keep, false},
	}

	for _, test := range tests {
		found := store.Session{
			ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: "n", Status: test.status,
			StartedAt: ended, EndedAt: ended, ProcessID: 0, ProgressMessageID: 0, Prompted: false,
			Desk:           false,
			ConversationID: "", WorkFolder: "",
		}

		got := dueForDeletion(found, test.now, test.settings)

		if got != test.want {
			t.Fatalf("%s: dueForDeletion() = %v, want %v", test.name, got, test.want)
		}
	}
}
