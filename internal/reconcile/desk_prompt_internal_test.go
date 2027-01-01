package reconcile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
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

var errGone = errors.New("the session is not running")

const (
	keyOther       = "local_other"
	phoneText      = "ship it"
	compactCommand = "/compact"
	refusalText    = "Nothing takes this message."
	answerDone     = "done"
)

type handedOffer struct {
	key  string
	text string
}

type fakeHandOver struct {
	mutex  sync.Mutex
	offers []handedOffer
	dones  []func(attached.PromptResult)
	answer error
}

func (f *fakeHandOver) offer(
	_ context.Context, key, text string, done func(attached.PromptResult),
) error {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.offers = append(f.offers, handedOffer{key: key, text: text})
	f.dones = append(f.dones, done)

	return f.answer
}

func (f *fakeHandOver) taken() []handedOffer {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	return append([]handedOffer(nil), f.offers...)
}

func (f *fakeHandOver) finish(index int, result attached.PromptResult) {
	f.mutex.Lock()
	done := f.dones[index]
	f.mutex.Unlock()

	done(result)
}

func TestDeskMessageGoesOnlyToTheSessionOfItsTopic(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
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
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: port.offer,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	for _, key := range []string{deskKey, keyOther} {
		current.handleListed(t.Context(), attached.Event{
			Questions: nil, Dialog: nil,
			SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
			Kind:          attached.EventListed, Key: key, SessionID: "s-" + key, Folder: deskFolder,
			Name: key, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
			Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
			Notice: attached.Notice{Line: "", Detail: ""},
		})
	}

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topics were never made")
		}
	}

	first := current.record(deskKey)
	second := current.record(keyOther)

	if first == nil || second == nil || first.ThreadID == second.ThreadID {
		t.Fatalf("records = %+v and %+v, want two topics", first, second)
	}

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: first.ChatID, ThreadID: first.ThreadID, Text: "for the first",
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: second.ChatID, ThreadID: second.ThreadID, Text: "for the second",
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	want := []handedOffer{
		{key: deskKey, text: "for the first"}, {key: keyOther, text: "for the second"},
	}
	got := port.taken()

	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("offers = %+v, want %+v", got, want)
	}
}

func TestDeskMessageThatDoesNotRunGetsItsAnswer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		text       string
		answer     error
		wantText   string
		wantOffers int
	}{
		{
			name: "slash text", text: compactCommand, answer: nil, wantText: deskCommandText,
			wantOffers: 0,
		},
		{name: "stop", text: "/stop", answer: nil, wantText: deskCommandText, wantOffers: 0},
		{name: "mode", text: "/mode", answer: nil, wantText: deskCommandText, wantOffers: 0},
		{name: "model", text: "/model", answer: nil, wantText: deskCommandText, wantOffers: 0},
		{name: "effort", text: "/effort", answer: nil, wantText: deskCommandText, wantOffers: 0},
		{name: "close", text: "/close", answer: nil, wantText: deskCommandText, wantOffers: 0},
		{name: "no text", text: "", answer: nil, wantText: onlyTextAndFilesText, wantOffers: 0},
		{
			name: "no add-on", text: phoneText, answer: attached.RefusalError{Text: refusalText},
			wantText:   refusalText,
			wantOffers: 1,
		},
		{
			name: "gone session", text: phoneText, answer: errGone,
			wantText: deskNotReachedText, wantOffers: 1,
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

			port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: test.answer}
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
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName,
					CommunityChannelID: 9, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					CommunityAccessHash: 0, MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: "",
				Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskCommands: nil, DeskHandOver: port.offer,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

			current.handleListed(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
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

			found := current.record(deskKey)

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: test.text,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.thread() == found.ThreadID && call.text() == noticeOpen+test.wantText+noticeClose
			})

			if len(port.taken()) != test.wantOffers {
				t.Fatalf("offers = %+v, want %d", port.taken(), test.wantOffers)
			}
		})
	}
}

