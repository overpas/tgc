package reconcile

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	hostKey        = "local_k"
	otherTopicName = "Other"
	testDetail     = "go test"
	ownName        = "Own"
	fromDeskText   = "from the desk"
	markerText     = "marker"
)

func TestDeskEventsKeepTheConversationIDOfTheirRecord(t *testing.T) {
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
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{{
				ID: deskKey, Folder: deskFolder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Time{},
				EndedAt: time.Time{}, ProcessID: 4242, ProgressMessageID: 0, Prompted: false,
				Desk: true, ConversationID: "", StartID: "",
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

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.desks.sessions[deskKey] = newDeskSession(*current.record(deskKey))

	got := make([]string, 0, 2)

	for _, conversation := range []string{"conversation-1", "conversation-2"} {
		current.handleDeskEvent(t.Context(), attached.Event{
			Questions: nil, Dialog: nil,
			SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
			Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
			Kind: attached.EventStep, Key: deskKey, SessionID: conversation, Folder: deskFolder,
			Name: deskName, ProcessID: 4242, Text: "",
			Step:   attached.Step{Tool: toolBash, Detail: testDetail},
			Notice: attached.Notice{Line: "", Detail: ""},
		})

		got = append(got, current.record(deskKey).ConversationID)
	}

	if want := []string{"conversation-1", "conversation-2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("conversation ids = %q, want %q: the id of the latest event each time", got, want)
	}
}

func TestSessionOfTgcWithARunningTurnContinuesAtTheDeskAndItsProcessStops(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	const sessionID = "tgc-to-desk-running"

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				deskFolder: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{
				{
					ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
					TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
					EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
					Desk: false, ConversationID: "", StartID: "",
					FreshConversation: false, WorkFolder: "", OwnerNamed: false,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				},
				{
					ID: "other-tgc", Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread + 1,
					TopicName: otherTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
					EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
					Desk: false, ConversationID: "", StartID: "",
					FreshConversation: false, WorkFolder: "", OwnerNamed: false,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				},
			},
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

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	topic := topicKey{chatID: deskChat, threadID: deskThread}
	otherTopic := topicKey{chatID: deskChat, threadID: deskThread + 1}

	sessions := map[string]*fakeSession{}

	for _, started := range []struct {
		id    string
		topic topicKey
	}{{sessionID, topic}, {"other-tgc", otherTopic}} {
		session := &fakeSession{
			mutex: sync.Mutex{}, id: started.id, pid: 0, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
		}

		t.Cleanup(session.Stop)

		sessions[started.id] = session

		current.adopt(started.topic, session, true)
	}

	live := current.live[topic]

	current.prompt(live, 0, plainPrompt("work until stopped"))

	current.handleSessionEvent(t.Context(), sessionEvent{
		live: live, event: owned.Event{
			Arguments: nil,
			Kind:      owned.EventStep, Text: "", Failed: false, Stopped: false,
			Request: owned.Request{ID: "", Tool: "", Summary: ""},
			Step:    owned.Step{Tool: toolBash, Detail: testDetail}, Questions: nil,
		},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread && strings.Contains(call.text(), "Working")
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: hostKey, SessionID: sessionID, Folder: deskFolder,
		Name: ownName, ProcessID: 4242, Text: fromDeskText,
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread && call.text() == noticeOpen+continuesAtDeskText+noticeClose
	})
	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "<b>Stopped")
	})

	current.handleSessionEvent(t.Context(), sessionEvent{
		live: live, event: owned.Event{
			Arguments: nil,
			Kind:      owned.EventEnded, Text: "", Failed: false, Stopped: false,
			Request: owned.Request{ID: "", Tool: "", Summary: ""},
			Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
		},
	})
	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: hostKey, SessionID: sessionID, Folder: deskFolder,
		Name: ownName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: toolBash, Detail: testDetail},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitForSendOrEdit(t, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Working · 1 step")
	})

	found := current.record(hostKey)
	other := current.live[otherTopic]

	var ended []string

	for _, call := range fake.all(methodSendMessage) {
		if strings.Contains(call.text(), "ended") || strings.Contains(call.text(), "--resume") {
			ended = append(ended, call.text())
		}
	}

	got := []any{
		len(fake.all(methodClose)), ended, len(current.live), other != nil && !other.closing,
		found.Status, found.Desk, found.ProcessID, found.ConversationID, found.ThreadID,
		len(account.posted()), current.record(sessionID) == nil, sessions[sessionID].stopped(),
		sessions["other-tgc"].stopped(),
	}

	want := []any{
		0, []string(nil), 1, true, store.StatusOpen, true, 4242, sessionID, deskThread, 1, true, 1, 0,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: an open desk session and the other session untouched", got, want)
	}
}

