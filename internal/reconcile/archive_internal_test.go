package reconcile

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/received"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

func TestArchivedSessionThatDoesNotRunLosesItsTopicAndItsFiles(t *testing.T) {
	t.Parallel()

	since := time.Now().Add(-24 * time.Hour)
	archivedAt := since.Add(time.Hour)

	tests := []struct {
		name       string
		status     store.SessionStatus
		archives   map[string]time.Time
		forever    bool
		opening    bool
		starting   bool
		wantDelete bool
	}{
		{
			name: "ended and archived", status: store.StatusEnded,
			archives: map[string]time.Time{"a": archivedAt}, forever: false, opening: false,
			starting: false, wantDelete: true,
		},
		{
			name: "paused and archived", status: store.StatusPaused,
			archives: map[string]time.Time{"a": archivedAt}, forever: false, opening: false,
			starting: false, wantDelete: true,
		},
		{
			name: "an open session", status: store.StatusOpen,
			archives: map[string]time.Time{"a": archivedAt}, forever: false, opening: false,
			starting: false, wantDelete: false,
		},
		{
			name: "not archived", status: store.StatusEnded,
			archives: map[string]time.Time{}, forever: false, opening: false,
			starting: false, wantDelete: false,
		},
		{
			name: "topics are kept for good", status: store.StatusEnded,
			archives: map[string]time.Time{"a": archivedAt}, forever: true, opening: false,
			starting: false, wantDelete: false,
		},
		{
			name: "archived before the first start", status: store.StatusEnded,
			archives: map[string]time.Time{"a": since.Add(-time.Hour)}, forever: false, opening: false,
			starting: false, wantDelete: false,
		},
		{
			name: "a window opens", status: store.StatusEnded,
			archives: map[string]time.Time{"a": archivedAt}, forever: false, opening: true,
			starting: false, wantDelete: false,
		},
		{
			name: "the desk session starts", status: store.StatusEnded,
			archives: map[string]time.Time{"a": archivedAt}, forever: false, opening: false,
			starting: true, wantDelete: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			found := store.Session{
				StartID: "", FreshConversation: false,
				ID: "a", Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread, TopicName: "n",
				Status: test.status, StartedAt: since, EndedAt: time.Now(), ProcessID: 0,
				ProgressMessageID: 0, Prompted: true, Desk: false, ConversationID: "", WorkFolder: "",
				OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "",
					Branch: "",
				},
			}

			file, err := received.Save(found, "a.txt", func(io.Writer) error { return nil })
			if err != nil {
				t.Fatal(err)
			}

			current := newLoop(Options{
				DeskCommands: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{},
					Sessions: []store.Session{found}, ArchivesSince: since,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: test.forever,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskArchived: func(context.Context, []attached.StoppedSession) map[string]time.Time {
					return test.archives
				},
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
				SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
			})
			topic := topicKey{chatID: deskChat, threadID: deskThread}

			if test.opening {
				current.openings.topics[topic] = &deskOpening{
					topic: topic, folder: "", conversationID: "a", buttonMessage: 0,
					cancel: nil, until: time.Now().Add(time.Hour),
				}
			}

			if test.starting {
				current.desks.starts["a"] = []attached.Event{{
					Questions: nil, Dialog: nil,
					SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
					Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
					Kind: attached.EventPrompt, Key: "a", SessionID: "a", Folder: "/p",
					Name: "n", ProcessID: 0, Text: "", Step: attached.Step{Tool: "", Detail: ""},
					Notice: attached.Notice{Line: "", Detail: ""},
				}}
			}

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.deleteArchived(t.Context())

			for len(current.deletions.inProgress) > 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the deletion never ended")
				}
			}

			_, statErr := os.Stat(file)
			deleted := len(fake.all(methodDelete)) == 1 && current.record("a") == nil &&
				errors.Is(statErr, os.ErrNotExist)
			kept := len(fake.all(methodDelete)) == 0 && current.record("a") != nil && statErr == nil

			if deleted != test.wantDelete || kept == test.wantDelete {
				t.Fatalf("deleted = %v, kept = %v, want deleted %v", deleted, kept, test.wantDelete)
			}
		})
	}
}

func TestArchiveFromBeforeTheFirstStartKeepsTheTopicAlsoAfterARestart(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	archivedAt := time.Now().Add(-time.Hour)
	options := Options{
		DeskCommands: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: nil,
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, ArchivesSince: time.Time{},
			Sessions: []store.Session{{
				StartID: "", FreshConversation: false,
				ID: "a", Folder: "/p", ChatID: deskChat, ThreadID: deskThread, TopicName: "n",
				Status: store.StatusEnded, StartedAt: archivedAt, EndedAt: time.Now(), ProcessID: 0,
				ProgressMessageID: 0, Prompted: true, Desk: false, ConversationID: "", WorkFolder: "",
				OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "",
					Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskArchived: func(context.Context, []attached.StoppedSession) map[string]time.Time {
			return map[string]time.Time{"a": archivedAt}
		},
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
		SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
	}
	saved := options.State
	options.SaveState = func(state store.State) error {
		saved = state

		return nil
	}
	first := newLoop(options)

	first.openQueue()
	first.start(t.Context())

	firstSince := saved.ArchivesSince
	options.State = saved
	second := newLoop(options)

	second.openQueue()
	second.start(t.Context())

	if firstSince.Before(archivedAt) || !saved.ArchivesSince.Equal(firstSince) ||
		len(first.deletions.inProgress) != 0 || len(second.deletions.inProgress) != 0 {
		t.Fatalf("since = %v then %v, want the first start kept and no deletion",
			firstSince, saved.ArchivesSince)
	}
}

func TestArchiveFromWhileTgcDidNotRunDeletesTheTopicAtTheStart(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	since := time.Now().Add(-24 * time.Hour)
	archivedAt := time.Now().Add(-time.Hour)
	current := newLoop(Options{
		DeskCommands: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, ArchivesSince: since,
			Sessions: []store.Session{{
				StartID: "", FreshConversation: false,
				ID: "a", Folder: "/p", ChatID: deskChat, ThreadID: deskThread, TopicName: "n",
				Status: store.StatusEnded, StartedAt: since, EndedAt: time.Now(), ProcessID: 0,
				ProgressMessageID: 0, Prompted: true, Desk: false, ConversationID: "", WorkFolder: "",
				OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "",
					Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskArchived: func(context.Context, []attached.StoppedSession) map[string]time.Time {
			return map[string]time.Time{"a": archivedAt}
		},
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
		SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.start(t.Context())

	for len(current.deletions.inProgress) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the deletion never ended")
		}
	}

	if len(fake.all(methodDelete)) != 1 || current.record("a") != nil {
		t.Fatalf("deletions = %d, want the topic deleted", len(fake.all(methodDelete)))
	}
}