func TestDeskMessageToAnIdleSessionGetsNoWaitingReaction(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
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
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName,
			CommunityChannelID: 9, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			CommunityAccessHash: 0, MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: port.offer,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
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

	found := current.record(deskKey)

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: phoneText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: compactCommand,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == found.ThreadID && call.text() == noticeOpen+deskCommandText+noticeClose
	})

	if reactions := fake.all("setMessageReaction"); len(reactions) != 0 {
		t.Fatalf("reactions = %+v, want none for an idle session", reactions)
	}
}

func TestDeskMessageThatWaitsGetsTheWaitingReactionAndNoNote(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		listedBusy bool
		events     []attached.EventKind
		earlier    bool
	}{
		{
			name: "turn is open", listedBusy: false, events: []attached.EventKind{attached.EventPrompt},
			earlier: false,
		},
		{name: "session is busy", listedBusy: true, events: nil, earlier: false},
		{
			name: "session waits at the desk", listedBusy: false,
			events:  []attached.EventKind{attached.EventPrompt, attached.EventWaiting},
			earlier: false,
		},
		{
			name: "earlier message was not seen yet", listedBusy: false, events: nil, earlier: true,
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

			port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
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
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName,
					CommunityChannelID: 9, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					CommunityAccessHash: 0, MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: "",
				Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskCommands: nil, DeskHandOver: port.offer,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

			current.handleListed(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
				Busy: test.listedBusy, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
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

			for _, kind := range test.events {
				current.handleDeskEvent(t.Context(), attached.Event{
					Questions: nil, Dialog: nil,
					SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
					Kind:          kind, Key: deskKey, SessionID: "s1", Folder: deskFolder, Name: deskName,
					ProcessID: 4242, Text: promptFixIt, Step: attached.Step{Tool: "", Detail: ""},
					Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
					Notice: attached.Notice{Line: "", Detail: ""},
				})
			}

			found := current.record(deskKey)

			if test.earlier {
				current.handleMessage(t.Context(), bot.Message{
					ID: 10, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: "earlier",
					Caption: "", AlbumID: "", Attachments: nil,
					TopicMessage: false, TopicName: "",
				})
			}

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: phoneText,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})
			current.handleMessage(t.Context(), bot.Message{
				ID: 12, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: compactCommand,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.thread() == found.ThreadID && call.text() == noticeOpen+deskCommandText+noticeClose
			})

			reactions := fake.all("setMessageReaction")

			if len(reactions) != 1 || reactions[0].params["message_id"] != float64(11) ||
				fmt.Sprint(reactions[0].params["reaction"]) != "[map[emoji:👀 type:emoji]]" {
				t.Fatalf("reactions = %+v, want the eyes on message 11 only", reactions)
			}
		})
	}
}

func TestDeskPromptOfAHandedMessageOpensTheTurnWithoutAPostAndTheNextOneIsPosted(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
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
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: port.offer,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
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

	found := current.record(deskKey)
	prompt := attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "  " + phoneText + "\n",
		Step: attached.Step{Tool: "", Detail: ""}, Busy: false, PlaceholderName: "",
		RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	}
	answer := attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: answerDone, Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	}

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: phoneText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleDeskEvent(t.Context(), prompt)

	afterPhone := len(account.posted())
	turnOpen := current.desks.sessions[deskKey].turn != nil

	current.handleDeskEvent(t.Context(), answer)
	current.handleDeskEvent(t.Context(), prompt)

	afterDesk := account.posted()

	if afterPhone != 0 || !turnOpen || len(afterDesk) != 1 ||
		strings.TrimSpace(afterDesk[0].text) != phoneText {
		t.Fatalf(
			"posts = %d then %+v, turn open = %v, want none for the phone message and one for the desk",
			afterPhone, afterDesk, turnOpen,
		)
	}
}

