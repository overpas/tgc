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
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	reactionMethod = "setMessageReaction"
	assistantPID   = 7007
	assistantHome  = "/tgc"
	askedID        = "ask"
	oneText        = "start one"
	otherText      = "stop other"
	thirdText      = "three"
	greeting       = "hello"
	sonnetModel    = "sonnet"
)

func TestAssistantTakesTheMessagesInOrderInOneProcessAndAnswersInTheMainChat(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: assistantPID, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
	}
	starts := 0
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
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: assistantHome, SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.startAssistant = func(
		_ context.Context, folder, _ string, spec owned.AssistantSpec,
	) startedAssistant {
		starts++

		if folder != assistantHome || len(spec.Tools) == 0 {
			t.Errorf("start in %q with %d tools", folder, len(spec.Tools))
		}

		return startedAssistant{session: assistant, err: nil}
	}
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		assistant.Stop()
		current.forwarders.Wait()
		stop()
		running.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 10, ChatID: ownerChatID, ThreadID: 0, Text: listCommand, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	startsBefore := starts

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: oneText, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: ownerChatID, ThreadID: 0, Text: otherText, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	sentWhileBusy := assistant.sentTexts()

	fake.waitFor(t, reactionMethod, func(call telegramCall) bool {
		return call.params["message_id"] == float64(12)
	})

	result := owned.Event{
		Kind: owned.EventResult, Text: "**Done**", Failed: false, Stopped: false,
		Request: owned.Request{ID: "", Tool: "", Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
	}
	current.handleAssistantEvent(t.Context(), assistant, result)

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == "<b>Done</b>"
	})
	fake.waitFor(t, reactionMethod, func(call telegramCall) bool {
		reaction, _ := call.params["reaction"].([]any)

		return call.params["message_id"] == float64(12) && len(reaction) == 0
	})

	if startsBefore != 0 || starts != 1 || !slices.Equal(sentWhileBusy, []string{oneText}) ||
		!slices.Equal(assistant.sentTexts(), []string{oneText, otherText}) {
		t.Fatalf("starts = %d then %d, sent = %v then %v", startsBefore, starts,
			sentWhileBusy, assistant.sentTexts())
	}
}

func TestAssistantThatCannotStartGivesTheReasonAndTheNextMessageTriesAgain(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	starts := 0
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
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.startAssistant = func(
		context.Context, string, string, owned.AssistantSpec,
	) startedAssistant {
		starts++

		return startedAssistant{session: nil, err: errNetwork}
	}
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: oneText, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: ownerChatID, ThreadID: 0, Text: otherText, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 13, ChatID: ownerChatID, ThreadID: 0, Text: listCommand, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noSessionsText
	})

	notices := 0

	for _, call := range fake.all(methodSendMessage) {
		if call.text() == noticeOpen+assistantStartText+errNetwork.Error()+noticeClose {
			notices++
		}
	}

	if starts != 2 || notices != 2 {
		t.Fatalf("starts = %d, notices = %d, want one notice for each of 2 tries", starts, notices)
	}
}

func TestAssistantThatEndsDropsTheWaitingMessagesAndTheNextMessageStartsItAgain(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	first := &fakeAssistant{
		mutex: sync.Mutex{}, pid: assistantPID, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
	}
	second := &fakeAssistant{
		mutex: sync.Mutex{}, pid: assistantPID + 1, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false,
		model: "",
	}
	next := []*fakeAssistant{first, second}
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
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.startAssistant = func(
		context.Context, string, string, owned.AssistantSpec,
	) startedAssistant {
		started := next[0]
		next = next[1:]

		return startedAssistant{session: started, err: nil}
	}
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		first.Stop()
		second.Stop()
		current.forwarders.Wait()
		stop()
		running.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: "one", Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: ownerChatID, ThreadID: 0, Text: "two", Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	ended := owned.Event{
		Kind: owned.EventEnded, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: "", Tool: "", Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
	}
	current.handleAssistantEvent(t.Context(), first, ended)

	current.handleMessage(t.Context(), bot.Message{
		ID: 13, ChatID: ownerChatID, ThreadID: 0, Text: thirdText, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+assistantEndedText+oneWaitingText+noticeClose
	})
	fake.waitFor(t, reactionMethod, func(call telegramCall) bool {
		reaction, _ := call.params["reaction"].([]any)

		return call.params["message_id"] == float64(12) && len(reaction) == 0
	})

	if !slices.Equal(second.sentTexts(), []string{thirdText}) || first.stops != 1 {
		t.Fatalf("second got %v, first stopped %d times", second.sentTexts(), first.stops)
	}
}

