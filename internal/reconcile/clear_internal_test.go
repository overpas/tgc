package reconcile

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	firstPromptWords = "one"
	nextWords        = "two"
	shipText         = "Ship"
	commandsText     = "/commands"
)

func TestAClearedDeskSessionThatEndsContinuesWithTheNewConversationAsNew(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		key  string
		next string
	}{
		{name: "a terminal", key: "s1", next: "s2"},
		{name: "the desktop app", key: deskKey, next: deskKey},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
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
			port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
			desk := &fakeDeskCommands{
				mutex: sync.Mutex{}, listed: nil, lines: nil, dones: nil, answer: nil,
			}
			current := newLoop(Options{
				DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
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
				DeskAlive:    deskAlways, DeskHandOver: port.offer, DeskCommands: desk,
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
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

			folder := t.TempDir()
			current.handleListed(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventListed, Key: test.key, SessionID: "s1", Folder: folder,
				Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
				Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			for len(current.desks.starts) > 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the topic was never made")
				}
			}

			found := current.record(test.key)
			say := func(id int64, text string) {
				current.handleMessage(t.Context(), bot.Message{
					ID: id, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: text,
					Caption: "", AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
				})
			}

			say(11, "/clear")
			desk.dones[0](attached.CommandResult{
				Entered: true, Refusal: "", Text: "", SessionID: "s2", Fresh: true,
			})
			(<-current.calls)()
			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventEnd, Key: test.next, SessionID: "s2", Folder: folder,
				Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
				Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			continuer := &fakeContinuer{
				mutex: sync.Mutex{}, calls: nil, err: nil,
				session: &fakeSession{
					mutex: sync.Mutex{}, id: "s2", pid: 0, events: make(chan owned.Event),
					closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
					status: nil,
				},
			}
			current.startContinued = continuer.start

			t.Cleanup(continuer.session.Stop)

			say(12, nextWords)

			calls := continuer.started()
			if len(calls) != 1 || calls[0].sessionID != "s2" || calls[0].prompted ||
				!slices.Equal(continuer.session.texts(), []string{nextWords}) ||
				len(fake.all(editTopicMethod)) != 0 {
				t.Fatalf("calls = %+v, texts = %q", calls, continuer.session.texts())
			}
		})
	}
}