func TestDeskStopDropsAHandedTextWhoseEchoNeverCame(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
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
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: port.offer,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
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

	found := current.record(deskKey)
	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: phoneText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	port.finish(0, attached.PromptEntered)

	select {
	case call := <-current.calls:
		call()
	case <-time.After(waitForFinish):
		t.Fatal("the entered report never reached the loop")
	}

	beforeStop := len(current.desks.sessions[deskKey].handed)

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: answerDone, Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	afterStop := len(current.desks.sessions[deskKey].handed)

	if beforeStop != 1 || afterStop != 0 {
		t.Fatalf("handed texts = %d before the stop and %d after, want 1 and 0", beforeStop, afterStop)
	}
}

func TestDeskMessageWithoutAHandOverPortIsAnsweredAsNotReached(t *testing.T) {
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
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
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

	found := current.record(deskKey)

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: phoneText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == found.ThreadID && call.text() == noticeOpen+deskNotReachedText+noticeClose
	})
}

func TestDeskMessageThatFailsToEnterIsAnsweredAndNotKeptForTheEcho(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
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
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: port.offer,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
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

	found := current.record(deskKey)

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: phoneText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	port.finish(0, attached.PromptFailed)

	select {
	case call := <-current.calls:
		call()
	case <-time.After(waitForFinish):
		t.Fatal("the failure never reached the loop")
	}

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == found.ThreadID && call.text() == noticeOpen+deskNotReachedText+noticeClose
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: phoneText, Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	if len(account.posted()) != 1 {
		t.Fatalf("posts = %+v, want the later desk prompt posted", account.posted())
	}
}

func TestMessageToAnEndedDeskSessionWhoseFolderIsGoneStaysEnded(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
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
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: port.offer,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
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

	found := current.record(deskKey)

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventEnd, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name:      deskName,
		ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""}, Busy: false,
		PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: phoneText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == found.ThreadID && call.text() ==
			noticeOpen+"Cannot continue this session. The folder "+deskFolder+
				" no longer exists. The session stays ended."+noticeClose
	})

	if len(port.taken()) != 0 {
		t.Fatalf("offers = %+v, want none for an ended session", port.taken())
	}
}

func TestEnteredReportBeforeTheStopOfThePreviousTurnKeepsTheHandedText(t *testing.T) {
	t.Parallel()

	desk := &deskSession{
		key: deskKey, topic: topicKey{chatID: 0, threadID: 0}, seenName: "", waiting: false,
		busy: false, ignoresListedBusy: false, placeholder: false, changed: time.Time{},
		turn: nil, turns: 0, handed: nil,
	}

	desk.openTurn()

	desk.handed = []handedText{{
		text: phoneText, messageID: 0, marked: false, entered: false, forgetAtTurn: 0,
		origin: speechOrigin{spoken: false, language: ""}, command: false,
	}}

	desk.markEntered(phoneText, 0)

	if desk.forgets(desk.handed[0]) {
		t.Fatal("the stop of the earlier turn forgot the entered text of the next prompt")
	}

	if desk.echoIndex(phoneText) < 0 {
		t.Fatal("the stop of the earlier turn dropped the entered text of the next prompt")
	}
}

func TestDeskPromptWithTheTextOfAWaitingPhoneMessageIsNotTakenAsItsEcho(t *testing.T) {
	t.Parallel()

	desk := &deskSession{
		key: deskKey, topic: topicKey{chatID: 0, threadID: 0}, seenName: "", waiting: false,
		busy: true, ignoresListedBusy: false, placeholder: false, changed: time.Time{},
		turn: nil, turns: 0, handed: nil,
	}

	desk.handed = []handedText{{
		text: phoneText, messageID: 0, marked: false, entered: false, forgetAtTurn: 0,
		origin: speechOrigin{spoken: false, language: ""}, command: false,
	}}

	if desk.echoIndex(phoneText) >= 0 {
		t.Fatal("a desk prompt took a phone message that had not entered yet")
	}

	desk.markEntered(phoneText, 0)

	if desk.echoIndex(phoneText) < 0 {
		t.Fatal("the entered phone message was not taken by its prompt")
	}
}