func TestWaitingRequestsOfASessionOfTgcAreNotAnsweredWhenItContinuesAtTheDesk(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		event   owned.Event
		waiting func(current *loop) bool
	}{
		{
			"permission request",
			owned.Event{
				Arguments: nil,
				Kind:      owned.EventPermission, Text: "", Failed: false, Stopped: false,
				Request: owned.Request{ID: "r1", Tool: toolBash, Summary: testDetail},
				Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
			},
			func(current *loop) bool { return len(current.pending) > 0 },
		},
		{
			"question",
			owned.Event{
				Arguments: nil,
				Kind:      owned.EventQuestion, Text: "", Failed: false, Stopped: false,
				Request: owned.Request{ID: "r2", Tool: "", Summary: ""},
				Step:    owned.Step{Tool: "", Detail: ""},
				Questions: []owned.Question{{
					Header: pickHeader, Text: "Which one?", Multi: false,
					Options: []owned.Option{{Label: "One", Description: "First"}},
				}},
			},
			func(current *loop) bool { return len(current.questions) > 0 },
		},
		{
			"plan for approval",
			owned.Event{
				Arguments: nil,
				Kind:      owned.EventPlan, Text: "the plan", Failed: false, Stopped: false,
				Request: owned.Request{ID: "r3", Tool: "", Summary: ""},
				Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
			},
			func(current *loop) bool { return len(current.plans) > 0 },
		},
	}

	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			sessionID := "tgc-to-desk-waiting-" + strconv.Itoa(index)
			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						deskFolder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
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
				Home: "",
				Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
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

			session := &fakeSession{
				mutex: sync.Mutex{}, id: sessionID, pid: 0, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}

			t.Cleanup(session.Stop)

			live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

			current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: test.event})

			if !test.waiting(current) {
				t.Fatal("the session never asked")
			}

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventStep, Key: hostKey, SessionID: sessionID, Folder: deskFolder,
				Name: ownName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: toolBash, Detail: testDetail},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			closed := fake.waitFor(t, methodEdit, func(call telegramCall) bool {
				return strings.Contains(call.text(), continuesAtDeskOutcome)
			})

			markup, _ := closed.params["reply_markup"].(map[string]any)
			rows, _ := markup["inline_keyboard"].([]any)

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.thread() == deskThread && call.text() == noticeOpen+continuesAtDeskText+noticeClose
			})

			got := []any{len(rows), len(current.pending), len(current.questions), len(current.plans)}
			if want := []any{0, 0, 0, 0}; !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v: the request shows the outcome and no buttons", got, want)
			}
		})
	}
}

func TestDeskEventsOfEachKindHandASessionOfTgcOverToTheDesk(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		kind   attached.EventKind
		listed bool
		key    string
	}{
		{"listed", attached.EventListed, true, hostKey},
		{"prompt", attached.EventPrompt, false, hostKey},
		{"hook event with the session id as the key", attached.EventStep, false, ""},
	}

	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			sessionID := "tgc-to-desk-kind-" + strconv.Itoa(index)
			key := test.key

			if key == "" {
				key = sessionID
			}

			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						deskFolder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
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
				Home: "",
				Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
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

			session := &fakeSession{
				mutex: sync.Mutex{}, id: sessionID, pid: 0, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}

			t.Cleanup(session.Stop)

			current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

			event := attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: test.kind, Key: key, SessionID: sessionID, Folder: deskFolder, Name: ownName,
				ProcessID: 4242, Text: fromDeskText,
				Step:   attached.Step{Tool: toolBash, Detail: testDetail},
				Notice: attached.Notice{Line: "", Detail: ""},
			}

			if test.listed {
				current.handleListed(t.Context(), event)
			} else {
				current.handleDeskEvent(t.Context(), event)
			}

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.thread() == deskThread && call.text() == noticeOpen+continuesAtDeskText+noticeClose
			})

			found := current.record(key)
			got := []any{
				len(current.live), found.Status, found.Desk, found.ProcessID, found.ConversationID,
				len(fake.all(methodClose)),
			}

			if want := []any{0, store.StatusOpen, true, 4242, sessionID, 0}; !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v: an open desk session and an open topic", got, want)
			}
		})
	}
}

