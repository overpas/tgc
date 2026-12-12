package reconcile

import (
	"errors"
	"io"
	"os"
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

func TestFinishedDeletionOfATopicDeletesTheFilesOfItsSession(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()

	kept, keptErr := store.SaveFile(folder, "other", "a.txt", func(io.Writer) error { return nil })
	gone, goneErr := store.SaveFile(folder, "ended-1", "a.txt", func(io.Writer) error { return nil })

	if keptErr != nil || goneErr != nil {
		t.Fatal(keptErr, goneErr)
	}

	current := newLoop(Options{
		Bot: nil, Account: nil, SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{{
				ID: "ended-1", Folder: folder, ChatID: deskChat, ThreadID: deskThread, TopicName: "n",
				Status: store.StatusEnded, StartedAt: time.Now(), EndedAt: time.Now(), ProcessID: 0,
				ProgressMessageID: 0, Prompted: true, Desk: false, ConversationID: "", WorkFolder: "",
			}},
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
	})

	current.finishDeletion("ended-1", deskChat, nil)

	_, goneStat := os.Stat(gone)
	_, keptStat := os.Stat(kept)

	if !errors.Is(goneStat, os.ErrNotExist) || keptStat != nil || current.record("ended-1") != nil {
		t.Fatalf("stat %v and %v, record %v, want only the other session's file kept",
			goneStat, keptStat, current.record("ended-1"))
	}
}
