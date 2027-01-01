package reconcile

import (
	"context"
	"errors"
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

var errNoTopic = errors.New("no topic")

const (
	requestFirst  = "r1"
	requestSecond = "r2"
	requestText   = "rm -rf build"
	queueDrained  = "queue drained"
	askedText     = "The session asks to use Bash:\nrm -rf build"
	waitsForYou   = "Waits for you · 1 step"
	workingAgain  = "Working · 1 step"
	inputBash     = "Bash:a"
	inputOther    = "Bash:b"
)

func TestDeskPermissionShowsButtonsAndGivesTheTapToTheDriver(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		button     string
		wantAnswer string
		wantNotice string
	}{
		{
			name: "allow", button: "Allow", wantAnswer: "r1:true:", wantNotice: "Allowed.",
		},
		{
			name: "refuse", button: "Refuse", wantAnswer: "r1:false:The owner refused this.",
			wantNotice: "Refused.",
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

			var (
				answered []string
				released []string
			)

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
				DeskAllow: func(id string) error {
					answered = append(answered, id+":true:")

					return nil
				},
				DeskRefuse: func(id, reason string) error {
					answered = append(answered, id+":false:"+reason)

					return nil
				},
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				DeskRelease: func(id string) error {
					released = append(released, id)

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

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: toolBash, Detail: stepMake},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			fake.waitForSendOrEdit(t, func(call telegramCall) bool {
				return strings.Contains(call.text(), workingAgain)
			})

			current.handleDeskEvent(t.Context(), attached.Event{
				Busy: false, PlaceholderName: "", RequestID: requestFirst, WorkFolder: "", InputKey: inputBash,
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventPermission, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: requestText,
				Step:   attached.Step{Tool: toolBash, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			sent := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == askedText
			})

			markup, _ := sent.params["reply_markup"].(map[string]any)
			rows, _ := markup["inline_keyboard"].([]any)
			buttons := map[string]string{}

			for _, row := range rows {
				cells, _ := row.([]any)

				for _, cell := range cells {
					button, _ := cell.(map[string]any)
					label, _ := button["text"].(string)
					data, _ := button["callback_data"].(string)
					buttons[label] = data
				}
			}

			fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
				return strings.Contains(call.text(), waitsForYou)
			})

			current.showList(topicKey{chatID: deskChat, threadID: deskThread}, "")

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.Contains(call.text(), "desk · Waits for you")
			})

			if len(buttons) != 2 || sent.params["disable_notification"] == true {
				t.Fatalf("buttons = %v, message = %+v", buttons, sent.params)
			}

			tap := bot.Callback{
				ID: "cb1", ChatID: deskChat, ThreadID: deskThread, MessageID: 0, Data: buttons[test.button],
			}

			current.handleCallback(t.Context(), tap)

			fake.waitFor(t, "answerCallbackQuery", func(call telegramCall) bool {
				return call.text() == test.wantNotice
			})
			fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
				return strings.Contains(call.text(), askedText) &&
					strings.HasSuffix(call.text(), test.wantNotice)
			})
			fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
				return strings.Contains(call.text(), workingAgain)
			})

			current.handleCallback(t.Context(), bot.Callback{
				ID: "cb2", ChatID: deskChat, ThreadID: deskThread, MessageID: 0, Data: buttons[test.button],
			})

			fake.waitFor(t, "answerCallbackQuery", func(call telegramCall) bool {
				return call.text() == "This request is no longer open."
			})

			if !slices.Equal(answered, []string{test.wantAnswer}) || len(released) != 0 ||
				len(current.desks.permissions) != 0 {
				t.Fatalf("answered = %v, released = %v", answered, released)
			}
		})
	}
}

