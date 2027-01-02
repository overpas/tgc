package reconcile

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"syscall"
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
	typedAtDeskText  = "typed at the desk"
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
				DeskAlive:    deskAlways, DeskHandOver: port.offer, DeskCommands: desk,
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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
				Entered: true, Refusal: "", Text: "", SessionID: "s2", Key: test.next, Fresh: true,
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
				len(current.renamedByTgc) != 0 {
				t.Fatalf("calls = %+v, texts = %q, renamed = %v",
					calls, continuer.session.texts(), current.renamedByTgc)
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
		DeskAlive:    deskAlways, DeskHandOver: port.offer, DeskCommands: desk,
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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
		Entered: true, Refusal: "", Text: "", SessionID: "s2", Key: "s2", Fresh: true,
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
		Entered: true, Refusal: "", Text: "", SessionID: "s3", Key: "s3", Fresh: true,
	})
	(<-current.calls)()

	record := current.record("s3")
	if record == nil || record.Status != store.StatusOpen || record.ConversationID != "s3" ||
		current.desks.sessions["s3"] == nil || len(current.desks.clearing) != 0 ||
		len(fake.all("closeForumTopic")) != 0 {
		t.Fatalf("record = %+v", record)
	}
}

func TestADeletedTopicForgetsTheClearThatWaitsAtTheDesk(t *testing.T) {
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
		DeskAlive:    deskAlways, DeskHandOver: port.offer, DeskCommands: desk,
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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
	current.dropTopic(topicKey{chatID: found.ChatID, threadID: found.ThreadID})

	if len(current.desks.clearing) != 0 || len(current.desks.sessions) != 0 {
		t.Fatalf("clearing = %v, sessions = %v", current.desks.clearing, current.desks.sessions)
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
		DeskAlive:    func(context.Context, int, string) bool { return false },
		DeskHandOver: port.offer, DeskCommands: desk,
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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

func TestAPromptOfAnotherProcessDuringAClearGetsItsOwnTopic(t *testing.T) {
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
		DeskAlive:    deskAlways,
		DeskHandOver: port.offer, DeskCommands: desk,
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventPrompt, Key: "s3", SessionID: "s3", Folder: folder,
		Name: deskName, ProcessID: 5151, Text: typedAtDeskText,
		Step: attached.Step{Tool: "", Detail: ""}, Busy: false, PlaceholderName: "",
		RequestID: "", WorkFolder: "", InputKey: "",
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

	kept, other := current.record("s1"), current.record("s3")
	if current.desks.sessions["s1"] == nil || kept == nil || kept.ThreadID != found.ThreadID ||
		other == nil || other.ThreadID == found.ThreadID {
		t.Fatalf("record = %+v, other = %+v", kept, other)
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
		DeskAlive:    deskAlways, DeskHandOver: port.offer, DeskCommands: desk,
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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

func TestAfterAFailedClearAClearTypedAtTheDeskEndsTheTopic(t *testing.T) {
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
		DeskAlive:    deskAlways, DeskHandOver: port.offer, DeskCommands: desk,
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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
	desk.dones[0](attached.CommandResult{
		Entered: false, Refusal: "", Text: "", SessionID: "", Key: "s1", Fresh: true,
	})
	(<-current.calls)()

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

func TestClearAtTheDeskKeepsTheTopicAndTheNextMessageGoesToTheFreshConversation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		key      string
		end      bool
		early    bool
		late     bool
		wantKey  string
		requests int
	}{
		{
			name: "a terminal", key: "s1", end: false, early: false,
			late: false, wantKey: "s2", requests: 1,
		},
		{
			name: "the end comes first", key: "s1", end: true, early: false,
			late: false, wantKey: "s2", requests: 1,
		},
		{
			name: "the end comes last", key: "s1", end: false, early: false,
			late: true, wantKey: "s2", requests: 1,
		},
		{
			name: "a prompt of the new id comes first", key: "s1", end: true, early: true,
			late: false, wantKey: "s2", requests: 0,
		},
		{
			name: "the desktop app", key: deskKey, end: false, early: false,
			late: false, wantKey: deskKey, requests: 1,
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

			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}
			port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
			desk := &fakeDeskCommands{
				mutex: sync.Mutex{}, listed: []owned.Command{
					{Name: deployWord, Description: "Ship", Origin: owned.OriginOwner},
				},
				lines: nil, dones: nil, answer: nil,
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
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				SpeechEngine: nil,
				DeskHandOver: port.offer, DeskCommands: desk,
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
			})
			current.commandWait = 10 * time.Millisecond

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.handleListed(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventListed, Key: test.key, SessionID: "s1", Folder: deskFolder,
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

			received := t.TempDir()
			current.files.remember(test.key, []string{filepath.Join(received, "photo.jpg")})

			say(11, "/clear")

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventPermission, Key: test.key, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "ls",
				Step: attached.Step{Tool: "Bash", Detail: ""}, Busy: false, PlaceholderName: "",
				RequestID: "request", WorkFolder: "", InputKey: "",
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			event := attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventClearEnd, Key: test.key, SessionID: "s1", Folder: deskFolder,
				Name: "", ProcessID: 4242, Text: "",
				Step: attached.Step{Tool: "", Detail: ""}, Busy: false, PlaceholderName: "",
				RequestID: "", WorkFolder: "", InputKey: "",
				Notice: attached.Notice{Line: "", Detail: ""},
			}

			if test.end {
				current.handleDeskEvent(t.Context(), event)
			}

			if test.early {
				event.Kind, event.Key, event.SessionID = attached.EventPrompt, "s2", "s2"
				event.Text = typedAtDeskText
				current.handleDeskEvent(t.Context(), event)
			}

			desk.dones[0](attached.CommandResult{
				Entered: true, Refusal: "", Text: "", SessionID: "s2", Key: test.wantKey, Fresh: true,
			})
			(<-current.calls)()

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == noticeOpen+clearedText+noticeClose
			})

			if moved := current.files.take(test.wantKey); !slices.Equal(moved, []string{received}) ||
				len(current.permissionsOf(test.wantKey)) != test.requests {
				t.Fatalf("files = %q, requests = %v", moved, current.desks.permissions)
			}

			if test.late {
				event.Key = "s2"
				current.handleDeskEvent(t.Context(), event)
			}

			say(12, "next")

			record := current.record(test.wantKey)
			if record == nil || record.ThreadID != found.ThreadID || record.Status != store.StatusOpen ||
				record.ConversationID != "s2" || current.desks.sessions[test.wantKey] == nil ||
				len(port.taken()) != 1 || port.taken()[0].key != test.wantKey ||
				len(fake.all("closeForumTopic")) != 0 {
				t.Fatalf("record = %+v, prompts = %v", record, port.taken())
			}
		})
	}
}