func TestAssistantReportsAFailedTurnAndItsRequestsAreRefused(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: assistantPID, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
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
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.assistant.session = assistant
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	for _, kind := range []owned.EventKind{
		owned.EventPermission, owned.EventQuestion, owned.EventPlan,
	} {
		asked := owned.Event{
			Kind: kind, Text: "", Failed: false, Stopped: false,
			Request: owned.Request{ID: askedID, Tool: "", Summary: ""},
			Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
		}
		current.handleAssistantEvent(t.Context(), assistant, asked)
	}

	current.handleAssistantEvent(t.Context(), assistant, owned.Event{
		Kind: owned.EventResult, Text: "Limit reached", Failed: true, Stopped: false,
		Request: owned.Request{ID: "", Tool: "", Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+"Error: Limit reached"+noticeClose
	})

	if !slices.Equal(assistant.refused, []string{askedID, askedID, askedID}) {
		t.Fatalf("refused = %v, want each request", assistant.refused)
	}
}

func TestMainChatMessagesThatAreNotTextForTheAssistantDoNotReachIt(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		message bot.Message
		answer  string
	}{
		{
			name: "a file",
			message: bot.Message{
				ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: "", Caption: "see this", AlbumID: "",
				Attachments: []bot.Attachment{{
					Kind: bot.AttachmentDocument, FileID: "f", Name: "a.txt", MIME: "", Size: 1,
				}},
				TopicMessage: false, TopicName: "",
			},
			answer: onlyTextAssistantText,
		},
		{
			name: "an empty message",
			message: bot.Message{
				ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: "", Caption: "", AlbumID: "",
				Attachments:  nil,
				TopicMessage: false, TopicName: "",
			},
			answer: onlyTextAssistantText,
		},
		{
			name: "a topic command",
			message: bot.Message{
				ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: stopCommandText, Caption: "", AlbumID: "",
				Attachments:  nil,
				TopicMessage: false, TopicName: "",
			},
			answer: "/stop works only in a session topic.",
		},
		{
			name: "an unknown command",
			message: bot.Message{
				ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: "/what", Caption: "", AlbumID: "",
				Attachments:  nil,
				TopicMessage: false, TopicName: "",
			},
			answer: helpText,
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

			starts := 0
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
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil,
				AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				SpeechEngine: nil,
			})
			current.startAssistant = func(
				context.Context, string, string, owned.AssistantSpec,
			) startedAssistant {
				starts++

				return startedAssistant{session: nil, err: errNetwork}
			}
			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.handleMessage(t.Context(), test.message)

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.HasPrefix(call.text(), noticeOpen) &&
					call.text() == noticeOpen+test.answer+noticeClose
			})

			if starts != 0 {
				t.Fatalf("starts = %d, want no start of the assistant", starts)
			}
		})
	}
}

func TestSettingsValueDoesNotReachTheAssistant(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	files := &fakeSettingsFiles{mutex: sync.Mutex{}, content: defaultContent, changes: nil}
	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: assistantPID, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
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
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, AssistantFolder: "", SettingsFiles: files,
		SpeechEngine: nil,
	})
	current.assistant.session = assistant
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: "/settings keep-days", Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: ownerChatID, ThreadID: 0, Text: "45", Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	changed := [][2]string{{keepDaysName, "45"}}

	if len(assistant.sentTexts()) != 0 || !slices.Equal(files.changed(), changed) {
		t.Fatalf("sent = %v, changes = %v, want the value to go to the settings",
			assistant.sentTexts(), files.changed())
	}
}

func TestDeskEventsOfTheAssistantProcessAreIgnoredAlsoAfterItStops(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: assistantPID, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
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
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.assistant.session = assistant
	event := attached.Event{
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Questions:     nil, Dialog: nil, Kind: attached.EventPrompt, Key: "assistant", SessionID: "a",
		Folder: assistantHome, Name: "tgc", ProcessID: assistantPID, Text: typedAtDeskText,
		Step: attached.Step{Tool: "", Detail: ""}, Busy: true, PlaceholderName: "", RequestID: "",
		WorkFolder: "", InputKey: "", Notice: attached.Notice{Line: "", Detail: ""},
	}

	current.handleDeskEvent(t.Context(), event)

	ownedWhileRunning := current.ownsProcess(assistantPID)

	ended := owned.Event{
		Kind: owned.EventEnded, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: "", Tool: "", Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
	}

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleAssistantEvent(t.Context(), assistant, ended)
	current.handleDeskEvent(t.Context(), event)

	if !ownedWhileRunning || len(current.desks.sessions)+len(current.desks.starts) != 0 ||
		len(fake.all(methodCreateTopic)) != 0 {
		t.Fatalf("owned = %t, desks = %v, want no desk session", ownedWhileRunning,
			current.desks.sessions)
	}
}