func TestDeskPermissionOpensATurnAndShowsTwoRequestsAsTwoMessages(t *testing.T) {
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

	var (
		answered []string
		released []string
	)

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
		DeskAllow: func(id string) error {
			answered = append(answered, id+":true:")

			return nil
		},
		DeskRefuse: func(id, reason string) error {
			answered = append(answered, id+":false:"+reason)

			return nil
		},
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		DeskRelease: func(id string) error {
			released = append(released, id)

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

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: toolBash, Detail: stepMake},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitForSendOrEdit(t, func(call telegramCall) bool {
		return strings.Contains(call.text(), workingAgain)
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: answerDone, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: requestFirst, WorkFolder: "",
		InputKey: inputBash,
		Kind:     attached.EventPermission, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: requestText,
		Step:   attached.Step{Tool: toolBash, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: requestSecond, WorkFolder: "", InputKey: inputOther,
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventPermission, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: requestText,
		Step:   attached.Step{Tool: toolBash, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	if current.desks.sessions[deskKey].turn == nil {
		t.Fatal("the permission request opened no turn")
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: toolBash, Detail: stepMake},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventWaiting, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	desk := current.desks.sessions[deskKey]

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), waitsForYou)
	})

	deadline := time.After(waitForFinish)

	for sent := 0; sent < 2; {
		sent = 0

		for _, call := range fake.all(methodSendMessage) {
			if call.text() == askedText {
				sent++
			}
		}

		select {
		case <-deadline:
			t.Fatal("fewer than 2 permission requests were sent")
		case <-time.After(10 * time.Millisecond):
		}
	}

	if desk.turn == nil || !desk.waiting || len(current.desks.permissions) != 2 {
		t.Fatalf("turn = %v, waiting = %v, requests = %d", desk.turn, desk.waiting,
			len(current.desks.permissions))
	}

	for _, call := range fake.all("editMessageText") {
		if strings.Contains(call.text(), "Waits for you at the desk") {
			t.Fatalf("the notification replaced the state: %q", call.text())
		}
	}
}

func TestDeskPermissionOfASessionWithNoTopicIsReleasedAndShowsNothing(t *testing.T) {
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

	var (
		answered []string
		released []string
	)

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
		DeskAllow: func(id string) error {
			answered = append(answered, id+":true:")

			return nil
		},
		DeskRefuse: func(id, reason string) error {
			answered = append(answered, id+":false:"+reason)

			return nil
		},
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		DeskRelease: func(id string) error {
			released = append(released, id)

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

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: toolBash, Detail: stepMake},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitForSendOrEdit(t, func(call telegramCall) bool {
		return strings.Contains(call.text(), workingAgain)
	})

	sentBefore := len(fake.all(methodSendMessage))

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "r9", WorkFolder: "", InputKey: inputBash,
		Kind: attached.EventPermission, Key: "local_unknown", SessionID: "s9", Folder: deskFolder,
		Name: deskName, ProcessID: 4243, Text: requestText,
		Step:   attached.Step{Tool: toolBash, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	if !slices.Equal(released, []string{"r9"}) || len(answered) != 0 ||
		len(fake.all(methodSendMessage)) != sentBefore || len(current.desks.permissions) != 0 {
		t.Fatalf("released = %v, answered = %v, requests = %d", released, answered,
			len(current.desks.permissions))
	}
}

func TestDeskPermissionEndsWithANoteAndNeverGivesADecisionInEachOtherCase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		kind        attached.EventKind
		requestID   string
		inputKey    string
		text        string
		wantNote    string
		wantRelease bool
		wantShown   string
	}{
		{
			name: "request gone", kind: attached.EventRequestGone, requestID: requestFirst,
			inputKey: inputBash, text: "",
			wantNote: answeredAtDeskText, wantRelease: false, wantShown: workingAgain,
		},
		{
			name: "request expired", kind: attached.EventRequestExpired, requestID: requestFirst,
			inputKey: inputBash, text: "",
			wantNote: notAnsweredInTimeText, wantRelease: false, wantShown: "Waits for you at the desk",
		},
		{
			name: "finished tool with the same input", kind: attached.EventFinished, requestID: "",
			inputKey: inputBash, text: "",
			wantNote: answeredAtDeskText, wantRelease: true, wantShown: workingAgain,
		},
		{
			name: "answer of the turn", kind: attached.EventAnswer, requestID: "", inputKey: "",
			text:     answerDone,
			wantNote: answeredAtDeskText, wantRelease: true, wantShown: "",
		},
		{
			name: "next prompt", kind: attached.EventPrompt, requestID: "", inputKey: "", text: "next",
			wantNote: answeredAtDeskText, wantRelease: true, wantShown: "",
		},
		{
			name: "end of the session", kind: attached.EventEnd, requestID: "", inputKey: "", text: "",
			wantNote: sessionEndedOutcome, wantRelease: true, wantShown: "",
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

			var (
				answered []string
				released []string
			)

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
				DeskAllow: func(id string) error {
					answered = append(answered, id)

					return nil
				},
				DeskRefuse: func(id, _ string) error {
					answered = append(answered, id)

					return nil
				},
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				DeskRelease: func(id string) error {
					released = append(released, id)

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

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: toolBash, Detail: stepMake},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			fake.waitForSendOrEdit(t, func(call telegramCall) bool {
				return strings.Contains(call.text(), workingAgain)
			})

			current.handleDeskEvent(t.Context(), attached.Event{
				Busy: false, PlaceholderName: "", RequestID: requestFirst, WorkFolder: "", InputKey: inputBash,
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventPermission, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: requestText,
				Step:   attached.Step{Tool: toolBash, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == askedText
			})

			fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
				return strings.Contains(call.text(), waitsForYou)
			})

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Busy:          false, PlaceholderName: "", RequestID: test.requestID, WorkFolder: "",
				InputKey: test.inputKey, Kind: test.kind, Key: deskKey, SessionID: "s1",
				Folder: deskFolder, Name: deskName, ProcessID: 4242, Text: test.text,
				Step: attached.Step{Tool: "", Detail: ""}, Notice: attached.Notice{Line: "", Detail: ""},
			})

			for len(current.desks.starts) > 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the topic was never made")
				}
			}

			fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
				return strings.Contains(call.text(), askedText) &&
					strings.HasSuffix(call.text(), test.wantNote)
			})

			if test.wantShown != "" {
				fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
					return strings.Contains(call.text(), test.wantShown)
				})
			}

			wantReleased := []string(nil)
			if test.wantRelease {
				wantReleased = []string{requestFirst}
			}

			if len(answered) != 0 || !slices.Equal(released, wantReleased) ||
				len(current.desks.permissions) != 0 {
				t.Fatalf("answered = %v, released = %v, open = %d", answered, released,
					len(current.desks.permissions))
			}
		})
	}
}

