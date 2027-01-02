package reconcile

import (
	"context"
	"io"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	firstWords     = "Why does the nightly invoice export dupl"
	firstMessage   = "Why does the nightly invoice export duplicate rows?"
	generatedTitle = "Nightly invoice export duplicate rows"
	ownerName      = "Billing"
)

func TestTheFirstMessageNamesTheTopicWithItsFirstWordsAndThenWithTheTitle(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: newSessionTitle,
				Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 7,
				ProgressMessageID: 0, Prompted: false, Desk: false,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
		SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	session := &fakeSession{
		mutex: sync.Mutex{}, id: "a", pid: 7, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
		status: nil,
	}
	live := current.adopt(topicKey{chatID: 1, threadID: 2}, session, false)

	t.Cleanup(func() {
		session.Stop()
		current.forwarders.Wait()
		stop()
		running.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: 1, ThreadID: 2, Text: firstMessage, Caption: "", AlbumID: "",
		Attachments: nil, TopicMessage: false, TopicName: "",
	})
	current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: owned.Event{
		Kind: owned.EventTitle, Text: generatedTitle, Failed: false, Stopped: false,
		Request: owned.Request{ID: "", Tool: "", Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
	}})

	deadline := time.After(15 * time.Second)

	for current.record("a").TopicName != generatedTitle {
		select {
		case call := <-current.calls:
			call()
		case <-deadline:
			t.Fatalf("topic name in the record = %q, want the title", current.record("a").TopicName)
		}
	}

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: 1, ThreadID: 2, Text: "And the second one", Caption: "", AlbumID: "",
		Attachments: nil, TopicMessage: false, TopicName: "",
	})
	current.showList(current.mainTopic(), "")

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), ">"+generatedTitle+"</a>")
	})

	names := make([]string, 0, 2)

	for _, call := range fake.all(editTopicMethod) {
		names = append(names, call.name())
	}

	if want := []string{firstWords, generatedTitle}; !slices.Equal(names, want) {
		t.Fatalf("topic names = %q, want %q", names, want)
	}

	want := []string{"send: " + firstMessage, "title: " + firstMessage}
	if got := session.ordered(); !slices.Equal(got, want) {
		t.Fatalf("session got %q, want %q and no request for the queued message", got, want)
	}
}

func TestATitleIsAskedOnlyForAFirstMessageWithTextOfAnUnnamedSession(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("é", 2001)
	file := fileLinePrefix + "/tmp/a.png" + fileLineSuffix

	tests := []struct {
		name       string
		prompted   bool
		off        bool
		ownerNamed bool
		text       string
		sendErr    error
		want       []string
	}{
		{"setting off", false, true, false, greeting, nil, []string{"send: " + greeting}},
		{"only a file", false, false, false, file, nil, []string{"send: " + file}},
		{
			"file with a caption", false, false, false, "Look at this\n" + file, nil,
			[]string{"send: Look at this\n" + file, "title: Look at this"},
		},
		{
			"long message", false, false, false, long, nil,
			[]string{"send: " + long, "title: " + strings.Repeat("é", 2000)},
		},
		{
			"session with a message already", true, false, false, greeting, nil,
			[]string{"send: " + greeting},
		},
		{"topic that the owner named", false, false, true, greeting, nil, []string{"send: " + greeting}},
		{
			"message that does not reach the session", false, false, false, greeting, io.ErrClosedPipe,
			[]string{"send: " + greeting},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: nil, Account: nil, SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: newSessionTitle,
						Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 7,
						ProgressMessageID: 0, Prompted: test.prompted, Desk: false,
						ConversationID: "", StartID: "", FreshConversation: false,
						WorkFolder: "", OwnerNamed: test.ownerNamed,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: !test.off, VoiceAnswers: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
				SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
			})
			current.sends = bot.NewSendQueue(nil, func(error) {}, func(int64, int64) {}, func(int64) {})

			session := &fakeSession{
				mutex: sync.Mutex{}, id: "a", pid: 7, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: test.sendErr,
				status: nil,
			}
			live := current.adopt(topicKey{chatID: 1, threadID: 2}, session, test.prompted)

			t.Cleanup(func() {
				session.Stop()
				current.forwarders.Wait()
			})

			current.prompt(live, 11, plainPrompt(test.text))

			if got := session.ordered(); !slices.Equal(got, test.want) {
				t.Fatalf("session got %q, want %q", got, test.want)
			}
		})
	}
}

