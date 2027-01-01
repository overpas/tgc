package reconcile

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	ownerTopicName    = "Login bug"
	closeTopicMethod  = "closeForumTopic"
	reopenTopicMethod = "reopenForumTopic"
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
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
				folder: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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
		PinLine: nil,
		Message: nil, Callback: nil, Rename: nil,
		CreatedTopic: &bot.CreatedTopic{ChatID: deskChat, ThreadID: deskThread, Name: ownerTopicName},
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
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
				folder: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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
		PinLine: nil,
		Message: nil, Callback: nil, Rename: nil,
		CreatedTopic: &bot.CreatedTopic{ChatID: deskChat, ThreadID: deskThread, Name: ownerTopicName},
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: 0, Text: "/" + commandList, Caption: "", AlbumID: "",
		Attachments: nil, TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == 0 && strings.Contains(call.text(), ownerTopicName)
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: "/" + commandClose, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: true, TopicName: "",
	})
	current.sends.Close()
	running.Wait()

	if closed := fake.all(closeTopicMethod); len(closed) != 1 || closed[0].thread() != deskThread {
		t.Fatalf("closed = %+v, want the topic of the owner", closed)
	}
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
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
						folder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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
					Desk: false, ConversationID: "", StartID: "",
					FreshConversation: false, WorkFolder: "", OwnerNamed: true,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				}}
			} else {
				current.handleUpdate(t.Context(), bot.Update{
					PinLine: nil,
					Message: nil, Callback: nil, Rename: nil,
					CreatedTopic: &bot.CreatedTopic{
						ChatID: deskChat, ThreadID: deskThread, Name: ownerTopicName,
					},
				})
			}

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: loginTask, Caption: "",
				AlbumID: "", Attachments: nil, TopicMessage: true, TopicName: "",
			})
			current.sends.Close()
			running.Wait()

			if got := session.texts(); len(got) != 1 || got[0] != loginTask {
				t.Fatalf("prompts = %q", got)
			}

			if got := session.ordered(); !slices.Equal(got, []string{"send: " + loginTask}) {
				t.Fatalf("sent to the session = %q, want the prompt and no title request", got)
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
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
						folder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: storedID, Folder: "/p", ChatID: deskChat, ThreadID: deskThread,
						TopicName: ownerTopicName, Status: store.StatusEnded, StartedAt: time.Now(),
						EndedAt: time.Now(), ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
						WorkFolder: "", OwnerNamed: true,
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
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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
				PinLine: nil,
				Message: nil, Callback: nil, Rename: nil,
				CreatedTopic: &bot.CreatedTopic{ChatID: test.chat, ThreadID: deskThread, Name: ownerTopicName},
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

func TestAMessageInATopicWithNoSessionStartsOne(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		text        string
		topicName   string
		wantPrompts []string
		wantName    string
	}{
		{
			name: "a text", text: loginTask, topicName: ownerTopicName,
			wantPrompts: []string{loginTask}, wantName: ownerTopicName,
		},
		{
			name: "a text in a topic with an unknown name", text: loginTask, topicName: "",
			wantPrompts: []string{loginTask}, wantName: loginTask,
		},
		{
			name: "a text in a topic that tgc made", text: loginTask, topicName: newSessionTitle,
			wantPrompts: []string{loginTask}, wantName: loginTask,
		},
		{
			name: "the new command", text: "/" + commandNew, topicName: ownerTopicName,
			wantPrompts: nil, wantName: ownerTopicName,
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

			folder := t.TempDir()
			session := &fakeSession{
				mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
						folder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: test.text, Caption: "",
				AlbumID: "", Attachments: nil, TopicMessage: true, TopicName: test.topicName,
			})
			current.sends.Close()
			running.Wait()

			record := current.recordAt(topicKey{chatID: deskChat, threadID: deskThread})
			if record == nil || record.TopicName != test.wantName || !record.OwnerNamed {
				t.Fatalf("record = %+v", record)
			}

			if got := session.texts(); !slices.Equal(got, test.wantPrompts) {
				t.Fatalf("prompts = %q, want %q", got, test.wantPrompts)
			}

			sends := fake.all(methodSendMessage)
			if len(sends) == 0 || sends[0].thread() != deskThread ||
				!strings.HasPrefix(sends[0].text(), noticeOpen+"Session in "+folder+".") {
				t.Fatalf("messages = %+v, want the status line first", sends)
			}

			if slices.ContainsFunc(sends, func(call telegramCall) bool {
				return strings.Contains(call.text(), "Session started")
			}) {
				t.Fatalf("messages = %+v, want no link", sends)
			}

			if len(fake.all(methodCreateTopic)) != 0 || len(fake.all(editTopicMethod)) != 0 ||
				len(fake.all(reopenTopicMethod)) != 1 {
				t.Fatalf("made = %+v, renames = %+v, reopened = %+v", fake.all(methodCreateTopic),
					fake.all(editTopicMethod), fake.all(reopenTopicMethod))
			}
		})
	}
}