func TestHandOverReportsTheMessagesThatWaitedForTheTurn(t *testing.T) {
	t.Parallel()

	const sessionID = "tgc-to-desk-queued"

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
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				deskFolder: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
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

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	session := &fakeSession{
		mutex: sync.Mutex{}, id: sessionID, pid: 0, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}

	t.Cleanup(session.Stop)

	live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	current.prompt(live, 21, plainPrompt("first"))
	current.prompt(live, 22, plainPrompt("second"))

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: sessionID, SessionID: sessionID, Folder: deskFolder,
		Name: "", ProcessID: 4242, Text: "", Step: attached.Step{Tool: toolBash, Detail: testDetail},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread && call.text() ==
			noticeOpen+continuesAtDeskText+droppedText(1)+noticeClose
	})

	fake.waitFor(t, "setMessageReaction", func(call telegramCall) bool {
		return call.params["message_id"] == float64(22) && fmt.Sprint(call.params["reaction"]) == "[]"
	})
}

func TestHandOverKeepsTheNameOfTheTopicUntilTheDeskNamesTheSessionAgain(t *testing.T) {
	t.Parallel()

	const sessionID = "tgc-to-desk-named"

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
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				deskFolder: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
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

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	session := &fakeSession{
		mutex: sync.Mutex{}, id: sessionID, pid: 0, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}

	t.Cleanup(session.Stop)

	current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: hostKey, SessionID: sessionID, Folder: deskFolder,
		Name: ownName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: toolBash, Detail: testDetail},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.sendNotice(topicKey{chatID: deskChat, threadID: deskThread}, sentinelText)

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+sentinelText+noticeClose
	})

	keptEdits := len(fake.all(editTopicMethod))
	keptName := current.record(hostKey).TopicName

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: hostKey, SessionID: sessionID, Folder: deskFolder,
		Name: "Renamed at the desk", ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: toolBash, Detail: testDetail},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	renamed := fake.waitFor(t, editTopicMethod, func(call telegramCall) bool {
		return call.name() == "Renamed at the desk"
	})

	if got := []any{keptEdits, keptName}; !reflect.DeepEqual(got, []any{0, endedTopicName}) {
		t.Fatalf("results = %v, want no rename at the hand-over, after %q", got, renamed.name())
	}
}

func TestHandOverStopsTgcWhenTheKeyOfTheEventBelongsToAnotherDeskSession(t *testing.T) {
	t.Parallel()

	const sessionID = "tgc-to-desk-taken"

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
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{
				{
					ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
					TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
					EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
					Desk: false, ConversationID: "", StartID: "",
					FreshConversation: false, WorkFolder: "", OwnerNamed: false,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				},
				{
					ID: hostKey, Folder: deskFolder, ChatID: deskChat, ThreadID: deskThread + 1,
					TopicName: otherTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
					EndedAt: time.Time{}, ProcessID: 4242, ProgressMessageID: 0, Prompted: false,
					Desk: true, ConversationID: "", StartID: "",
					FreshConversation: false, WorkFolder: "", OwnerNamed: false,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				},
			},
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

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.desks.sessions[hostKey] = newDeskSession(*current.record(hostKey))

	session := &fakeSession{
		mutex: sync.Mutex{}, id: sessionID, pid: 0, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}

	t.Cleanup(session.Stop)

	topic := topicKey{chatID: deskChat, threadID: deskThread}

	current.adopt(topic, session, true)

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: hostKey, SessionID: sessionID, Folder: deskFolder,
		Name: otherTopicName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: toolBash, Detail: testDetail},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	if current.live[topic] != nil || session.stopped() != 1 {
		t.Fatalf("live = %v, stops = %d, want the session of tgc stopped",
			current.live[topic], session.stopped())
	}

	if got := current.record(sessionID); got == nil || got.Desk || got.Status != store.StatusEnded {
		t.Fatalf("record of the session of tgc = %+v, want it ended and not a desk session", got)
	}

	followed := current.record(hostKey)
	if followed == nil || followed.ThreadID != deskThread+1 || followed.ConversationID != sessionID {
		t.Fatalf("record of the followed desk session = %+v, want it in its own topic", followed)
	}
}