func TestDeskPermissionStaysOpenWhenAnotherToolFinished(t *testing.T) {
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

	var (
		answered []string
		released []string
	)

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
		DeskAllow: func(id string) error {
			answered = append(answered, id+":true:")

			return nil
		},
		DeskRefuse: func(id, reason string) error {
			answered = append(answered, id+":false:"+reason)

			return nil
		},
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		DeskRelease: func(id string) error {
			released = append(released, id)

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

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: toolBash, Detail: stepMake},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitForSendOrEdit(t, func(call telegramCall) bool {
		return strings.Contains(call.text(), workingAgain)
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: requestFirst, WorkFolder: "",
		InputKey: inputBash,
		Kind:     attached.EventPermission, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: requestText,
		Step:   attached.Step{Tool: toolBash, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: inputOther,
		Kind: attached.EventFinished, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	if len(current.desks.permissions) != 1 || len(released) != 0 || len(answered) != 0 {
		t.Fatalf("open = %d, released = %v, answered = %v", len(current.desks.permissions), released,
			answered)
	}
}

func TestDeskPermissionEndsWhenTgcStopsAndDiscardsWhenTheTopicIsDeleted(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		end      func(current *loop)
		wantNote string
	}{
		{
			name: "tgc stops", end: func(current *loop) { current.releaseDesks() },
			wantNote: tgcStoppedText,
		},
		{
			name: "process gone",
			end: func(current *loop) {
				current.options.DeskAlive = func(context.Context, int, string) bool { return false }
				current.sweepDesks(context.Background())
			},
			wantNote: sessionEndedOutcome,
		},
		{
			name: "topic deleted",
			end: func(current *loop) {
				current.dropTopic(topicKey{chatID: deskChat, threadID: deskThread})
			},
			wantNote: "",
		},
		{
			name: "group deleted",
			end: func(current *loop) {
				current.dropChat(deskChat)
			},
			wantNote: "",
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

			var (
				answered []string
				released []string
			)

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
				DeskAllow: func(id string) error {
					answered = append(answered, id+":true:")

					return nil
				},
				DeskRefuse: func(id, reason string) error {
					answered = append(answered, id+":false:"+reason)

					return nil
				},
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				DeskRelease: func(id string) error {
					released = append(released, id)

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

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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

			current.handleDeskEvent(t.Context(), attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
				Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: toolBash, Detail: stepMake},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			fake.waitForSendOrEdit(t, func(call telegramCall) bool {
				return strings.Contains(call.text(), workingAgain)
			})

			current.handleDeskEvent(t.Context(), attached.Event{
				Busy: false, PlaceholderName: "", RequestID: requestFirst, WorkFolder: "", InputKey: inputBash,
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventPermission, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: requestText,
				Step:   attached.Step{Tool: toolBash, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == askedText
			})

			test.end(current)

			if test.wantNote != "" {
				fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
					return strings.Contains(call.text(), askedText) &&
						strings.HasSuffix(call.text(), test.wantNote)
				})
			} else {
				_, err := current.sends.Send(bot.Outgoing{
					ChatID: deskChat, ThreadID: deskThread, Text: queueDrained,
					Format: bot.FormatPlain, Urgent: true, Silent: true, ReplyTo: 0, Rows: nil,
				})
				if err != nil {
					t.Fatal(err)
				}

				fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
					return call.text() == queueDrained
				})

				for _, call := range fake.all("editMessageText") {
					if strings.Contains(call.text(), askedText) {
						t.Fatalf("the request message was edited: %q", call.text())
					}
				}
			}

			if len(answered) != 0 || !slices.Equal(released, []string{requestFirst}) ||
				len(current.desks.permissions) != 0 {
				t.Fatalf("answered = %v, released = %v, open = %d", answered, released,
					len(current.desks.permissions))
			}
		})
	}
}

