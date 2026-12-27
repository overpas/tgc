package reconcile

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	ownerTopicName   = "Login bug"
	closeTopicMethod = "closeForumTopic"
)

func TestATopicThatTheOwnerCreatesIsASessionOfItsProject(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	folder := t.TempDir()
	session := &fakeSession{
		mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0,
	}
	current := newLoop(Options{
		DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				folder: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
		SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
	})
	starter := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: session, err: nil}
	current.startNew = func(ctx context.Context, folder, sessionID string) startedSession {
		session.id = sessionID

		return starter.start(ctx, folder, sessionID, false)
	}
	current.startContinued = starter.start

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleUpdate(t.Context(), bot.Update{
		Message: nil, Callback: nil,
		NewTopic: &bot.CreatedTopic{ChatID: deskChat, ThreadID: deskThread, Name: ownerTopicName},
	})
	current.sends.Close()
	running.Wait()

	if got := starter.started(); len(got) != 1 || got[0].folder != folder {
		t.Fatalf("starts = %+v, want one in the folder of the project", got)
	}

	record := current.recordAt(topicKey{chatID: deskChat, threadID: deskThread})
	if record == nil || record.TopicName != ownerTopicName || !record.OwnerNamed ||
		record.Status != store.StatusOpen || record.Folder != folder {
		t.Fatalf("record = %+v", record)
	}

	sends := fake.all(methodSendMessage)
	if len(sends) != 1 || sends[0].thread() != deskThread ||
		!strings.HasPrefix(sends[0].text(), noticeOpen+"Session in "+folder+".") {
		t.Fatalf("messages = %+v, want only the status line in the topic", sends)
	}

	if made := fake.all(methodCreateTopic); len(made) != 0 {
		t.Fatalf("topics made = %+v", made)
	}
}

func TestTheListShowsTheNameThatTheOwnerGaveTheTopic(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	folder := t.TempDir()
	session := &fakeSession{
		mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0,
	}
	current := newLoop(Options{
		DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				folder: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
		SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
	})
	starter := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: session, err: nil}
	current.startNew = func(ctx context.Context, folder, sessionID string) startedSession {
		session.id = sessionID

		return starter.start(ctx, folder, sessionID, false)
	}
	current.startContinued = starter.start

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleUpdate(t.Context(), bot.Update{
		Message: nil, Callback: nil,
		NewTopic: &bot.CreatedTopic{ChatID: deskChat, ThreadID: deskThread, Name: ownerTopicName},
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: 0, Text: "/" + commandList, Caption: "", AlbumID: "",
		Attachments: nil, TopicMessage: false, TopicName: "", TopicChange: false,
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == 0 && strings.Contains(call.text(), ownerTopicName)
	})
}

func TestAPromptDoesNotRenameATopicThatTheOwnerNamed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		paused bool
	}{
		{name: "first prompt", paused: false},
		{name: "first prompt after a pause", paused: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			folder := t.TempDir()
			session := &fakeSession{
				mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0,
			}
			current := newLoop(Options{
				DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						folder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
				SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
			})
			starter := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: session, err: nil}
			current.startNew = func(ctx context.Context, folder, sessionID string) startedSession {
				session.id = sessionID

				return starter.start(ctx, folder, sessionID, false)
			}
			current.startContinued = starter.start

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			if test.paused {
				session.id = filesSessionID
				current.state.Sessions = []store.Session{{
					ID: filesSessionID, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
					TopicName: ownerTopicName, Status: store.StatusPaused, StartedAt: time.Now(),
					EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: false,
					Desk: false, ConversationID: "", WorkFolder: "", OwnerNamed: true,
				}}
			} else {
				current.handleUpdate(t.Context(), bot.Update{
					Message: nil, Callback: nil,
					NewTopic: &bot.CreatedTopic{
						ChatID: deskChat, ThreadID: deskThread, Name: ownerTopicName,
					},
				})
			}

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: loginTask, Caption: "",
				AlbumID: "", Attachments: nil, TopicMessage: true, TopicName: "", TopicChange: false,
			})
			current.sends.Close()
			running.Wait()

			if got := session.texts(); len(got) != 1 || got[0] != loginTask {
				t.Fatalf("prompts = %q", got)
			}

			if renames := fake.all(editTopicMethod); len(renames) != 0 {
				t.Fatalf("renames = %+v", renames)
			}
		})
	}
}

func TestTheCreationOfATopicStartsNothing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		chat int64
	}{
		{name: "a topic that has a session", chat: deskChat},
		{name: "a group of no project", chat: deskChat - 1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			folder := t.TempDir()
			session := &fakeSession{
				mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0,
			}
			current := newLoop(Options{
				DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						folder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: storedID, Folder: "/p", ChatID: deskChat, ThreadID: deskThread,
						TopicName: ownerTopicName, Status: store.StatusEnded, StartedAt: time.Now(),
						EndedAt: time.Now(), ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: false, ConversationID: "", WorkFolder: "", OwnerNamed: true,
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
				SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
			})
			starter := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: session, err: nil}
			current.startNew = func(ctx context.Context, folder, sessionID string) startedSession {
				session.id = sessionID

				return starter.start(ctx, folder, sessionID, false)
			}
			current.startContinued = starter.start

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.handleUpdate(t.Context(), bot.Update{
				Message: nil, Callback: nil,
				NewTopic: &bot.CreatedTopic{ChatID: test.chat, ThreadID: deskThread, Name: ownerTopicName},
			})
			current.sends.Close()
			running.Wait()

			if got := starter.started(); len(got) != 0 || len(current.state.Sessions) != 1 ||
				len(fake.all(methodSendMessage)) != 0 {
				t.Fatalf("starts = %+v, sessions = %+v", got, current.state.Sessions)
			}
		})
	}
}