func TestEventsOfTheProcessOfASessionOfTgcDoNotHandItOver(t *testing.T) {
	t.Parallel()

	const ownProcess = 5555

	tests := []struct {
		name    string
		kind    attached.EventKind
		listed  bool
		process int
		handed  bool
	}{
		{"own prompt", attached.EventPrompt, false, ownProcess, false},
		{"own permission request", attached.EventPermission, false, ownProcess, false},
		{"own listed", attached.EventListed, true, ownProcess, false},
		{"other prompt", attached.EventPrompt, false, 4242, true},
		{"other permission request", attached.EventPermission, false, 4242, true},
		{"other listed", attached.EventListed, true, 4242, true},
	}

	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			sessionID := "tgc-own-process-" + strconv.Itoa(index)
			released := make(chan string, 1)
			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						deskFolder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: ownProcess, ProgressMessageID: 0,
						Prompted: true, Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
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
				Home: "",
				Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				DeskRelease: func(id string) error {
					released <- id

					return nil
				},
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

			session := &fakeSession{
				mutex: sync.Mutex{}, id: sessionID, pid: ownProcess, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}

			t.Cleanup(session.Stop)

			topic := topicKey{chatID: deskChat, threadID: deskThread}

			current.adopt(topic, session, true)

			event := attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Busy:          false, PlaceholderName: "", RequestID: "request-1", WorkFolder: "", InputKey: "",
				Kind: test.kind, Key: hostKey, SessionID: sessionID, Folder: deskFolder,
				Name: ownName, ProcessID: test.process, Text: fromDeskText,
				Step:   attached.Step{Tool: toolBash, Detail: testDetail},
				Notice: attached.Notice{Line: "", Detail: ""},
			}

			if test.listed {
				current.handleListed(t.Context(), event)
			} else {
				current.handleDeskEvent(t.Context(), event)
			}

			if test.handed {
				if current.live[topic] != nil {
					t.Fatal("the session of tgc keeps running, want it handed over to the desk")
				}

				return
			}

			current.sendNotice(topic, markerText)
			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == noticeOpen+markerText+noticeClose
			})

			found := current.record(sessionID)
			got := []any{
				current.live[topic] != nil, session.stopped(), len(current.desks.sessions),
				len(current.desks.starts), current.record(hostKey) == nil,
				found.Desk, found.ProcessID, len(fake.all(methodSendMessage)) - 1,
				len(fake.all(methodCreateTopic)),
			}

			if want := []any{true, 0, 0, 0, true, false, ownProcess, 0, 0}; !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v: the own process of tgc changes nothing", got, want)
			}

			if test.kind == attached.EventPermission {
				select {
				case id := <-released:
					if id != "request-1" {
						t.Fatalf("released request = %q, want request-1", id)
					}
				case <-time.After(time.Second):
					t.Fatal("the waiting request was not released")
				}
			}
		})
	}
}

func TestLateEndEventOfAStoppedProcessOfTgcDoesNotEndAFollowedDeskSession(t *testing.T) {
	t.Parallel()

	const (
		sessionID = "tgc-stopped"
		stoppedID = 5555
	)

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
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{
				{
					ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
					TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
					EndedAt: time.Time{}, ProcessID: stoppedID, ProgressMessageID: 0,
					Prompted: true, Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
					WorkFolder: "", OwnerNamed: false,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				},
				{
					ID: hostKey, Folder: deskFolder, ChatID: deskChat, ThreadID: deskThread + 1,
					TopicName: otherTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
					EndedAt: time.Time{}, ProcessID: 4242, ProgressMessageID: 0, Prompted: false,
					Desk: true, ConversationID: "", StartID: "",
					FreshConversation: false, WorkFolder: "", OwnerNamed: false,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				},
			},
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

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.desks.sessions[hostKey] = newDeskSession(*current.record(hostKey))

	session := &fakeSession{
		mutex: sync.Mutex{}, id: sessionID, pid: stoppedID, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}

	topic := topicKey{chatID: deskChat, threadID: deskThread}

	live := current.adopt(topic, session, true)

	current.closeSession(live, "closed", nil)

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventEnd, Key: hostKey, SessionID: sessionID, Folder: deskFolder,
		Name: otherTopicName, ProcessID: stoppedID, Text: "",
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	followed := current.record(hostKey)
	if followed == nil || followed.Status != store.StatusOpen {
		t.Fatalf("record of the followed desk session = %+v, want it open", followed)
	}

	if current.desks.sessions[hostKey] == nil {
		t.Fatal("the followed desk session was ended by the late end event of the process of tgc")
	}

	current.sendNotice(topicKey{chatID: deskChat, threadID: deskThread + 1}, markerText)
	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+markerText+noticeClose
	})

	for _, call := range fake.all(methodSendMessage) {
		thread, _ := call.params["message_thread_id"].(float64)
		if thread == float64(deskThread+1) && call.text() != noticeOpen+markerText+noticeClose {
			t.Fatalf("the topic of the followed desk session got a message: %v", call.text())
		}
	}
}