func TestNewInATopicThatHasASessionMakesAnotherTopic(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status store.SessionStatus
		desk   bool
		live   bool
	}{
		{name: "a live session", status: store.StatusOpen, desk: false, live: true},
		{name: "a session that paused", status: store.StatusPaused, desk: false, live: false},
		{name: "a session that ended", status: store.StatusEnded, desk: false, live: false},
		{name: "a session at the desk", status: store.StatusOpen, desk: true, live: false},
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
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
						folder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

			current.options.Account = &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}
			current.state.Sessions = []store.Session{{
				ID: storedID, Folder: folder, ChatID: deskChat, ThreadID: deskThread + 1,
				TopicName: ownerTopicName, Status: test.status, StartedAt: time.Now(),
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: test.desk, ConversationID: "", StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}}

			if test.live {
				current.adopt(topicKey{chatID: deskChat, threadID: deskThread + 1}, &fakeSession{
					mutex: sync.Mutex{}, id: storedID, pid: 2, events: make(chan owned.Event),
					closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
				}, true)
			}

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread + 1, Text: "/" + commandNew,
				Caption: "", AlbumID: "", Attachments: nil, TopicMessage: true, TopicName: "",
			})
			current.sends.Close()
			running.Wait()

			if len(fake.all(methodCreateTopic)) != 1 || len(current.state.Sessions) != 2 {
				t.Fatalf("made = %+v, sessions = %+v", fake.all(methodCreateTopic), current.state.Sessions)
			}
		})
	}
}

func TestWhatStartsNoSessionInATopicWithNoSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "the stop command", text: "/" + commandStop,
			want: []string{emptyTopicText},
		},
		{
			name: "the mode command", text: "/" + commandMode,
			want: []string{emptyTopicText},
		},
		{
			name: "command model", text: "/" + commandModel,
			want: []string{emptyTopicText},
		},
		{
			name: "command effort", text: "/" + commandEffort,
			want: []string{emptyTopicText},
		},
		{
			name: "the desk command", text: "/" + commandDesk,
			want: []string{emptyTopicText},
		},
		{
			name: "command close", text: "/" + commandClose,
			want: []string{emptyTopicText},
		},
		{name: "sticker", text: "", want: []string{onlyTextAndFilesText}},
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
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
						folder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: test.text, Caption: "",
				AlbumID: "", Attachments: nil, TopicMessage: true, TopicName: "",
			})
			current.sends.Close()
			running.Wait()

			got := make([]string, 0, len(test.want))
			for _, call := range fake.all(methodSendMessage) {
				got = append(got, strings.TrimSuffix(strings.TrimPrefix(call.text(), noticeOpen), noticeClose))
			}

			if !slices.Equal(got, test.want) || len(starter.started()) != 0 {
				t.Fatalf("messages = %q, starts = %+v", got, starter.started())
			}
		})
	}
}

func TestAReplyInTheGeneralTopicStartsNoSessionThere(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	folder := t.TempDir()
	session := &fakeSession{
		mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
				folder: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: loginTask, Caption: "", AlbumID: "",
		Attachments: nil, TopicMessage: false, TopicName: "",
	})

	if got := starter.started(); len(got) != 0 {
		t.Fatalf("starts = %+v", got)
	}
}

func TestNewAsAReplyInTheGeneralTopicMakesATopic(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	folder := t.TempDir()
	session := &fakeSession{
		mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
				folder: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	current.options.Account = &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "/" + commandNew, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})
	current.sends.Close()
	running.Wait()

	if len(fake.all(methodCreateTopic)) != 1 {
		t.Fatalf("made = %+v", fake.all(methodCreateTopic))
	}
}

