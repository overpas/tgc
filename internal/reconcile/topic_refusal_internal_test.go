package reconcile

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/received"
	"github.com/overpas/tgc/internal/store"
)

func TestARefusalOfATopicComesBeforeTheAnswersToAnEmptyMessageAndACommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		ended    bool
		text     string
		wantText string
	}{
		{name: "empty message in an ended topic that goes", ended: true, text: "", wantText: ""},
		{name: "command in an ended topic that goes", ended: true, text: "/" + commandStop, wantText: ""},
		{
			name: "empty message in a desk topic that does not run", ended: false, text: "",
			wantText: notRunningText,
		},
		{
			name: "command in a desk topic that does not run", ended: false, text: "/" + commandStop,
			wantText: notRunningText,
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

			status := store.StatusOpen
			if test.ended {
				status = store.StatusEnded
			}

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						filesProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: "gone-1", Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: filesTopicName, Status: status, StartedAt: time.Now(),
						EndedAt: time.Now(), ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: !test.ended, ConversationID: "conv", StartID: "", FreshConversation: false,
						WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests: nil, DeskRelease: nil, OwnerMessages: nil,
				AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				SpeechEngine: nil,
			})

			current.deletions.inProgress["gone-1"] = true

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: test.text, Caption: "",
				AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})
			current.handleMessage(t.Context(), bot.Message{
				ID: 12, ChatID: deskChat, ThreadID: 0, Text: "/" + commandStop, Caption: "",
				AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == noticeOpen+onlyTopicText(commandStop)+noticeClose
			})

			wantCalls := 1
			if test.wantText != "" {
				wantCalls = 2
			}

			if got := len(fake.all(methodSendMessage)); got != wantCalls {
				t.Fatalf("notices = %d, want %d", got, wantCalls)
			}
		})
	}
}

func TestAFileThatArrivesAfterTheDeletionOfItsTopicLeavesNoFolderBehind(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	folder := t.TempDir()
	gone := store.Session{
		ID: "gone-1", Folder: folder, ChatID: deskChat, ThreadID: deskThread,
		TopicName: filesTopicName, Status: store.StatusOpen, StartedAt: time.Now(),
		EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
		Desk: false, ConversationID: "", StartID: "",
		FreshConversation: false, WorkFolder: "", OwnerNamed: false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	}

	path, saveErr := received.Save(gone, "a.txt", func(io.Writer) error { return nil })
	if saveErr != nil {
		t.Fatal(saveErr)
	}

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, DeskRelease: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	topic := topicKey{chatID: deskChat, threadID: deskThread}
	work := &fileTopic{
		group: []bot.Message{{
			ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "", AlbumID: "",
			Attachments:  nil,
			TopicMessage: false, TopicName: "",
		}},
		album: "", collecting: false, timer: nil, cancel: nil, later: nil,
	}
	current.files.topics[topic] = work

	current.deliverFiles(t.Context(), topic, work, []string{path}, "")

	_, rootStat := os.Stat(filepath.Join(folder, ".tgc-files"))
	if !errors.Is(rootStat, os.ErrNotExist) {
		t.Fatalf("Stat() = %v, want no received folder left", rootStat)
	}
}