func TestClearOfASessionOfTgcKeepsTheTopicNameAndContinuesTheNewID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		file   bool
		closed bool
	}{
		{name: "with no conversation file", file: false, closed: false},
		{name: "with its conversation file", file: true, closed: false},
		{name: "closed with its conversation file", file: true, closed: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()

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
				Home: home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				SpeechEngine: nil,
				DeskHandOver: nil, DeskCommands: nil,
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{{
						ID: listedSessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Now(),
						EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: false, ConversationID: "", StartID: "",
						FreshConversation: false, WorkFolder: "", OwnerNamed: false,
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

			continuer := &fakeContinuer{
				mutex: sync.Mutex{}, calls: nil, err: nil,
				session: &fakeSession{
					mutex: sync.Mutex{}, id: freshID, pid: 0, events: make(chan owned.Event),
					closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
					status: nil,
				},
			}
			current.startContinued = continuer.start
			session := &fakeSession{
				mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
				status: nil,
			}
			topic := topicKey{chatID: deskChat, threadID: deskThread}
			live := current.adopt(topic, session, true)

			received := t.TempDir()
			current.files.remember(listedSessionID, []string{filepath.Join(received, "photo.jpg")})

			current.prompt(live, 11, plainPrompt("/clear"))

			for _, event := range []owned.Event{
				{
					Kind: owned.EventCleared, Text: freshID, Failed: false, Stopped: false,
					Request: owned.Request{ID: "", Tool: "", Summary: ""},
					Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
				},
				{
					Kind: owned.EventResult, Text: "", Failed: false, Stopped: false,
					Request: owned.Request{ID: "", Tool: "", Summary: ""},
					Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
				},
			} {
				current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: event})
			}

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == noticeOpen+clearedText+noticeClose
			})

			record, moved := current.record(freshID), current.files.take(freshID)
			if record == nil || record.Prompted || record.StartID != listedSessionID || record.OwnerNamed ||
				!slices.Equal(moved, []string{received}) {
				t.Fatalf("record = %+v, files = %q, want the new id and the first id", record, moved)
			}

			if test.file {
				conversations := filepath.Join(home, ".claude", "projects", "work")

				err := os.MkdirAll(conversations, 0o750)
				if err == nil {
					err = os.WriteFile(filepath.Join(conversations, freshID+".jsonl"), nil, 0o600)
				}

				if err != nil {
					t.Fatal(err)
				}
			}

			if test.closed {
				closing := bot.Message{
					ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: "/" + commandClose, Caption: "",
					AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
				}
				current.handleTopicMessage(t.Context(), live, closing, commandClose, true)
				fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
					return call.buttons()[openAtDeskButton] ==
						openAtDeskPrefix+strconv.FormatInt(deskThread, 10)
				})

				return
			}

			current.pauseSession(live)
			current.setStatus(freshID, store.StatusPaused)

			message := bot.Message{
				ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: deployText, Caption: "",
				AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
			}
			current.handlePausedMessage(
				t.Context(), message, current.promptRoute(t.Context(), message), "deploy", true,
			)

			calls := continuer.started()
			if len(calls) != 1 || calls[0].sessionID != freshID || calls[0].prompted != test.file ||
				!slices.Equal(continuer.session.texts(), []string{deployText}) ||
				len(current.renamedByTgc) != 0 || current.record(freshID).StartID != "" {
				t.Fatalf("calls = %+v, texts = %q, renamed = %v, record = %+v",
					calls, continuer.session.texts(), current.renamedByTgc, current.record(freshID))
			}
		})
	}
}

