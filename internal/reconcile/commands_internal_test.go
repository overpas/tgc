package reconcile

import (
	"context"
	"io"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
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
	listedSessionID = "listed-session"
	tapID           = "menu-tap"
	deployWord      = "deploy"
	deployProd      = "/deploy prod"
	deployText      = "/deploy"
	freshID         = "fresh"
)

type listingSession struct {
	*fakeSession

	listed []owned.Command
}

func (s *listingSession) Commands() []owned.Command {
	return s.listed
}

type fakeDeskCommands struct {
	mutex  sync.Mutex
	listed []owned.Command
	lines  []string
	dones  []func(attached.CommandResult)
	answer error
}

func (f *fakeDeskCommands) Commands(context.Context, string) ([]owned.Command, error) {
	return f.listed, f.answer
}

func (f *fakeDeskCommands) RunCommand(
	_ context.Context, key, line string, done func(attached.CommandResult),
) (bool, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.lines = append(f.lines, key+": "+line)
	f.dones = append(f.dones, done)

	return line == "clear", f.answer
}

func TestCommandListShowsGroupsPagesSearchAndCardsAndRunsACommandOnce(t *testing.T) {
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
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskHandOver: nil, DeskCommands: nil,
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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

	commands := make([]owned.Command, 0, 12)

	commands = append(commands, []owned.Command{
		{Name: commandList, Description: "Lists items", Origin: owned.OriginOwner},
		{Name: commandModel, Description: "Of Claude", Origin: owned.OriginAgent},
		{Name: "compact", Description: "Compacts", Origin: owned.OriginAgent},
	}...)
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
		commands = append(commands, owned.Command{
			Name: "acme:" + name, Description: "Plugin " + name, Origin: owned.OriginPlugin,
		})
	}

	session := &listingSession{
		fakeSession: &fakeSession{
			mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
			status: nil,
		},
		listed: commands,
	}

	t.Cleanup(session.Stop)

	topic := topicKey{chatID: deskChat, threadID: deskThread}
	current.adopt(topic, session, true)

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: commandsText, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})

	first := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "Skills\n"+searchHint)
	})
	menu := current.commandListings[0]
	tap := func(action string) {
		current.handleCallback(t.Context(), bot.Callback{
			ID: tapID, ChatID: deskChat, ThreadID: deskThread, MessageID: 101,
			Data: commandsPrefix + menu.key + ":" + action,
		})
	}

	buttons := first.buttons()
	for _, label := range []string{"✓ Skills 1", "Plugins 9", "Claude 1", "tgc 10", "//list"} {
		if _, shown := buttons[label]; !shown {
			t.Fatalf("buttons = %v, want %q", buttons, label)
		}
	}

	tap("g1")
	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "Plugins, page 1 of 2") &&
			call.buttons()[nextPageButton] != "" && call.buttons()["/acme:h"] != "" &&
			call.buttons()["/acme:i"] == ""
	})

	tap("p1")
	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "Plugins, page 2 of 2") &&
			call.buttons()["/acme:i"] != "" && call.buttons()[backButton] != ""
	})

	tap("t0")
	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return call.text() == "<code>/acme:i</code>\n\nPlugin i" && call.buttons()[runButton] != ""
	})

	if len(session.texts()) != 0 {
		t.Fatalf("sent = %q, want nothing before Run", session.texts())
	}

	tap("r")
	tap("r")
	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return call.text() == "/acme:i" && len(call.buttons()) == 0
	})
	fake.waitFor(t, "answerCallbackQuery", func(call telegramCall) bool {
		return call.text() == choiceClosedText
	})

	if got := session.texts(); !slices.Equal(got, []string{"/acme:i"}) {
		t.Fatalf("sent = %q, want the command once", got)
	}

	for _, query := range []string{"/commands COMPACT", "/commands nothing-here"} {
		current.handleMessage(t.Context(), bot.Message{
			ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: query, Caption: "",
			AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
		})
	}

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == "1 command matches \"COMPACT\"." &&
			call.buttons()["Claude · /compact"] != ""
	})
	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+"No command matches \"nothing-here\"."+noticeClose
	})

	menu = current.commandListings[1]
	session.listed = nil
	session.listed = commands[:2]

	tap("t0")
	fake.waitFor(t, "answerCallbackQuery", func(call telegramCall) bool {
		return call.text() == commandGoneText
	})

	current.closeSession(current.live[topic], sessionEndedReason, nil)
	tap("t0")
	fake.waitFor(t, "answerCallbackQuery", func(call telegramCall) bool {
		return call.text() == pickerGoneText
	})
}