func TestNoTitleLeavesTheFirstWordsAndSendsNoNotice(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		titleErr   error
		titles     []string
		wantReport string
	}{
		{
			"request that fails", io.ErrClosedPipe, nil,
			"Cannot ask for a title: io: read/write on closed pipe\n",
		},
		{"title of white space", nil, []string{" \n\t "}, ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			var report strings.Builder

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: newSessionTitle,
						Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 7,
						ProgressMessageID: 0, Prompted: false, Desk: false,
						ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
				},
				Home: "", Out: &report, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
				SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
			})

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			session := &fakeSession{
				mutex: sync.Mutex{}, id: "a", pid: 7, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: test.titleErr, sendErr: nil,
				status: nil,
			}
			live := current.adopt(topicKey{chatID: 1, threadID: 2}, session, false)

			t.Cleanup(func() {
				session.Stop()
				current.forwarders.Wait()
				stop()
				running.Wait()
			})

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: 1, ThreadID: 2, Text: firstMessage, Caption: "", AlbumID: "",
				Attachments: nil, TopicMessage: false, TopicName: "",
			})

			for _, title := range test.titles {
				current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: owned.Event{
					Kind: owned.EventTitle, Text: title, Failed: false, Stopped: false,
					Request: owned.Request{ID: "", Tool: "", Summary: ""},
					Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
				}})
			}

			select {
			case call := <-current.calls:
				call()
			case <-time.After(15 * time.Second):
				t.Fatal("the rename to the first words did not end")
			}

			current.queueRename(live.key, markerText)
			current.sendNotice(live.key, markerText)
			fake.waitFor(t, editTopicMethod, func(call telegramCall) bool {
				return call.name() == markerText
			})
			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.Contains(call.text(), markerText)
			})

			names := make([]string, 0, 2)

			for _, call := range fake.all(editTopicMethod) {
				names = append(names, call.name())
			}

			record := current.record("a").TopicName
			if want := []string{firstWords, markerText}; record != firstWords || !slices.Equal(names, want) {
				t.Fatalf("name in the record = %q, topic names = %q, want the first words", record, names)
			}

			notices := fake.all(methodSendMessage)
			if len(notices) != 1 {
				t.Fatalf("messages in the topic = %+v, want only the marker", notices)
			}

			if got := report.String(); got != test.wantReport {
				t.Fatalf("report = %q, want %q", got, test.wantReport)
			}
		})
	}
}

func TestATitleRenamesOnlyAnOpenSessionAndIsCutToTheTelegramLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		closing bool
		title   string
		want    []string
	}{
		{"long title", false, strings.Repeat("a", 129), []string{strings.Repeat("a", 128), markerText}},
		{"closed session", true, generatedTitle, []string{markerText}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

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
					OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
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

			live := &liveSession{
				key: topicKey{chatID: 1, threadID: 2}, id: "a", changed: time.Time{},
				session: nil, prompted: true, busy: false, closing: test.closing, queue: nil, turn: nil,
				turns: 0, dropped: 0, cleared: false, openAtTurnEnd: nil,
			}

			current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: owned.Event{
				Kind: owned.EventTitle, Text: test.title, Failed: false, Stopped: false,
				Request: owned.Request{ID: "", Tool: "", Summary: ""},
				Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
			}})
			current.queueRename(live.key, markerText)

			fake.waitFor(t, editTopicMethod, func(call telegramCall) bool {
				return call.name() == markerText
			})

			names := make([]string, 0, 2)

			for _, call := range fake.all(editTopicMethod) {
				names = append(names, call.name())
			}

			if !slices.Equal(names, test.want) {
				t.Fatalf("topic names = %q, want %q", names, test.want)
			}
		})
	}
}