func TestRecoveryStopsTheProcessThatStartedWithTheFirstID(t *testing.T) {
	t.Parallel()

	leftover := exec.CommandContext(t.Context(), "sh", "-c", "sleep 60; true", "first-id")
	leftover.SysProcAttr = new(syscall.SysProcAttr)
	leftover.SysProcAttr.Setpgid = true

	err := leftover.Start()
	if err != nil {
		t.Fatal(err)
	}

	ended := make(chan error, 1)

	go func() { ended <- leftover.Wait() }()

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
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskHandOver: nil, DeskCommands: nil,
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{{
				ID: listedSessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Now(),
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: false,
				Desk: false, ConversationID: "", StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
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

	record := current.record(listedSessionID)
	record.ProcessID, record.StartID = leftover.Process.Pid, "first-id"

	current.recoverSessions(t.Context())

	select {
	case waitErr := <-ended:
		if waitErr == nil {
			t.Fatal("the process of the cleared session ended by itself")
		}
	case <-time.After(waitForFinish):
		t.Fatal("the process of the cleared session still runs")
	}
}

func TestAMessageThatWaitsBehindAClearDoesNotLetALaterMessageRenameTheTopic(t *testing.T) {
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
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskHandOver: nil, DeskCommands: nil,
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{{
				ID: listedSessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Now(),
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: false, ConversationID: "", StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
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
		listed: []owned.Command{{Name: clearName, Description: "", Origin: owned.OriginAgent}},
	}

	t.Cleanup(session.Stop)

	live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)
	result := owned.Event{
		Kind: owned.EventResult, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: "", Tool: "", Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
	}

	current.prompt(live, 11, plainPrompt("/clear"))
	current.prompt(live, 12, plainPrompt(nextWords))

	for _, event := range []owned.Event{
		{
			Kind: owned.EventCleared, Text: freshID, Failed: false, Stopped: false,
			Request: owned.Request{ID: "", Tool: "", Summary: ""},
			Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
		},
		result,
		result,
	} {
		current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: event})
	}

	current.prompt(live, 13, plainPrompt(deployWord))

	want := []string{"send: /clear", "send: " + nextWords, "send: " + deployWord}
	if got := session.ordered(); !slices.Equal(got, want) || len(current.renamedByTgc) != 0 {
		t.Fatalf("order = %q, renamed = %v", got, current.renamedByTgc)
	}
}