func TestAMirroredDeskPromptStartsNoSession(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	folder := t.TempDir()
	session := &fakeSession{
		mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
				folder: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	current.desks.mirrored[postedKey{chatID: deskChat, messageID: 11}] = true

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: loginTask, Caption: "", AlbumID: "",
		Attachments: nil, TopicMessage: true, TopicName: "",
	})

	if got := starter.started(); len(got) != 0 {
		t.Fatalf("starts = %+v", got)
	}
}

func TestFilesInATopicWithNoSessionStartOne(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		album string
		parts int
	}{
		{name: "a photo", album: "", parts: 1},
		{name: "an album of two parts", album: "g1", parts: 2},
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
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
						folder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

			current.albumWait = 50 * time.Millisecond

			for index := range test.parts {
				current.handleMessage(t.Context(), bot.Message{
					ID: int64(11 + index), ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "",
					AlbumID: test.album, Attachments: []bot.Attachment{{
						Kind: bot.AttachmentPhoto, FileID: "p1", Name: "", MIME: "", Size: 10,
					}},
					TopicMessage: true, TopicName: ownerTopicName,
				})
			}

			for len(session.texts()) == 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatalf("prompts = %q", session.texts())
				}
			}

			record := current.recordAt(topicKey{chatID: deskChat, threadID: deskThread})
			if record == nil || record.TopicName != ownerTopicName || len(starter.started()) != 1 {
				t.Fatalf("record = %+v, starts = %+v", record, starter.started())
			}

			directory := filepath.Join(folder, ".tgc-files", strconv.FormatInt(deskChat, 10)+"_"+
				strconv.FormatInt(deskThread, 10))
			got := session.texts()

			for index := range test.parts {
				path := filepath.Join(directory, "photo-"+strconv.Itoa(11+index)+".jpg")
				if len(got) != 1 || !strings.Contains(got[0], "[File from Telegram: "+path+"]") {
					t.Fatalf("prompts = %q, want one with %s", got, path)
				}
			}
		})
	}
}

func TestAVoiceMessageInATopicWithNoSessionStartsOne(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	folder := t.TempDir()
	session := &fakeSession{
		mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
				folder: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
		SettingsFiles: absentSettingsFiles{},
		SpeechEngine: &fakeSpeech{
			off: false, words: spokenWords, language: "en", heard: nil, spoken: nil, listen: nil,
			voice: nil, folder: t.TempDir(), mutex: sync.Mutex{}, texts: nil,
		},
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

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "", AlbumID: "",
		Attachments: []bot.Attachment{{
			Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
		}},
		TopicMessage: true, TopicName: ownerTopicName,
	})

	for len(session.texts()) == 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the words never reached the session")
		}
	}

	record := current.recordAt(topicKey{chatID: deskChat, threadID: deskThread})
	if record == nil || record.TopicName != ownerTopicName || len(starter.started()) != 1 {
		t.Fatalf("record = %+v, starts = %+v", record, starter.started())
	}

	if got := session.texts(); len(got) != 1 || got[0] != spokenWords {
		t.Fatalf("prompts = %q, want %q", got, spokenWords)
	}
}

func TestARefusedFileInATopicWithNoSessionStartsNone(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		attachment bot.Attachment
		want       string
	}{
		{
			name: "voice message with speech off",
			attachment: bot.Attachment{
				Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
			},
			want: voiceOffText,
		},
		{
			name: "file over the size limit",
			attachment: bot.Attachment{
				Kind: bot.AttachmentDocument, FileID: "big", Name: "dump.zip", MIME: "", Size: 21 * megabyte,
			},
			want: tooLargeText("dump.zip"),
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

			folder := t.TempDir()
			session := &fakeSession{
				mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
						folder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "", AlbumID: "",
				Attachments: []bot.Attachment{test.attachment}, TopicMessage: true, TopicName: "",
			})
			current.sends.Close()
			running.Wait()

			sends := fake.all(methodSendMessage)
			if len(starter.started()) != 0 || len(current.state.Sessions) != 0 || len(sends) != 1 ||
				sends[0].text() != noticeOpen+test.want+noticeClose {
				t.Fatalf("starts = %+v, messages = %+v", starter.started(), sends)
			}
		})
	}
}

