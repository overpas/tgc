package reconcile

import (
	"context"
	"io"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/store"
)

const (
	requestFirst  = "r1"
	requestSecond = "r2"
	requestText   = "rm -rf build"
	askedText     = "The session asks to use Bash:\nrm -rf build"
	waitsForYou   = "Waits for you · 1 step"
	workingAgain  = "Working · 1 step"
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
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
					Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
				Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskHandOver: nil,
				DeskAnswer: func(id string, allow bool, reason string) error {
					answered = append(answered, id+":"+strconv.FormatBool(allow)+":"+reason)

					return nil
				},
				DeskRelease: func(id string) error {
					released = append(released, id)

					return nil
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

			current.handleDeskEvent(t.Context(), attached.Event{
				Busy: false, PlaceholderName: "", RequestID: "",
				Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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
				Busy: false, PlaceholderName: "", RequestID: "",
				Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step: attached.Step{Tool: toolBash, Detail: stepMake},
			})

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.Contains(call.text(), workingAgain)
			})

			current.handleDeskEvent(t.Context(), attached.Event{
				Busy: false, PlaceholderName: "", RequestID: requestFirst,
				Kind: attached.EventRequest, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: requestText,
				Step: attached.Step{Tool: toolBash, Detail: requestText},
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
				ID: "cb1", ChatID: deskChat, ThreadID: deskThread, Data: buttons[test.button],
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
				ID: "cb2", ChatID: deskChat, ThreadID: deskThread, Data: buttons[test.button],
			})

			fake.waitFor(t, "answerCallbackQuery", func(call telegramCall) bool {
				return call.text() == "This request is no longer open."
			})

			if !slices.Equal(answered, []string{test.wantAnswer}) || len(released) != 0 ||
				len(current.desks.requests) != 0 {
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
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
			Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: nil,
		DeskAnswer: func(id string, allow bool, reason string) error {
			answered = append(answered, id+":"+strconv.FormatBool(allow)+":"+reason)

			return nil
		},
		DeskRelease: func(id string) error {
			released = append(released, id)

			return nil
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

	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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
		Busy: false, PlaceholderName: "", RequestID: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step: attached.Step{Tool: toolBash, Detail: stepMake},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), workingAgain)
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: "",
		Kind: attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: answerDone, Step: attached.Step{Tool: "", Detail: ""},
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: requestFirst,
		Kind: attached.EventRequest, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: requestText,
		Step: attached.Step{Tool: toolBash, Detail: requestText},
	})
	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: requestSecond,
		Kind: attached.EventRequest, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: requestText,
		Step: attached.Step{Tool: toolBash, Detail: requestText},
	})
	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: "",
		Kind: attached.EventWaiting, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
	})

	desk := current.desks.sessions[deskKey]

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Waits for you · 0 steps")
	})

	var asked []telegramCall

	for len(asked) < 2 {
		asked = nil

		for _, call := range fake.all(methodSendMessage) {
			if call.text() == askedText {
				asked = append(asked, call)
			}
		}

		time.Sleep(10 * time.Millisecond)
	}

	if desk.turn == nil || !desk.waiting || len(current.desks.requests) != 2 {
		t.Fatalf("turn = %v, waiting = %v, requests = %d", desk.turn, desk.waiting,
			len(current.desks.requests))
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
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
			Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: nil,
		DeskAnswer: func(id string, allow bool, reason string) error {
			answered = append(answered, id+":"+strconv.FormatBool(allow)+":"+reason)

			return nil
		},
		DeskRelease: func(id string) error {
			released = append(released, id)

			return nil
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

	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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
		Busy: false, PlaceholderName: "", RequestID: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step: attached.Step{Tool: toolBash, Detail: stepMake},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), workingAgain)
	})

	sentBefore := len(fake.all(methodSendMessage))

	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: "r9",
		Kind: attached.EventRequest, Key: "local_unknown", SessionID: "s9", Folder: deskFolder,
		Name: deskName, ProcessID: 4243, Text: requestText,
		Step: attached.Step{Tool: toolBash, Detail: requestText},
	})

	if !slices.Equal(released, []string{"r9"}) || len(answered) != 0 ||
		len(fake.all(methodSendMessage)) != sentBefore || len(current.desks.requests) != 0 {
		t.Fatalf("released = %v, answered = %v, requests = %d", released, answered,
			len(current.desks.requests))
	}
}