func TestTwoClearsThatWaitAtTheDeskKeepTheTopic(t *testing.T) {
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
	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
	desk := &fakeDeskCommands{
		mutex: sync.Mutex{}, listed: nil, lines: nil, dones: nil, answer: nil,
	}
	current := newLoop(Options{
		DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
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
		DeskAlive:    deskAlways, DeskHandOver: port.offer, DeskCommands: desk,
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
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

	folder := t.TempDir()
	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: "s1", SessionID: "s1", Folder: folder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	found := current.record("s1")
	say := func(id int64, text string) {
		current.handleMessage(t.Context(), bot.Message{
			ID: id, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: text,
			Caption: "", AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
		})
	}

	say(11, "/clear")
	say(12, "/clear")

	desk.dones[0](attached.CommandResult{
		Entered: true, Refusal: "", Text: "", SessionID: "s2", Fresh: true,
	})
	(<-current.calls)()
	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventClearEnd, Key: "s2", SessionID: "s2", Folder: folder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	desk.dones[1](attached.CommandResult{
		Entered: true, Refusal: "", Text: "", SessionID: "s3", Fresh: true,
	})
	(<-current.calls)()

	record := current.record("s3")
	if record == nil || record.Status != store.StatusOpen || record.ConversationID != "s3" ||
		current.desks.sessions["s3"] == nil || len(current.desks.clearing) != 0 ||
		len(fake.all("closeForumTopic")) != 0 {
		t.Fatalf("record = %+v", record)
	}
}

func TestOnlyOneFailedAliveCheckIsToleratedDuringAClear(t *testing.T) {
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
	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
	desk := &fakeDeskCommands{
		mutex: sync.Mutex{}, listed: nil, lines: nil, dones: nil, answer: nil,
	}
	current := newLoop(Options{
		DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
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
		DeskAlive:    func(context.Context, int, string) bool { return false },
		DeskHandOver: port.offer, DeskCommands: desk,
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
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

	folder := t.TempDir()
	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: "s1", SessionID: "s1", Folder: folder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	found := current.record("s1")
	say := func(id int64, text string) {
		current.handleMessage(t.Context(), bot.Message{
			ID: id, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: text,
			Caption: "", AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
		})
	}

	say(11, "/clear")

	current.sweepDesks(t.Context())
	afterFirst := current.desks.sessions["s1"] != nil

	current.sweepDesks(t.Context())

	if !afterFirst || current.desks.sessions["s1"] != nil || len(desk.lines) != 1 {
		t.Fatalf("followed after the first check = %v, record = %+v", afterFirst, found)
	}
}

func TestAClearTypedAtTheDeskStillEndsTheTopic(t *testing.T) {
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
	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
	desk := &fakeDeskCommands{
		mutex: sync.Mutex{}, listed: nil, lines: nil, dones: nil, answer: nil,
	}
	current := newLoop(Options{
		DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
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
		DeskAlive:    deskAlways, DeskHandOver: port.offer, DeskCommands: desk,
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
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

	folder := t.TempDir()
	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: "s1", SessionID: "s1", Folder: folder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	found := current.record("s1")
	say := func(id int64, text string) {
		current.handleMessage(t.Context(), bot.Message{
			ID: id, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: text,
			Caption: "", AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
		})
	}
	say(11, deployText)

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventClearEnd, Key: "s1", SessionID: "s1", Folder: folder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitFor(t, "closeForumTopic", func(telegramCall) bool { return true })

	if found.Status != store.StatusEnded || current.desks.sessions["s1"] != nil ||
		len(port.taken()) != 0 {
		t.Fatalf("record = %+v", found)
	}
}

func TestACommandThatWaitsAtTheDeskIsMarkedAndKeepsItsPlace(t *testing.T) {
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
	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
	desk := &fakeDeskCommands{
		mutex: sync.Mutex{}, listed: nil, lines: nil, dones: nil, answer: nil,
	}
	current := newLoop(Options{
		DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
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
		DeskAlive:    deskAlways, DeskHandOver: port.offer, DeskCommands: desk,
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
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

	folder := t.TempDir()
	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: "s1", SessionID: "s1", Folder: folder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	found := current.record("s1")
	say := func(id int64, text string) {
		current.handleMessage(t.Context(), bot.Message{
			ID: id, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: text,
			Caption: "", AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
		})
	}

	say(11, firstPromptWords)
	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventPrompt, Key: "s1", SessionID: "s1", Folder: folder,
		Name: deskName, ProcessID: 4242, Text: firstPromptWords,
		Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	say(12, deployText)
	say(13, nextWords)

	fake.waitFor(t, "setMessageReaction", func(call telegramCall) bool {
		return call.params["message_id"] == float64(12) && fmt.Sprint(call.params["reaction"]) != "[]"
	})

	waiting := current.desks.sessions["s1"].handed
	order := make([]string, 0, len(waiting))

	for _, handed := range waiting {
		order = append(order, handed.text)
	}

	if !slices.Equal(order, []string{deployText, nextWords}) ||
		!slices.Equal(desk.lines, []string{"s1: " + deployWord}) || len(port.taken()) != 2 {
		t.Fatalf("order = %q, lines = %q, prompts = %v", order, desk.lines, port.taken())
	}
}

func TestTheTgcGroupAtTheDeskHoldsOnlyTheCommandsThatWorkThere(t *testing.T) {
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
	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
	desk := &fakeDeskCommands{
		mutex: sync.Mutex{}, listed: []owned.Command{
			{Name: deployWord, Description: shipText, Origin: owned.OriginOwner},
		}, lines: nil, dones: nil, answer: nil,
	}
	current := newLoop(Options{
		DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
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
		DeskAlive:    deskAlways, DeskHandOver: port.offer, DeskCommands: desk,
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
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

	folder := t.TempDir()
	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: "s1", SessionID: "s1", Folder: folder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	found := current.record("s1")
	say := func(id int64, text string) {
		current.handleMessage(t.Context(), bot.Message{
			ID: id, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: text,
			Caption: "", AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
		})
	}

	say(11, "/commands")

	first := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.buttons()["tgc 4"] != ""
	})
	current.handleCallback(t.Context(), bot.Callback{
		ID: tapID, ChatID: found.ChatID, ThreadID: found.ThreadID, MessageID: 101,
		Data: first.buttons()["tgc 4"],
	})

	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		buttons := call.buttons()

		return len(buttons) == 6 && buttons["/status"] != "" && buttons["/commands"] != "" &&
			buttons["/new"] != "" && buttons["/list"] != ""
	})
}

func TestATgcCommandWinsOverADeskCommandOfTheSameName(t *testing.T) {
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
	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
	desk := &fakeDeskCommands{
		mutex: sync.Mutex{}, listed: []owned.Command{
			{Name: commandList, Description: "Lists", Origin: owned.OriginOwner},
			{Name: commandStop, Description: "Stops", Origin: owned.OriginOwner},
		}, lines: nil, dones: nil, answer: nil,
	}
	current := newLoop(Options{
		DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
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
		DeskAlive:    deskAlways, DeskHandOver: port.offer, DeskCommands: desk,
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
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

	folder := t.TempDir()
	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: "s1", SessionID: "s1", Folder: folder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	found := current.record("s1")
	say := func(id int64, text string) {
		current.handleMessage(t.Context(), bot.Message{
			ID: id, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: text,
			Caption: "", AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
		})
	}

	say(11, "/"+commandList)
	say(12, stopCommandText)

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+deskCommandText+noticeClose
	})

	if len(desk.lines) != 0 || len(port.taken()) != 0 {
		t.Fatalf("lines = %q, prompts = %v", desk.lines, port.taken())
	}
}

func TestATgcCommandWinsOverACommandOfASessionOfTgc(t *testing.T) {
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
		DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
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
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{deskFolder: {
				Group: store.Group{ChannelID: 701, AccessHash: 0, BotAdded: true}, Linked: true,
			}}, Sessions: []store.Session{{
				ID: listedSessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Now(),
				EndedAt: time.Now(), ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
				WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
					Mode: "", Branch: "",
				},
			}},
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

	session := &listingSession{
		fakeSession: &fakeSession{
			mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
			status: nil,
		},
		listed: []owned.Command{
			{Name: commandList, Description: "Lists", Origin: owned.OriginOwner},
			{Name: commandStop, Description: "Stops", Origin: owned.OriginOwner},
		},
	}

	t.Cleanup(session.Stop)

	current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	for _, text := range []string{"/" + commandList, stopCommandText} {
		current.handleMessage(t.Context(), bot.Message{
			ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: text, Caption: "",
			AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
		})
	}

	if len(session.texts()) != 0 {
		t.Fatalf("sent = %q, want no command of the session", session.texts())
	}
}
