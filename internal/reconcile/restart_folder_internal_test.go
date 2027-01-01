package reconcile

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

type deskStep struct {
	conversation string
	workFolder   string
}

func TestDeskEventsWriteTheWorkFolderIntoTheRecord(t *testing.T) {
	t.Parallel()

	const (
		first  = "/work/app/.claude/worktrees/x"
		second = "/work/app/.claude/worktrees/y"
	)

	tests := []struct {
		name   string
		events []deskStep
		want   string
	}{
		{
			name:   "new desk session",
			events: []deskStep{{"c1", first}},
			want:   first,
		},
		{
			name: "only the folder changes",
			events: []deskStep{
				{"c1", first},
				{"c1", second},
			},
			want: second,
		},
		{
			name: "event with no folder keeps the folder",
			events: []deskStep{
				{"c1", first},
				{"c1", ""},
			},
			want: first,
		},
		{
			name: "new conversation with no folder drops the folder",
			events: []deskStep{
				{"c1", first},
				{"c2", ""},
			},
			want: "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New("http://127.0.0.1:0", "123:tok", ownerChatID, nil), Account: nil,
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
				Home: "",
				Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				SpeechEngine: nil,
			})

			events := make([]attached.Event, 0, len(test.events))

			for _, step := range test.events {
				events = append(events, attached.Event{
					Questions: nil, Dialog: nil,
					SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
					Kind:          attached.EventNone, Key: deskKey, SessionID: step.conversation,
					Folder: deskFolder, WorkFolder: step.workFolder, Name: "", ProcessID: 0, Text: "",
					Step: attached.Step{Tool: "", Detail: ""}, Busy: false, PlaceholderName: "",
					RequestID: "", InputKey: "",
					Notice: attached.Notice{Line: "", Detail: ""},
				})
			}

			desk := current.registerDesk(events[0], deskChat, deskThread)

			for _, event := range events[1:] {
				current.followConversationAt(desk, event)
			}

			if got := current.record(deskKey).WorkFolder; got != test.want {
				t.Fatalf("work folder = %q, want %q", got, test.want)
			}
		})
	}
}

func TestHandOverWritesTheWorkFolderOfTheDeskIntoTheRecord(t *testing.T) {
	t.Parallel()

	const workFolder = "/work/app/.claude/worktrees/x"

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New("http://127.0.0.1:0", "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{{
				ID: deskKey, Folder: deskFolder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Time{},
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: false, ConversationID: "", StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.followAtDesk(current.record(deskKey), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventNone, Key: deskKey, SessionID: "c1", Folder: deskFolder,
		WorkFolder: workFolder, Name: "", ProcessID: 0, Text: "",
		Step: attached.Step{Tool: "", Detail: ""}, Busy: false, PlaceholderName: "",
		RequestID: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	if got := current.record(deskKey).WorkFolder; got != workFolder {
		t.Fatalf("work folder = %q, want %q", got, workFolder)
	}
}

func TestSessionFromAWorktreeKeepsItsFolderThroughPauseAndRestart(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	const conversationID = "worktree-conversation"

	project := t.TempDir()
	workFolder := filepath.Join(project, ".claude", "worktrees", "x")

	mkdirErr := os.MkdirAll(workFolder, 0o750)
	if mkdirErr != nil {
		t.Fatal(mkdirErr)
	}

	ended := time.Now().AddDate(0, 0, -1)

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
				endedProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: deskKey, Folder: project, ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended, EndedAt: ended,
				ProcessID: 0, ProgressMessageID: 0, Prompted: false, Desk: true,
				ConversationID: conversationID, StartID: "", FreshConversation: false,
				WorkFolder: workFolder, OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	var (
		mutex   sync.Mutex
		folders []string
	)

	current.startContinued = func(_ context.Context, folder, _ string, _ bool) startedSession {
		mutex.Lock()
		defer mutex.Unlock()

		folders = append(folders, folder)

		started := &fakeSession{
			mutex: sync.Mutex{}, id: conversationID, pid: 4330, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
		}

		t.Cleanup(started.Stop)

		return startedSession{session: started, err: nil}
	}

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	topic := topicKey{chatID: deskChat, threadID: deskThread}
	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: goOnText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.pauseSession(current.live[topic])
	current.setStatus(conversationID, store.StatusPaused)
	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: goOnText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 13, ChatID: deskChat, ThreadID: deskThread, Text: "/" + commandClose,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	note := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), noticeOpen+sessionEndedReason)
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 14, ChatID: deskChat, ThreadID: deskThread, Text: goOnText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	mutex.Lock()
	defer mutex.Unlock()

	want := []string{workFolder, workFolder, workFolder}

	command := owned.ResumeCommand(workFolder, conversationID)
	if !reflect.DeepEqual(folders, want) ||
		!strings.Contains(note.text(), strings.ReplaceAll(command, "&", "&amp;")) {
		t.Fatalf("folders = %q, note = %q, want %q and %q", folders, note.text(), want, command)
	}
}

func TestDeskTopicThatNamesAConversationOfAnotherTopicIsRefused(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		holder     store.SessionStatus
		forever    bool
		inProgress bool
		answers    bool
	}{
		{"ended holder with keep days never", store.StatusEnded, true, false, true},
		{"paused holder", store.StatusPaused, false, false, true},
		{"holder with a topic deletion in progress", store.StatusEnded, false, true, true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			const (
				conversationID = "shared-conversation"
				otherThread    = int64(777)
			)

			ended := time.Now().AddDate(0, 0, -1)
			folder := t.TempDir()
			continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: nil, err: nil}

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
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{
						{
							ID: conversationID, Folder: folder, ChatID: deskChat, ThreadID: otherThread,
							TopicName: otherTopicName, Status: test.holder, StartedAt: ended, EndedAt: ended,
							ProcessID: 0, ProgressMessageID: 0, Prompted: true, Desk: false,
							ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
							StatusLine: store.StatusLine{
								MessageID: 0, PinRequested: false, ShownText: "", Model: "",
								Effort: "", Mode: "", Branch: "",
							},
						},
						{
							ID: deskKey, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
							TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended, EndedAt: ended,
							ProcessID: 0, ProgressMessageID: 0, Prompted: false, Desk: true,
							ConversationID: conversationID, StartID: "", FreshConversation: false,
							WorkFolder: "", OwnerNamed: false,
							StatusLine: store.StatusLine{
								MessageID: 0, PinRequested: false, ShownText: "", Model: "",
								Effort: "", Mode: "", Branch: "",
							},
						},
					},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: test.forever,
					OpensDesktopApp: false,
					ReadableTitles:  false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				SpeechEngine: nil,
			})

			current.startContinued = continuer.start
			current.deletions.inProgress[conversationID] = test.inProgress

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			before := slices.Clone(current.state.Sessions)

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: goOnText,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			if test.answers {
				fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
					return call.thread() == deskThread &&
						call.text() == noticeOpen+anotherTopicText+" "+
							topicLink(deskChat, otherThread)+staysEndedText+noticeClose
				})
			}

			got := []any{
				len(continuer.started()), len(fake.all(methodReopen)), len(fake.all(methodDelete)),
				reflect.DeepEqual(before, current.state.Sessions),
			}

			if want := []any{0, 0, 0, true}; !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v: nothing starts, reopens or deletes", got, want)
			}
		})
	}
}