func TestDeskPermissionClosesOnlyTheRequestWithTheInputOfTheFinishedTool(t *testing.T) {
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

	var (
		answered []string
		released []string
	)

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
		DeskAllow: func(id string) error {
			answered = append(answered, id+":true:")

			return nil
		},
		DeskRefuse: func(id, reason string) error {
			answered = append(answered, id+":false:"+reason)

			return nil
		},
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		DeskRelease: func(id string) error {
			released = append(released, id)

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

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: requestFirst, WorkFolder: "",
		InputKey: inputBash,
		Kind:     attached.EventPermission, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: requestText,
		Step:   attached.Step{Tool: toolBash, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: requestSecond, WorkFolder: "", InputKey: inputOther,
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventPermission, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: requestText,
		Step:   attached.Step{Tool: toolBash, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	deadline := time.After(waitForFinish)

	for sent := 0; sent < 2; {
		sent = 0

		for _, call := range fake.all(methodSendMessage) {
			if call.text() == askedText {
				sent++
			}
		}

		select {
		case <-deadline:
			t.Fatal("fewer than 2 permission requests were sent")
		case <-time.After(10 * time.Millisecond):
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: inputOther,
		Kind: attached.EventFinished, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: requestText,
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	open := current.permissionsOf(deskKey)

	stayed := len(open) == 1 && open[0].requestID == requestFirst

	if !stayed || !slices.Equal(released, []string{requestSecond}) || len(answered) != 0 {
		t.Fatalf("open = %d, released = %v, answered = %v", len(open), released, answered)
	}
}

func TestDeskPermissionReleasesTheRequestsThatNoPathShows(t *testing.T) {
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

	var (
		answered []string
		released []string
	)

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
		DeskAllow: func(id string) error {
			answered = append(answered, id+":true:")

			return nil
		},
		DeskRefuse: func(id, reason string) error {
			answered = append(answered, id+":false:"+reason)

			return nil
		},
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		DeskRelease: func(id string) error {
			released = append(released, id)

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

	own := &fakeSession{
		mutex: sync.Mutex{}, id: deskKey, pid: 4242, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}

	current.live[topicKey{chatID: deskChat, threadID: 9}] = &liveSession{
		key: topicKey{chatID: deskChat, threadID: 9}, id: deskKey, changed: time.Time{},
		session: own, prompted: false, busy: false, closing: false, queue: nil, turn: nil,
		turns: 0, dropped: 0, cleared: false, openAtTurnEnd: nil,
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "owned", WorkFolder: "",
		InputKey: inputBash,
		Kind:     attached.EventPermission, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: requestText,
		Step:   attached.Step{Tool: toolBash, Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	current.deskTopicFailed(
		t.Context(),
		attached.Event{
			Questions: nil, Dialog: nil,
			SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
			Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
			Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
			Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
			Notice: attached.Notice{Line: "", Detail: ""},
		},
		[]attached.Event{{
			Questions: nil, Dialog: nil,
			SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
			Busy:          false, PlaceholderName: "", RequestID: "queued", WorkFolder: "",
			InputKey: inputBash,
			Kind:     attached.EventPermission, Key: deskKey, SessionID: "s1", Folder: deskFolder,
			Name: deskName, ProcessID: 4242, Text: requestText,
			Step:   attached.Step{Tool: toolBash, Detail: ""},
			Notice: attached.Notice{Line: "", Detail: ""},
		}},
		errNoTopic,
	)

	if !slices.Equal(released, []string{"owned", "queued"}) || len(answered) != 0 {
		t.Fatalf("released = %v, answered = %v", released, answered)
	}
}