func TestCommandAtTheDeskShowsItsOutcomeAndTheAccountPostsNothing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		key         string
		text        string
		wantLine    string
		promptFirst bool
		prompt      string
		result      attached.CommandResult
		want        string
	}{
		{
			name: "result before the prompt", key: deskKey, text: deployProd, wantLine: "deploy prod",
			promptFirst: false, prompt: deployProd,
			result: attached.CommandResult{
				Entered: true, Refusal: "", Text: "", SessionID: "s1", Fresh: false,
			},
			want: "",
		},
		{
			name: "prompt before the result", key: deskKey, text: "//list all", wantLine: "list all",
			promptFirst: true, prompt: "/list all",
			result: attached.CommandResult{
				Entered: true, Refusal: "", Text: "", SessionID: "s1", Fresh: false,
			},
			want: "",
		},
		{
			name: "a prompt with another text", key: deskKey, text: "/deploy  prod",
			wantLine: "deploy  prod", promptFirst: true, prompt: deployProd,
			result: attached.CommandResult{
				Entered: true, Refusal: "", Text: "", SessionID: "s1", Fresh: false,
			},
			want: "",
		},
		{
			name: "text", key: deskKey, text: "/reload-skills", wantLine: "reload-skills",
			promptFirst: false, prompt: "",
			result: attached.CommandResult{
				Entered: true, Refusal: "", Text: "Reloaded.", SessionID: "s1", Fresh: false,
			},
			want: "Reloaded.",
		},
		{
			name: "no output", key: deskKey, text: "/compact", wantLine: "compact",
			promptFirst: false, prompt: "",
			result: attached.CommandResult{
				Entered: true, Refusal: "", Text: "", SessionID: "s1", Fresh: false,
			},
			want: noticeOpen + "/compact is done." + noticeClose,
		},
		{
			name: "unknown", key: deskKey, text: "/nothing", wantLine: "nothing",
			promptFirst: false, prompt: "",
			result: attached.CommandResult{
				Entered: false, Refusal: "This session has no command /nothing.",
				Text: "", SessionID: "s1", Fresh: false,
			},
			want: noticeOpen + "This session has no command /nothing." + noticeClose,
		},
		{
			name: "failed", key: deskKey, text: deployText, wantLine: deployWord,
			promptFirst: false, prompt: "",
			result: attached.CommandResult{
				Entered: false, Refusal: "", Text: "", SessionID: "s1", Fresh: false,
			},
			want: noticeOpen + deskNotReachedText + noticeClose,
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
				DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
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
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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

			say(11, test.text)

			promptEvent := attached.Event{
				Questions: nil, Dialog: nil,
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Kind:          attached.EventPrompt, Key: test.key, SessionID: "s1", Folder: deskFolder,
				Name: deskName, ProcessID: 4242, Text: test.prompt,
				Step: attached.Step{Tool: "", Detail: ""}, Busy: false, PlaceholderName: "",
				RequestID: "", WorkFolder: "", InputKey: "",
				Notice: attached.Notice{Line: "", Detail: ""},
			}

			if test.promptFirst {
				current.handleDeskEvent(t.Context(), promptEvent)
			}

			desk.dones[0](test.result)
			(<-current.calls)()

			if !test.promptFirst && test.prompt != "" {
				current.handleDeskEvent(t.Context(), promptEvent)
			}

			for len(current.desks.sessions[test.key].handed) > 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the command stayed in the queue")
				}
			}

			if test.want != "" {
				fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
					return call.text() == test.want
				})
			}

			if !slices.Equal(desk.lines, []string{test.key + ": " + test.wantLine}) ||
				len(port.taken()) != 0 || len(account.posted()) != 0 {
				t.Fatalf("lines = %q, prompts = %v, posts = %v", desk.lines, port.taken(), account.posted())
			}
		})
	}
}

func TestClearAtTheDeskKeepsTheTopicAndTheNextMessageGoesToTheFreshConversation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		key     string
		end     bool
		early   bool
		late    bool
		wantKey string
	}{
		{name: "a terminal", key: "s1", end: false, early: false, late: false, wantKey: "s2"},
		{name: "the end comes first", key: "s1", end: true, early: false, late: false, wantKey: "s2"},
		{name: "the end comes last", key: "s1", end: false, early: false, late: true, wantKey: "s2"},
		{
			name: "a prompt of the new id comes first", key: "s1", end: true, early: true,
			late: false, wantKey: "s2",
		},
		{name: "the desktop app", key: deskKey, end: false, early: false, late: false, wantKey: deskKey},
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
				DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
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
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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

			say(11, "/clear")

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
				event.Text = "typed at the desk"
				current.handleDeskEvent(t.Context(), event)
			}

			desk.dones[0](attached.CommandResult{
				Entered: true, Refusal: "", Text: "", SessionID: "s2", Fresh: true,
			})
			(<-current.calls)()

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == noticeOpen+clearedText+noticeClose
			})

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
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskHandOver: nil, DeskCommands: nil,
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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

	record := current.record(freshID)
	if record == nil || record.Prompted || record.StartID != listedSessionID || record.OwnerNamed {
		t.Fatalf("record = %+v, want the new id and the first id", record)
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
	if len(calls) != 1 || calls[0].sessionID != freshID || calls[0].prompted ||
		!slices.Equal(continuer.session.texts(), []string{deployText}) ||
		len(fake.all(editTopicMethod)) != 0 {
		t.Fatalf("calls = %+v, texts = %q", calls, continuer.session.texts())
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
		DeskAnswer: nil, DeskApprove: nil, DeskRevise: nil,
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
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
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