func TestDeskMessageAfterTheEndOfATurnGetsNoWaitingReactionAndNoSecondPost(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		events           []attached.EventKind
		tapsKeepPlanning bool
	}{
		{
			name:             "answer to an open turn",
			events:           []attached.EventKind{attached.EventPrompt, attached.EventAnswer},
			tapsKeepPlanning: false,
		},
		{
			name:             "stop from Telegram",
			events:           []attached.EventKind{attached.EventPlan},
			tapsKeepPlanning: true,
		},
		{
			name:             "answer to a recovered session with no open turn",
			events:           []attached.EventKind{attached.EventAnswer},
			tapsKeepPlanning: false,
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

			port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil,
				DeskRevise: func(string, string, bool) error { return nil },
				Bot:        bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false,
					Projects: map[string]store.Project{deskFolder: {
						Group: store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true}, Linked: true,
					}},
					Sessions: []store.Session{{
						ID: deskKey, Folder: deskFolder, ChatID: deskChat, ThreadID: deskThread,
						TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Now(),
						EndedAt: time.Time{}, ProcessID: 4242, ProgressMessageID: 0, Prompted: false,
						Desk: true, ConversationID: "s1", StartID: "", FreshConversation: false,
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
				DeskCommands: nil, DeskHandOver: port.offer,
				DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

			current.recoverDesks(t.Context())

			for _, kind := range test.events {
				current.handleDeskEvent(t.Context(), attached.Event{
					Questions: nil, Dialog: nil,
					SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
					Kind:          kind, Key: deskKey, SessionID: "s1", Folder: deskFolder, Name: deskName,
					ProcessID: 4242, Text: promptFixIt, Step: attached.Step{Tool: "", Detail: ""},
					Busy: false, PlaceholderName: "", RequestID: planRequest, WorkFolder: "",
					InputKey: "", Notice: attached.Notice{Line: "", Detail: ""},
				})
			}

			if test.tapsKeepPlanning {
				planSent := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
					return call.buttons()[keepButton] != ""
				})
				current.handleCallback(t.Context(), bot.Callback{
					ID: deskTapFirst, ChatID: deskChat, ThreadID: deskThread,
					MessageID: 0, Data: planSent.buttons()[keepButton],
				})
			}

			current.handleListed(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
				Busy: true, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Notice: attached.Notice{Line: "", Detail: ""},
			})
			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: phoneText,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})
			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: phoneText,
				Step: attached.Step{Tool: "", Detail: ""}, Busy: false, PlaceholderName: "",
				RequestID: "", WorkFolder: "", InputKey: "",
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			port.finish(len(port.taken())-1, attached.PromptEntered)

			for len(current.calls) > 0 {
				call := <-current.calls
				call()
			}

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: answerDone,
				Step: attached.Step{Tool: "", Detail: ""}, Busy: false, PlaceholderName: "",
				RequestID: "", WorkFolder: "", InputKey: "",
				Notice: attached.Notice{Line: "", Detail: ""},
			})
			current.sendNotice(topicKey{chatID: deskChat, threadID: deskThread}, "marker")
			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.Contains(call.text(), "marker")
			})

			reactions := fake.all("setMessageReaction")
			posted := slices.ContainsFunc(account.posted(), func(post deskPost) bool {
				return strings.TrimSpace(post.text) == phoneText
			})
			offers := port.taken()
			handed := current.desks.sessions[deskKey].handed

			if len(reactions) != 0 || posted || len(offers) != 1 || len(handed) != 0 {
				t.Fatalf(
					"reactions = %+v, posted again = %v, offers = %+v, handed = %+v",
					reactions, posted, offers, handed,
				)
			}
		})
	}
}