func TestDeskOpensTheFreshConversationOfAClearedSessionOfTgc(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	home := t.TempDir()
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
		Home: home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskHandOver: nil, DeskCommands: nil,
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{{
				ID: listedSessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Now(),
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: false, ConversationID: "", StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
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
		listed: []owned.Command{{Name: clearName, Description: "", Origin: owned.OriginAgent}},
	}

	t.Cleanup(session.Stop)

	live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)
	opened := make(chan string, 1)
	current.openWindow = func(_ context.Context, _ bool, _, conversationID string) error {
		opened <- conversationID

		return nil
	}

	for _, event := range []owned.Event{
		{
			Kind: owned.EventCleared, Text: freshID, Failed: false, Stopped: false,
			Request: owned.Request{ID: "", Tool: "", Summary: ""},
			Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
		},
		{
			Kind: owned.EventResult, Text: "", Failed: false, Stopped: false,
			Request: owned.Request{ID: "", Tool: "", Summary: ""},
			Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
		},
	} {
		current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: event})
	}

	conversations := filepath.Join(home, ".claude", "projects", "work")

	err := os.MkdirAll(conversations, 0o750)
	if err == nil {
		err = os.WriteFile(filepath.Join(conversations, freshID+".jsonl"), nil, 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "/" + commandDesk, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})

	select {
	case got := <-opened:
		if got != freshID {
			t.Fatalf("opened = %q, want %q", got, freshID)
		}
	case <-time.After(waitForFinish):
		t.Fatal("the window did not open")
	}
}

func TestTwoClearsKeepTheFirstIDOfTheProcess(t *testing.T) {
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
			OpensDesktopApp: false, ReadableTitles: true, VoiceAnswers: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskHandOver: nil, DeskCommands: nil,
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{{
				ID: listedSessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Now(),
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: false, ConversationID: "", StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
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
		listed: []owned.Command{{Name: clearName, Description: "", Origin: owned.OriginAgent}},
	}

	t.Cleanup(session.Stop)

	live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)
	for _, id := range []string{freshID, "second-" + freshID} {
		current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: owned.Event{
			Kind: owned.EventCleared, Text: id, Failed: false, Stopped: false,
			Request: owned.Request{ID: "", Tool: "", Summary: ""},
			Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
		}})
	}

	record := current.record("second-" + freshID)
	if record == nil || record.StartID != listedSessionID {
		t.Fatalf("record = %+v, want the first id after two clears", record)
	}
}

func TestAClearedDeskSessionContinuesItsFreshConversationOnceItExists(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		key    string
		next   string
		prompt bool
		listed bool
		file   bool
	}{
		{
			name: "the driver lists it", key: "s1", next: "s2",
			prompt: false, listed: true, file: true,
		},
		{
			name: "its file exists", key: "s1", next: "s2",
			prompt: false, listed: false, file: true,
		},
		{
			name: "a terminal gets a prompt before the result", key: "s1", next: "s2",
			prompt: true, listed: false, file: false,
		},
		{
			name: "the desktop app gets a prompt before the result", key: deskKey, next: deskKey,
			prompt: true, listed: false, file: false,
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

			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}
			port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
			desk := &fakeDeskCommands{
				mutex: sync.Mutex{}, listed: nil, lines: nil, dones: nil, answer: nil,
			}
			home := t.TempDir()
			folder := t.TempDir()
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				SpeechEngine: nil,
				DeskHandOver: port.offer, DeskCommands: desk,
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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
			event := attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventPrompt, Key: test.next, SessionID: "s2", Folder: folder,
				Name: deskName, ProcessID: 4242, Text: typedAtDeskText,
				Step: attached.Step{Tool: "", Detail: ""}, Busy: false, PlaceholderName: "",
				RequestID: "", WorkFolder: "", InputKey: "",
				Notice: attached.Notice{Line: "", Detail: ""},
			}

			say(11, "/clear")

			if test.prompt {
				current.handleDeskEvent(t.Context(), event)
			}

			desk.dones[0](attached.CommandResult{
				Entered: true, Refusal: "", Text: "", SessionID: "s2", Key: test.next, Fresh: true,
			})
			(<-current.calls)()

			if test.listed {
				listed := event
				listed.Kind, listed.Text, listed.WorkFolder = attached.EventListed, "", folder
				current.handleListed(t.Context(), listed)
			}

			if test.file {
				conversations := filepath.Join(home, ".claude", "projects", "work")

				err := os.MkdirAll(conversations, 0o750)
				if err == nil {
					err = os.WriteFile(filepath.Join(conversations, "s2.jsonl"), nil, 0o600)
				}

				if err != nil {
					t.Fatal(err)
				}
			}

			event.Kind, event.Text = attached.EventEnd, ""
			current.handleDeskEvent(t.Context(), event)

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
			record := current.record("s2")

			if len(calls) != 1 || calls[0].sessionID != "s2" || !calls[0].prompted || record == nil ||
				len(current.state.Sessions) != 1 || len(fake.all(methodCreateTopic)) != 1 {
				t.Fatalf("calls = %+v, sessions = %+v", calls, current.state.Sessions)
			}
		})
	}
}