func TestShutdownStopsTheAssistantAndWritesNothingAboutIt(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: assistantPID, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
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
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.startAssistant = func(
		context.Context, string, string, owned.AssistantSpec,
	) startedAssistant {
		return startedAssistant{session: assistant, err: nil}
	}
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: greeting, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	current.shutdown(t.Context(), stop)
	running.Wait()

	if assistant.stops != 1 || len(fake.all(methodSendMessage)) != 0 {
		t.Fatalf("stops = %d, messages = %v, want one stop and no message",
			assistant.stops, fake.all(methodSendMessage))
	}
}

func TestModelCommandInTheMainChatStartsTheAssistantAndChangesItsModel(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: assistantPID, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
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
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.startAssistant = func(
		context.Context, string, string, owned.AssistantSpec,
	) startedAssistant {
		return startedAssistant{session: assistant, err: nil}
	}
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		assistant.Stop()
		current.forwarders.Wait()
		stop()
		running.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: "/" + commandModel, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	picker := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == "Model: Haiku 5.5"
	})

	current.handleCallback(t.Context(), bot.Callback{
		ID: "tap", ChatID: ownerChatID, ThreadID: 0, Data: picker.buttons()["Sonnet"],
		MessageID: 0,
	})

	ended := owned.Event{
		Kind: owned.EventEnded, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: "", Tool: "", Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
	}
	current.handleAssistantEvent(t.Context(), assistant, ended)
	current.handleCallback(t.Context(), bot.Callback{
		ID: "late", ChatID: ownerChatID, ThreadID: 0, Data: picker.buttons()["Sonnet"],
		MessageID: 0,
	})

	fake.waitFor(t, "answerCallbackQuery", func(call telegramCall) bool {
		return call.params["callback_query_id"] == "late" && call.text() == pickerGoneText
	})

	if assistant.model != sonnetModel || len(assistant.sentTexts()) != 0 {
		t.Fatalf("model = %q, sent = %v, want sonnet and no prompt", assistant.model,
			assistant.sentTexts())
	}
}

func TestModelCommandWithANameInTheMainChatChangesTheModelAtOnce(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: assistantPID, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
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
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.startAssistant = func(
		context.Context, string, string, owned.AssistantSpec,
	) startedAssistant {
		return startedAssistant{session: assistant, err: nil}
	}
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		assistant.Stop()
		current.forwarders.Wait()
		stop()
		running.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: "/" + commandModel + " " + sonnetModel,
		Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+"Model: "+sonnetModel+"."+noticeClose
	})

	if assistant.model != sonnetModel || len(current.pickers) != 0 || len(assistant.sentTexts()) != 0 {
		t.Fatalf("model = %q, pickers = %d, sent = %v, want sonnet with no picker and no prompt",
			assistant.model, len(current.pickers), assistant.sentTexts())
	}
}

func TestAssistantThatCannotBeReachedGivesTheReasonForEachMessage(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: assistantPID, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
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
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.startAssistant = func(
		context.Context, string, string, owned.AssistantSpec,
	) startedAssistant {
		return startedAssistant{session: assistant, err: nil}
	}
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		assistant.Stop()
		current.forwarders.Wait()
		stop()
		running.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: "one", Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: ownerChatID, ThreadID: 0, Text: "two", Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 13, ChatID: ownerChatID, ThreadID: 0, Text: thirdText, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	assistant.mutex.Lock()
	assistant.sendFails = true
	assistant.mutex.Unlock()

	current.handleAssistantEvent(t.Context(), assistant, owned.Event{
		Kind: owned.EventResult, Text: "Done", Failed: false, Stopped: false,
		Request: owned.Request{ID: "", Tool: "", Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 14, ChatID: ownerChatID, ThreadID: 0, Text: listCommand, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noSessionsText
	})

	notices := 0

	for _, call := range fake.all(methodSendMessage) {
		if call.text() == noticeOpen+assistantReachText+errNetwork.Error()+noticeClose {
			notices++
		}
	}

	if notices != 2 || len(current.assistant.queue) != 0 {
		t.Fatalf("notices = %d, queue = %v, want a notice for each waiting message",
			notices, current.assistant.queue)
	}
}

func TestAssistantAnswerWithNoTextNamesTheAssistant(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	assistant := &fakeAssistant{
		mutex: sync.Mutex{}, pid: assistantPID, events: make(chan owned.Event), closed: sync.Once{},
		sent: nil, answers: nil, refused: nil, stops: 0, sendFails: false, model: "",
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
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})
	current.startAssistant = func(
		context.Context, string, string, owned.AssistantSpec,
	) startedAssistant {
		return startedAssistant{session: assistant, err: nil}
	}
	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		assistant.Stop()
		current.forwarders.Wait()
		stop()
		running.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: ownerChatID, ThreadID: 0, Text: greeting, Caption: "",
		AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleAssistantEvent(t.Context(), assistant, owned.Event{
		Kind: owned.EventResult, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: "", Tool: "", Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+assistantNoTextNote+noticeClose
	})
}