func TestDeskSessionThatShowedIdleAfterATurnCountsAsBusyAgain(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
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
			MainLinked: false,
			Projects: map[string]store.Project{deskFolder: {
				Group: store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true}, Linked: true,
			}},
			Sessions: []store.Session{{
				ID: deskKey, Folder: deskFolder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Now(),
				EndedAt: time.Time{}, ProcessID: 4242, ProgressMessageID: 0, Prompted: false,
				Desk: true, ConversationID: "s1", StartID: "",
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
		DeskCommands: nil, DeskHandOver: port.offer,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	current.recoverDesks(t.Context())

	for _, kind := range []attached.EventKind{attached.EventPrompt, attached.EventAnswer} {
		current.handleDeskEvent(t.Context(), attached.Event{
			Questions: nil, Dialog: nil,
			SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
			Kind:          kind, Key: deskKey, SessionID: "s1", Folder: deskFolder, Name: deskName,
			ProcessID: 4242, Text: promptFixIt, Step: attached.Step{Tool: "", Detail: ""},
			Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
			Notice: attached.Notice{Line: "", Detail: ""},
		})
	}

	for _, busy := range []bool{false, true} {
		current.handleListed(t.Context(), attached.Event{
			Questions: nil, Dialog: nil,
			SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
			Kind:          attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
			Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
			Busy: busy, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
			Notice: attached.Notice{Line: "", Detail: ""},
		})
	}

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: phoneText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.sendNotice(topicKey{chatID: deskChat, threadID: deskThread}, "marker")
	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), "marker")
	})

	reactions := fake.all("setMessageReaction")

	if len(reactions) != 1 || reactions[0].params["message_id"] != float64(11) {
		t.Fatalf("reactions = %+v, want the eyes on message 11", reactions)
	}
}

func TestDeskTurnThatContinuesAfterItsAnswerShowsTheNextAnswer(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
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
			MainLinked: false,
			Projects: map[string]store.Project{deskFolder: {
				Group: store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true}, Linked: true,
			}},
			Sessions: []store.Session{{
				ID: deskKey, Folder: deskFolder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Now(),
				EndedAt: time.Time{}, ProcessID: 4242, ProgressMessageID: 0, Prompted: false,
				Desk: true, ConversationID: "s1", StartID: "",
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
		DeskCommands: nil, DeskHandOver: port.offer,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	current.recoverDesks(t.Context())

	for _, kind := range []attached.EventKind{attached.EventPrompt, attached.EventAnswer} {
		current.handleDeskEvent(t.Context(), attached.Event{
			Questions: nil, Dialog: nil,
			SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
			Kind:          kind, Key: deskKey, SessionID: "s1", Folder: deskFolder, Name: deskName,
			ProcessID: 4242, Text: promptFixIt, Step: attached.Step{Tool: "", Detail: ""},
			Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
			Notice: attached.Notice{Line: "", Detail: ""},
		})
	}

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Busy: true, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "second answer",
		Step: attached.Step{Tool: "", Detail: ""}, Busy: false, PlaceholderName: "",
		RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.sendNotice(topicKey{chatID: deskChat, threadID: deskThread}, "marker")
	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), "marker")
	})

	answered := slices.ContainsFunc(fake.all(methodSendMessage), func(call telegramCall) bool {
		return strings.Contains(call.text(), "second answer")
	})

	if !answered {
		t.Fatalf("messages = %+v, want the second answer", fake.all(methodSendMessage))
	}
}

func TestThePromptOfACommandTakesTheHandedCommandWithItsExactText(t *testing.T) {
	t.Parallel()

	desk := &deskSession{
		key: deskKey, topic: topicKey{chatID: 0, threadID: 0}, seenName: "", waiting: false,
		busy: true, ignoresListedBusy: false, placeholder: false, changed: time.Time{},
		turn: nil, turns: 0, handed: []handedText{
			{
				text: "/deploy a", messageID: 1, marked: false, entered: false, forgetAtTurn: 0,
				origin: speechOrigin{spoken: false, language: ""}, command: true,
			},
			{
				text: "/deploy b", messageID: 2, marked: false, entered: false, forgetAtTurn: 0,
				origin: speechOrigin{spoken: false, language: ""}, command: true,
			},
		},
	}

	index := desk.echoIndex("/deploy b")

	if index != 1 {
		t.Fatalf("index = %d, want the second entry", index)
	}
}