func TestATopicThatTheOwnerNamedKeepsThatNameAgainstEachRenameOfTgc(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		rename func(current *loop, live *liveSession)
	}{
		{"first words", func(current *loop, live *liveSession) {
			current.applyFirstWords(live, firstMessage)
		}},
		{"generated title", func(current *loop, live *liveSession) {
			current.applyTitle(live, generatedTitle)
		}},
		{"name from the desk", func(current *loop, _ *liveSession) {
			current.renameDesk(newDeskSession(*current.record("a")), "Desk name")
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: newSessionTitle,
						Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 7,
						ProgressMessageID: 0, Prompted: false, Desk: false,
						ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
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

			live := &liveSession{
				key: topicKey{chatID: 1, threadID: 2}, id: "a", changed: time.Time{},
				session: nil, prompted: false, busy: false, closing: false, queue: nil, turn: nil,
				turns: 0, dropped: 0, cleared: false, openAtTurnEnd: nil,
			}

			current.handleUpdate(t.Context(), bot.Update{
				PinLine: nil,
				Message: nil, Callback: nil, CreatedTopic: nil,
				Rename: &bot.TopicRename{ChatID: 1, ThreadID: 2, Name: ownerName},
			})

			test.rename(current, live)
			current.queueRename(live.key, markerText)
			fake.waitFor(t, editTopicMethod, func(call telegramCall) bool {
				return call.name() == markerText
			})

			renames := len(fake.all(editTopicMethod))
			if got := current.record("a").TopicName; got != ownerName || renames != 1 {
				t.Fatalf("name in the record = %q after %d renames, want the name of the owner", got, renames)
			}
		})
	}
}

func TestARenameOfTgcThatWaitsEndsWithTheNameOfTheOwner(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: newSessionTitle,
				Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 7,
				ProgressMessageID: 0, Prompted: false, Desk: false,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
		SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
	})

	current.openQueue()
	current.setTopicName(topicKey{chatID: 1, threadID: 2}, generatedTitle)
	current.handleUpdate(t.Context(), bot.Update{
		PinLine: nil,
		Message: nil, Callback: nil, CreatedTopic: nil,
		Rename: &bot.TopicRename{ChatID: 1, ThreadID: 2, Name: ownerName},
	})

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	select {
	case call := <-current.calls:
		call()
	case <-time.After(15 * time.Second):
		t.Fatal("the waiting rename did not end")
	}

	fake.waitFor(t, editTopicMethod, func(call telegramCall) bool { return call.name() == ownerName })

	if got := current.record("a").TopicName; got != ownerName {
		t.Fatalf("name in the record = %q, want the name of the owner", got)
	}
}

func TestARenameByTheOwnerWinsWhenTheLoopQuitsWhileARenameOfTgcWaits(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: newSessionTitle,
				Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 7,
				ProgressMessageID: 0, Prompted: false, Desk: false,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
		SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
	})

	current.openQueue()
	current.setTopicName(topicKey{chatID: 1, threadID: 2}, generatedTitle)
	current.handleUpdate(t.Context(), bot.Update{
		PinLine: nil,
		Message: nil, Callback: nil, CreatedTopic: nil,
		Rename: &bot.TopicRename{ChatID: 1, ThreadID: 2, Name: ownerName},
	})
	close(current.quit)

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(t.Context()) })

	current.sends.Close()
	running.Wait()

	names := make([]string, 0, 2)

	for _, call := range fake.all(editTopicMethod) {
		names = append(names, call.name())
	}

	if want := []string{generatedTitle, ownerName}; !slices.Equal(names, want) {
		t.Fatalf("topic names = %q, want %q", names, want)
	}
}

func TestARenameByTheOwnerIsKeptWithNoMessageToTheSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		thread    int64
		wantName  string
		wantMark  bool
		wantSaves int
		wantSent  []string
	}{
		{
			"rename before the first message", 2, ownerName, true, 1,
			[]string{"send: " + greeting},
		},
		{
			"unknown topic", 9, newSessionTitle, false, 0,
			[]string{"send: " + greeting, "title: " + greeting},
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

			var saves []store.State

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(state store.State) error {
					saves = append(saves, state)

					return nil
				},
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: newSessionTitle,
						Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 7,
						ProgressMessageID: 0, Prompted: false, Desk: false,
						ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
				SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
			})

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			session := &fakeSession{
				mutex: sync.Mutex{}, id: "a", pid: 7, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
				status: nil,
			}
			live := current.adopt(topicKey{chatID: 1, threadID: 2}, session, false)

			t.Cleanup(func() {
				session.Stop()
				current.forwarders.Wait()
				stop()
				running.Wait()
			})

			current.handleUpdate(t.Context(), bot.Update{
				PinLine: nil,
				Message: nil, Callback: nil, CreatedTopic: nil,
				Rename: &bot.TopicRename{ChatID: 1, ThreadID: test.thread, Name: ownerName},
			})

			record := *current.record("a")
			saved := len(saves)
			sentBefore := session.ordered()

			current.sendNotice(topicKey{chatID: 1, threadID: test.thread}, markerText)
			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == noticeOpen+markerText+noticeClose
			})

			fake.mutex.Lock()
			calls := slices.Clone(fake.calls)
			fake.mutex.Unlock()

			current.prompt(live, 11, plainPrompt(greeting))

			if record.TopicName != test.wantName || record.OwnerNamed != test.wantMark ||
				saved != test.wantSaves || len(sentBefore) != 0 {
				t.Fatalf("record = %+v after %d saves with %q sent to the session", record, saved, sentBefore)
			}

			if len(calls) != 1 {
				t.Fatalf("calls to Telegram = %+v, want only the marker", calls)
			}

			if got := session.ordered(); !slices.Equal(got, test.wantSent) {
				t.Fatalf("session got %q, want %q", got, test.wantSent)
			}
		})
	}
}