func TestDeskPermissionEndsWithANoteAndNeverGivesADecisionInEachOtherCase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		event       attached.Event
		wantNote    string
		wantRelease bool
		wantWorking bool
	}{
		{
			name: "request gone", event: attached.Event{
				Busy: false, PlaceholderName: "", RequestID: requestFirst,
				Kind: attached.EventRequestGone, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
			},
			wantNote: answeredAtDeskText, wantRelease: false, wantWorking: true,
		},
		{
			name: "request expired", event: attached.Event{
				Busy: false, PlaceholderName: "", RequestID: requestFirst,
				Kind: attached.EventRequestExpired, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
			},
			wantNote: notAnsweredInTimeText, wantRelease: false, wantWorking: true,
		},
		{
			name: "finished tool with the same input", event: attached.Event{
				Busy: false, PlaceholderName: "", RequestID: "",
				Kind: attached.EventFinished, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step: attached.Step{Tool: toolBash, Detail: requestText},
			},
			wantNote: answeredAtDeskText, wantRelease: true, wantWorking: true,
		},
		{
			name: "answer of the turn", event: attached.Event{
				Busy: false, PlaceholderName: "", RequestID: "",
				Kind: attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: answerDone, Step: attached.Step{Tool: "", Detail: ""},
			},
			wantNote: answeredAtDeskText, wantRelease: true, wantWorking: false,
		},
		{
			name: "next prompt", event: attached.Event{
				Busy: false, PlaceholderName: "", RequestID: "",
				Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "next", Step: attached.Step{Tool: "", Detail: ""},
			},
			wantNote: answeredAtDeskText, wantRelease: true, wantWorking: false,
		},
		{
			name: "end of the session", event: attached.Event{
				Busy: false, PlaceholderName: "", RequestID: "",
				Kind: attached.EventEnd, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
			},
			wantNote: sessionEndedOutcome, wantRelease: true, wantWorking: false,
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
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
					Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
				Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskHandOver: nil,
				DeskAnswer: func(id string, allow bool, reason string) error {
					answered = append(answered, id+":"+strconv.FormatBool(allow)+":"+reason)

					return nil
				},
				DeskRelease: func(id string) error {
					released = append(released, id)

					return nil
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

			current.handleDeskEvent(t.Context(), attached.Event{
				Busy: false, PlaceholderName: "", RequestID: "",
				Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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
				Busy: false, PlaceholderName: "", RequestID: "",
				Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step: attached.Step{Tool: toolBash, Detail: stepMake},
			})

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.Contains(call.text(), workingAgain)
			})

			current.handleDeskEvent(t.Context(), attached.Event{
				Busy: false, PlaceholderName: "", RequestID: requestFirst,
				Kind: attached.EventRequest, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: requestText,
				Step: attached.Step{Tool: toolBash, Detail: requestText},
			})

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == askedText
			})

			fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
				return strings.Contains(call.text(), waitsForYou)
			})

			current.handleDeskEvent(t.Context(), test.event)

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

			if test.wantWorking {
				fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
					return strings.Contains(call.text(), workingAgain)
				})
			}

			wantReleased := []string(nil)
			if test.wantRelease {
				wantReleased = []string{requestFirst}
			}

			if len(answered) != 0 || !slices.Equal(released, wantReleased) ||
				len(current.desks.requests) != 0 {
				t.Fatalf("answered = %v, released = %v, open = %d", answered, released,
					len(current.desks.requests))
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
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
			Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: nil,
		DeskAnswer: func(id string, allow bool, reason string) error {
			answered = append(answered, id+":"+strconv.FormatBool(allow)+":"+reason)

			return nil
		},
		DeskRelease: func(id string) error {
			released = append(released, id)

			return nil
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

	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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
		Busy: false, PlaceholderName: "", RequestID: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step: attached.Step{Tool: toolBash, Detail: stepMake},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), workingAgain)
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: requestFirst,
		Kind: attached.EventRequest, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: requestText,
		Step: attached.Step{Tool: toolBash, Detail: requestText},
	})
	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: "",
		Kind: attached.EventFinished, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: toolBash, Detail: "ls"},
	})

	if len(current.desks.requests) != 1 || len(released) != 0 || len(answered) != 0 {
		t.Fatalf("open = %d, released = %v, answered = %v", len(current.desks.requests), released,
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
			wantNote: tgcStoppedOutcome,
		},
		{
			name: "topic deleted",
			end: func(current *loop) {
				current.dropTopic(topicKey{chatID: deskChat, threadID: deskThread})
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
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
					Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
				Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskHandOver: nil,
				DeskAnswer: func(id string, allow bool, reason string) error {
					answered = append(answered, id+":"+strconv.FormatBool(allow)+":"+reason)

					return nil
				},
				DeskRelease: func(id string) error {
					released = append(released, id)

					return nil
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

			current.handleDeskEvent(t.Context(), attached.Event{
				Busy: false, PlaceholderName: "", RequestID: "",
				Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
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
				Busy: false, PlaceholderName: "", RequestID: "",
				Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: "",
				Step: attached.Step{Tool: toolBash, Detail: stepMake},
			})

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.Contains(call.text(), workingAgain)
			})

			current.handleDeskEvent(t.Context(), attached.Event{
				Busy: false, PlaceholderName: "", RequestID: requestFirst,
				Kind: attached.EventRequest, Key: deskKey, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: requestText,
				Step: attached.Step{Tool: toolBash, Detail: requestText},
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
			}

			if len(answered) != 0 || !slices.Equal(released, []string{requestFirst}) ||
				len(current.desks.requests) != 0 {
				t.Fatalf("answered = %v, released = %v, open = %d", answered, released,
					len(current.desks.requests))
			}
		})
	}
}
