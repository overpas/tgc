package reconcile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/received"
	"github.com/overpas/tgc/internal/store"
)

func TestDueForDeletionNeedsAnEndedSessionPastItsKeepTime(t *testing.T) {
	t.Parallel()

	ended := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	keep := store.Settings{
		Folders: 0, KeepDays: 14, KeepForever: false,
		OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
	}
	forever := store.Settings{
		Folders: 0, KeepDays: 14, KeepForever: true,
		OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
	}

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
			ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
			StatusLine: store.StatusLine{
				MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
			},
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
	ended := store.Session{
		ID: "ended-1", Folder: folder, ChatID: deskChat, ThreadID: deskThread, TopicName: "n",
		Status: store.StatusEnded, StartedAt: time.Now(), EndedAt: time.Now(), ProcessID: 0,
		ProgressMessageID: 0, Prompted: true, Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false,
		WorkFolder:        "",
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}
	other := ended
	other.ID = "other"
	other.ThreadID = deskThread + 1

	kept, keptErr := received.Save(other, "a.txt", func(io.Writer) error { return nil })
	gone, goneErr := received.Save(ended, "a.txt", func(io.Writer) error { return nil })

	if keptErr != nil || goneErr != nil {
		t.Fatal(keptErr, goneErr)
	}

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: nil, Account: nil, SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{ended},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.finishDeletion("ended-1", deskChat, nil)

	_, goneStat := os.Stat(gone)
	_, keptStat := os.Stat(kept)

	if !errors.Is(goneStat, os.ErrNotExist) || keptStat != nil || current.record("ended-1") != nil {
		t.Fatalf("stat %v and %v, record %v, want only the other session's file kept",
			goneStat, keptStat, current.record("ended-1"))
	}
}

func TestFinishedDeletionDeletesTheFilesOfADeskSessionThatMovedOn(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	worktree := t.TempDir()
	before := store.Session{
		ID: "local_k", Folder: folder, ChatID: deskChat, ThreadID: deskThread, TopicName: "n",
		Status: store.StatusEnded, StartedAt: time.Now(), EndedAt: time.Now(), ProcessID: 0,
		ProgressMessageID: 0, Prompted: true, Desk: true, ConversationID: "conv-1", StartID: "",
		FreshConversation: false,
		WorkFolder:        "",
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}
	after := before
	after.ConversationID = "conv-2"
	after.WorkFolder = worktree

	first, firstErr := received.Save(before, "a.txt", func(io.Writer) error { return nil })
	second, secondErr := received.Save(after, "b.txt", func(io.Writer) error { return nil })

	if firstErr != nil || secondErr != nil {
		t.Fatal(firstErr, secondErr)
	}

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: nil, Account: nil, SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{after},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.finishDeletion("local_k", deskChat, nil)

	_, firstStat := os.Stat(first)
	_, secondStat := os.Stat(second)

	if !errors.Is(firstStat, os.ErrNotExist) || !errors.Is(secondStat, os.ErrNotExist) {
		t.Fatalf("stat %v and %v, want the files of both folders gone", firstStat, secondStat)
	}
}

func TestFinishedDeletionDeletesTheFilesOfAWorktreeThatTheSessionLeft(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	firstTree := t.TempDir()
	secondTree := t.TempDir()
	inFirst := store.Session{
		ID: "local_k", Folder: folder, ChatID: deskChat, ThreadID: deskThread, TopicName: "n",
		Status: store.StatusEnded, StartedAt: time.Now(), EndedAt: time.Now(), ProcessID: 0,
		ProgressMessageID: 0, Prompted: true, Desk: true, ConversationID: "conv-1", StartID: "",
		FreshConversation: false,
		WorkFolder:        firstTree,
		OwnerNamed:        false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}
	inSecond := inFirst
	inSecond.WorkFolder = secondTree

	first, firstErr := received.Save(inFirst, "a.txt", func(io.Writer) error { return nil })
	second, secondErr := received.Save(inSecond, "b.txt", func(io.Writer) error { return nil })

	if firstErr != nil || secondErr != nil {
		t.Fatal(firstErr, secondErr)
	}

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: nil, Account: nil, SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{inSecond},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.files.remember("local_k", []string{first, second})
	current.finishDeletion("local_k", deskChat, nil)

	_, firstStat := os.Stat(first)
	_, secondStat := os.Stat(second)
	_, rootStat := os.Stat(filepath.Join(firstTree, ".tgc-files"))

	if !errors.Is(firstStat, os.ErrNotExist) || !errors.Is(secondStat, os.ErrNotExist) ||
		!errors.Is(rootStat, os.ErrNotExist) {
		t.Fatalf("stat %v, %v and %v, want both worktrees clean", firstStat, secondStat, rootStat)
	}
}