func TestTheNameOfTheOwnerWinsOverARenameOfTgcThatReachesTelegram(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		landedBefore bool
		newID        string
		secondName   string
		want         string
	}{
		{"before the loop learns the name of the owner", true, "a", "", ownerName},
		{"after a second rename by the owner", false, "a", "Invoices", "Invoices"},
		{"after the id of the record changed", false, "c", "", ownerName},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: newSessionTitle,
						Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 7,
						ProgressMessageID: 0, Prompted: false, Desk: false,
						ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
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

			current.setTopicName(topicKey{chatID: 1, threadID: 2}, generatedTitle)

			var landed func()

			select {
			case landed = <-current.calls:
			case <-time.After(15 * time.Second):
				t.Fatal("the rename of tgc did not end")
			}

			if test.landedBefore {
				landed()
			}

			current.record("a").ID = test.newID
			current.handleUpdate(t.Context(), bot.Update{
				PinLine: nil,
				Message: nil, Callback: nil, CreatedTopic: nil,
				Rename: &bot.TopicRename{ChatID: 1, ThreadID: 2, Name: ownerName},
			})

			if !test.landedBefore {
				landed()
			}

			if test.secondName != "" {
				current.handleUpdate(t.Context(), bot.Update{
					PinLine: nil,
					Message: nil, Callback: nil, CreatedTopic: nil,
					Rename: &bot.TopicRename{ChatID: 1, ThreadID: 2, Name: test.secondName},
				})
			}

			current.queueRename(topicKey{chatID: 1, threadID: 2}, markerText)
			fake.waitFor(t, editTopicMethod, func(call telegramCall) bool {
				return call.name() == markerText
			})

			names := make([]string, 0, 4)

			for _, call := range fake.all(editTopicMethod) {
				names = append(names, call.name())
			}

			before := names[:slices.Index(names, markerText)]
			if got := current.record(test.newID).TopicName; got != test.want ||
				before[len(before)-1] != test.want {
				t.Fatalf("name in the record = %q, topic names = %q, want %q last", got, names, test.want)
			}
		})
	}
}

func TestNoRenameIsRememberedForATopicWithoutARecord(t *testing.T) {
	t.Parallel()

	topic := topicKey{chatID: 1, threadID: 2}
	tests := []struct {
		name   string
		remove func(current *loop)
	}{
		{"deleted topic", func(current *loop) { current.dropTopic(topic) }},
		{"gone chat", func(current *loop) { current.dropChat(topic.chatID) }},
		{"end of a deletion", func(current *loop) { current.finishDeletion("a", topic.chatID, nil) }},
		{"rename after the removal", func(current *loop) {
			current.forget("a")
			current.queueRename(topic, generatedTitle)
			current.finishRename(topic, generatedTitle)
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: nil, Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: newSessionTitle,
						Status: store.StatusEnded, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
						ProgressMessageID: 0, Prompted: true, Desk: false,
						ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, AssistantFolder: "",
				SettingsFiles: absentSettingsFiles{}, SpeechEngine: nil,
			})

			current.sends = bot.NewSendQueue(nil, func(error) {}, func(int64, int64) {}, func(int64) {})
			current.queueRename(topic, firstWords)
			test.remove(current)

			if len(current.renamedByTgc) != 0 {
				t.Fatalf("remembered renames = %v, want none", current.renamedByTgc)
			}
		})
	}
}