func TestAFailedStartKeepsTheTopicOfTheOwnerForAnotherTry(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		created    bool
		text       string
		file       bool
		folderGone bool
		want       string
	}{
		{
			name: "creation and the folder is gone", created: true, text: "", file: false,
			folderGone: true, want: " no longer exists." + tryAgainText,
		},
		{
			name: "creation and the session does not start", created: true, text: "", file: false,
			folderGone: false,
			want:       "Cannot start the session: network down." + tryAgainText,
		},
		{
			name: "text", created: false, text: loginTask, file: false, folderGone: false,
			want: "Cannot start the session: network down." + lostMessageText + tryAgainText,
		},
		{
			name: "file", created: false, text: "", file: true, folderGone: false,
			want: "Cannot start the session: network down." + lostMessageText + tryAgainText,
		},
		{
			name: "the new command", created: false, text: "/" + commandNew, file: false,
			folderGone: false,
			want:       "Cannot start the session: network down." + tryAgainText,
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

			folder := t.TempDir()
			session := &fakeSession{
				mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
						folder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
				SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
			})
			starter := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: session, err: errNetwork}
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

			if test.folderGone {
				removeErr := os.Remove(folder)
				if removeErr != nil {
					t.Fatal(removeErr)
				}
			}

			var attachments []bot.Attachment
			if test.file {
				attachments = []bot.Attachment{{
					Kind: bot.AttachmentPhoto, FileID: "p1", Name: "", MIME: "", Size: 10,
				}}
			}

			update := bot.Update{PinLine: nil, Message: &bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: test.text, Caption: "",
				AlbumID: "", Attachments: attachments, TopicMessage: true, TopicName: "",
			}, Callback: nil, Rename: nil, CreatedTopic: nil}
			if test.created {
				update = bot.Update{
					PinLine: nil, Message: nil, Callback: nil, Rename: nil, CreatedTopic: &bot.CreatedTopic{
						ChatID: deskChat, ThreadID: deskThread, Name: ownerTopicName,
					},
				}
			}

			current.handleUpdate(t.Context(), update)

			note := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.thread() == deskThread
			})
			if !strings.HasSuffix(note.text(), test.want+noticeClose) || len(current.state.Sessions) != 0 {
				t.Fatalf("note = %q, sessions = %+v", note.text(), current.state.Sessions)
			}

			mkdirErr := os.MkdirAll(folder, 0o750)
			if mkdirErr != nil {
				t.Fatal(mkdirErr)
			}

			starter.err = nil

			current.handleMessage(t.Context(), bot.Message{
				ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: loginTask, Caption: "",
				AlbumID: "", Attachments: nil, TopicMessage: true, TopicName: "",
			})
			current.sends.Close()
			running.Wait()

			if got := session.texts(); len(got) != 1 || got[0] != loginTask {
				t.Fatalf("prompts = %q", got)
			}

			if closed := fake.all(closeTopicMethod); len(closed) != 0 {
				t.Fatalf("closed = %+v", closed)
			}
		})
	}
}

func TestInAnEmptyTopicTheCommandListStartsNothingAndADoubleSlashNameRuns(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskAlive:    deskAlways, DeskHandOver: nil, DeskCommands: nil,
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{t.TempDir(): {
				Group: store.Group{ChannelID: 701, AccessHash: 0, BotAdded: true}, Linked: true,
			}}, Sessions: nil,
		},
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, err: nil, session: nil}
	current.startContinued = continuer.start

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: commandsText, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: true, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+emptyTopicText+noticeClose
	})

	if len(continuer.started()) != 0 || len(current.live) != 0 {
		t.Fatalf("calls = %+v, want no session", continuer.started())
	}

	session := &fakeSession{
		mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
		status: nil,
	}
	continuer.session = session
	current.startNew = func(context.Context, string, string) startedSession {
		return startedSession{session: session, err: nil}
	}

	t.Cleanup(session.Stop)

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: escapedList, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: true, TopicName: "",
	})

	if got := session.texts(); !slices.Equal(got, []string{listCommand}) {
		t.Fatalf("sent = %q, want the command of the session", got)
	}
}
