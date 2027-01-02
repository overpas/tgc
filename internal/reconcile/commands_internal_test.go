package reconcile

import (
	"context"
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

const (
	listedSessionID = "listed-session"
	clearName       = "clear"
	tapID           = "menu-tap"
	deployWord      = "deploy"
	deployProd      = "/deploy prod"
	deployText      = "/deploy"
	freshID         = "fresh"
	compactName     = "compact"
	escapedList     = "//list"
	lastPluginLine  = "/acme:i"
	compactsText    = "Compacts"
	shipsText       = "Ships"
	listsText       = "Lists"
	stopsText       = "Stops"
	shipName        = "acme:ship"
	htmlMode        = "HTML"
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

	return line == clearName, f.answer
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
		{Name: compactName, Description: compactsText, Origin: owned.OriginAgent},
	}...)
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
		commands = append(commands, owned.Command{
			Name: "acme:" + name, Description: "Plugin " + name, Origin: owned.OriginPlugin,
		})
	}

	commands[len(commands)-1].Description = strings.Repeat("x", 600)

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
	for _, label := range []string{"✓ Skills 1", "Plugins 9", "Claude 1", "tgc 10", escapedList} {
		if _, shown := buttons[label]; !shown {
			t.Fatalf("buttons = %v, want %q", buttons, label)
		}
	}

	tap("g1")
	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "Plugins, page 1 of 2") &&
			call.buttons()[nextPageButton] != "" && call.buttons()["/acme:h"] != "" &&
			call.buttons()[lastPluginLine] == ""
	})

	tap("p1")
	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "Plugins, page 2 of 2") &&
			call.buttons()[lastPluginLine] != "" && call.buttons()[backButton] != "" &&
			call.params["parse_mode"] == nil
	})

	tap("t0")
	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return call.text() == "<code>/acme:i</code>\n\n"+strings.Repeat("x", 500) &&
			call.params["parse_mode"] == htmlMode && call.buttons()[runButton] != ""
	})

	if len(session.texts()) != 0 {
		t.Fatalf("sent = %q, want nothing before Run", session.texts())
	}

	tap("r")
	tap("r")
	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return call.text() == lastPluginLine && len(call.buttons()) == 0
	})
	fake.waitFor(t, "answerCallbackQuery", func(call telegramCall) bool {
		return call.text() == choiceClosedText
	})

	if got := session.texts(); !slices.Equal(got, []string{lastPluginLine}) {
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
}

func TestAnOldCommandListShowsAndRunsOnlyWhatTheSessionStillHas(t *testing.T) {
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

	commands := make([]owned.Command, 0, 12)

	commands = append(commands, []owned.Command{
		{Name: commandList, Description: "Lists items", Origin: owned.OriginOwner},
		{Name: commandModel, Description: "Of Claude", Origin: owned.OriginAgent},
		{Name: compactName, Description: compactsText, Origin: owned.OriginAgent},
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

	for _, query := range []string{commandsText, "/commands COMPACT"} {
		current.handleMessage(t.Context(), bot.Message{
			ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: query, Caption: "",
			AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
		})
	}

	menu := current.commandListings[0]
	tap := func(action string) {
		current.handleCallback(t.Context(), bot.Callback{
			ID: tapID, ChatID: deskChat, ThreadID: deskThread, MessageID: 101,
			Data: commandsPrefix + menu.key + ":" + action,
		})
	}

	tap("g1")

	session.listed = commands[:4]

	tap("p1")
	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "Plugins\n") && call.buttons()["/acme:a"] != "" &&
			call.buttons()[backButton] == ""
	})

	menu = current.commandListings[1]
	session.listed = commands[:2]

	tap("t0")
	fake.waitFor(t, "answerCallbackQuery", func(call telegramCall) bool {
		return call.text() == commandGoneText
	})

	session.listed = commands

	tap("t0")

	session.listed = commands[:2]

	tap("r")

	answers := fake.all("answerCallbackQuery")
	if last := answers[len(answers)-1].text(); last != commandGoneText ||
		len(session.texts()) != 0 {
		t.Fatalf("answer = %q, sent = %q, want the open card to run nothing", last, session.texts())
	}

	current.closeSession(current.live[topic], sessionEndedReason, nil)
	tap("t0")
	fake.waitFor(t, "answerCallbackQuery", func(call telegramCall) bool {
		return call.text() == pickerGoneText
	})
}

func TestTheOldestCommandListIsGoneAfterTooManyLists(t *testing.T) {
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
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskHandOver: nil, DeskCommands: nil,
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

	session := &listingSession{
		fakeSession: &fakeSession{
			mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
			status: nil,
		},
		listed: []owned.Command{{Name: deployWord, Description: shipText, Origin: owned.OriginOwner}},
	}

	t.Cleanup(session.Stop)

	current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	keys := make([]string, 0, commandListingsKept+1)

	for id := range commandListingsKept + 1 {
		current.handleMessage(t.Context(), bot.Message{
			ID: int64(11 + id), ChatID: deskChat, ThreadID: deskThread, Text: commandsText, Caption: "",
			AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
		})

		keys = append(keys, current.commandListings[len(current.commandListings)-1].key)
	}

	for _, key := range keys[:2] {
		current.handleCallback(t.Context(), bot.Callback{
			ID: tapID, ChatID: deskChat, ThreadID: deskThread, MessageID: 101,
			Data: commandsPrefix + key + ":g0",
		})
	}

	answers := fake.all("answerCallbackQuery")
	if len(answers) != 2 || answers[0].text() != pickerGoneText || answers[1].text() != "" {
		t.Fatalf("answers = %+v, want only the oldest list gone", answers)
	}
}

func TestTheCommandListOpensOnTheFirstGroupWithCommandsInTheOrderOfTheGroups(t *testing.T) {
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
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskHandOver: nil, DeskCommands: nil,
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

	session := &listingSession{
		fakeSession: &fakeSession{
			mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
			status: nil,
		},
		listed: []owned.Command{
			{Name: compactName, Description: compactsText, Origin: owned.OriginAgent},
			{Name: shipName, Description: shipsText, Origin: owned.OriginPlugin},
		},
	}

	t.Cleanup(session.Stop)

	current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: commandsText, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "Plugins\n") && call.buttons()["/acme:ship"] != "" &&
			call.buttons()["tgc 10"] != ""
	})
}

func TestRunOnATgcCommandOfTheListRunsItInTgc(t *testing.T) {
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
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskHandOver: nil, DeskCommands: nil,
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

	session := &listingSession{
		fakeSession: &fakeSession{
			mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
			status: nil,
		},
		listed: []owned.Command{
			{Name: compactName, Description: compactsText, Origin: owned.OriginAgent},
			{Name: shipName, Description: shipsText, Origin: owned.OriginPlugin},
		},
	}

	t.Cleanup(session.Stop)

	current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: commandsText, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})

	first := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "Plugins\n") && call.buttons()["/acme:ship"] != ""
	})
	tap := func(data string) {
		current.handleCallback(t.Context(), bot.Callback{
			ID: tapID, ChatID: deskChat, ThreadID: deskThread, MessageID: 101, Data: data,
		})
	}

	tap(first.buttons()["tgc 10"])

	own := fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return call.buttons()[stopCommandText] != ""
	})

	tap(own.buttons()[stopCommandText])

	card := fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return call.buttons()[runButton] != ""
	})

	tap(card.buttons()[runButton])
	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+nothingRunsText+noticeClose
	})

	if got := session.texts(); len(got) != 0 {
		t.Fatalf("sent = %q, want the tgc command to run in tgc", got)
	}
}

func TestTheSearchFindsAWordOfTheDescription(t *testing.T) {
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
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskHandOver: nil, DeskCommands: nil,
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

	session := &listingSession{
		fakeSession: &fakeSession{
			mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
			status: nil,
		},
		listed: []owned.Command{
			{Name: compactName, Description: compactsText, Origin: owned.OriginAgent},
			{Name: shipName, Description: shipsText, Origin: owned.OriginPlugin},
		},
	}

	t.Cleanup(session.Stop)

	current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: "/commands SHIPS", Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})
	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == "1 command matches \"SHIPS\"." &&
			call.buttons()["Plugin · /acme:ship"] != ""
	})
}

func TestARunFromTheListWaitsBehindAnEarlierMessageThatWaitsForAFile(t *testing.T) {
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
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskHandOver: nil, DeskCommands: nil,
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

	session := &listingSession{
		fakeSession: &fakeSession{
			mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
			status: nil,
		},
		listed: []owned.Command{{Name: deployWord, Description: shipText, Origin: owned.OriginOwner}},
	}

	t.Cleanup(session.Stop)

	live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)
	say := func(message bot.Message) {
		message.ChatID, message.ThreadID = deskChat, deskThread
		current.handleMessage(t.Context(), message)
	}

	say(bot.Message{
		ID: 11, ChatID: 0, ThreadID: 0, Text: commandsText, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})

	first := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.buttons()[deployText] != ""
	})
	menu := current.commandListings[0]

	say(bot.Message{
		ID: 12, ChatID: 0, ThreadID: 0, Text: "", Caption: "", AlbumID: "album",
		Attachments: []bot.Attachment{{
			Kind: bot.AttachmentDocument, FileID: "file", Name: "big.bin", Size: downloadLimit + 1,
			MIME: "",
		}},
		TopicMessage: false, TopicName: "",
	})
	say(bot.Message{
		ID: 13, ChatID: 0, ThreadID: 0, Text: nextWords, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})

	for _, data := range []string{first.buttons()[deployText], commandsPrefix + menu.key + ":r"} {
		current.handleCallback(t.Context(), bot.Callback{
			ID: tapID, ChatID: deskChat, ThreadID: deskThread, MessageID: 101, Data: data,
		})
	}

	if got := session.texts(); len(got) != 0 {
		t.Fatalf("sent = %q, want nothing before the file is done", got)
	}

	select {
	case call := <-current.calls:
		call()
	case <-time.After(waitForFinish):
		t.Fatal("the file was never done")
	}

	current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: owned.Event{
		Kind: owned.EventResult, Text: "", Failed: false, Stopped: false,
		Request: owned.Request{ID: "", Tool: "", Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil, Arguments: nil,
	}})

	if got := session.texts(); !slices.Equal(got, []string{nextWords, deployText}) {
		t.Fatalf("sent = %q, want the order of the owner", got)
	}
}

func TestAListThatCannotBeReadIsSaidAndATypedCommandStillReachesTheSession(t *testing.T) {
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
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil, FileRequests: nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
		DeskHandOver: nil, DeskCommands: nil,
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

	session := &listingSession{
		fakeSession: &fakeSession{
			mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
			status: nil,
		},
		listed: nil,
	}

	t.Cleanup(session.Stop)

	current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	for id, text := range []string{commandsText, "/" + deployWord} {
		current.handleMessage(t.Context(), bot.Message{
			ID: int64(11 + id), ChatID: deskChat, ThreadID: deskThread, Text: text, Caption: "",
			AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
		})
	}

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+commandsUnreadableText+noticeClose
	})

	if got := session.texts(); !slices.Equal(got, []string{"/" + deployWord}) {
		t.Fatalf("sent = %q, want the typed command", got)
	}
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
				Entered: true, Refusal: "", Text: "", SessionID: "s1", Key: "", Fresh: false,
			},
			want: "",
		},
		{
			name: "prompt before the result", key: deskKey, text: "//list all", wantLine: "list all",
			promptFirst: true, prompt: "/list all",
			result: attached.CommandResult{
				Entered: true, Refusal: "", Text: "", SessionID: "s1", Key: "", Fresh: false,
			},
			want: "",
		},
		{
			name: "a prompt with another text", key: deskKey, text: "/deploy  prod",
			wantLine: "deploy  prod", promptFirst: true, prompt: deployProd,
			result: attached.CommandResult{
				Entered: true, Refusal: "", Text: "", SessionID: "s1", Key: "", Fresh: false,
			},
			want: "",
		},
		{
			name: "text", key: deskKey, text: "/reload-skills", wantLine: "reload-skills",
			promptFirst: false, prompt: "",
			result: attached.CommandResult{
				Entered: true, Refusal: "", Text: "Reloaded.", SessionID: "s1", Key: "", Fresh: false,
			},
			want: "Reloaded.",
		},
		{
			name: "no output", key: deskKey, text: "/compact", wantLine: compactName,
			promptFirst: false, prompt: "",
			result: attached.CommandResult{
				Entered: true, Refusal: "", Text: "", SessionID: "s1", Key: "", Fresh: false,
			},
			want: noticeOpen + "/compact is done." + noticeClose,
		},
		{
			name: "unknown", key: deskKey, text: "/nothing", wantLine: "nothing",
			promptFirst: false, prompt: "",
			result: attached.CommandResult{
				Entered: false, Refusal: "This session has no command /nothing.",
				Text: "", SessionID: "s1", Key: "", Fresh: false,
			},
			want: noticeOpen + "This session has no command /nothing." + noticeClose,
		},
		{
			name: "failed", key: deskKey, text: deployText, wantLine: deployWord,
			promptFirst: false, prompt: "",
			result: attached.CommandResult{
				Entered: false, Refusal: "", Text: "", SessionID: "s1", Key: "", Fresh: false,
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

func TestACommandRunFromTheListThatWaitsIsMarkedOnTheListMessage(t *testing.T) {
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
	say(12, commandsText)

	list := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.buttons()[deployText] != ""
	})
	current.handleCallback(t.Context(), bot.Callback{
		ID: tapID, ChatID: found.ChatID, ThreadID: found.ThreadID, MessageID: 101,
		Data: list.buttons()[deployText],
	})

	card := fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return call.buttons()[runButton] != ""
	})
	current.handleCallback(t.Context(), bot.Callback{
		ID: tapID, ChatID: found.ChatID, ThreadID: found.ThreadID, MessageID: 101,
		Data: card.buttons()[runButton],
	})

	fake.waitFor(t, "setMessageReaction", func(call telegramCall) bool {
		return call.params["message_id"] == float64(101) && fmt.Sprint(call.params["reaction"]) != "[]"
	})
}

func TestACommandThatClaudeWorksOnGetsNoDoneNote(t *testing.T) {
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
		Kind:          attached.EventPrompt, Key: "s1", SessionID: "s1", Folder: folder,
		Name: deskName, ProcessID: 4242, Text: deployText,
		Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.finishQuietCommand(current.desks.sessions["s1"], 12, deployText)
	current.sendNotice(topicKey{chatID: found.ChatID, threadID: found.ThreadID}, shipText)
	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+shipText+noticeClose
	})

	if slices.ContainsFunc(fake.all(methodSendMessage), func(call telegramCall) bool {
		return strings.Contains(call.text(), commandDoneText)
	}) {
		t.Fatal("a note says done for a command that Claude works on")
	}
}

func TestTheDeskListHasOnlyTheTgcCommandsThatWorkThereAndIsGoneWithItsSession(t *testing.T) {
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

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventEnd, Key: "s1", SessionID: "s1", Folder: folder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleCallback(t.Context(), bot.Callback{
		ID: tapID, ChatID: found.ChatID, ThreadID: found.ThreadID, MessageID: 101,
		Data: first.buttons()["tgc 4"],
	})

	fake.waitFor(t, "answerCallbackQuery", func(call telegramCall) bool {
		return call.text() == pickerGoneText
	})
}

func TestTheDeskListShowsTheRefusalOfTheDriver(t *testing.T) {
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

	const reloadText = "At the desk, type /reload-plugins."

	desk.answer = attached.RefusalError{Text: reloadText}

	say(11, commandsText)
	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+reloadText+noticeClose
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
			{Name: commandList, Description: listsText, Origin: owned.OriginOwner},
			{Name: commandStop, Description: stopsText, Origin: owned.OriginOwner},
		}, lines: nil, dones: nil, answer: nil,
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
			{Name: commandList, Description: listsText, Origin: owned.OriginOwner},
			{Name: commandStop, Description: stopsText, Origin: owned.OriginOwner},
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

func TestADoubleSlashNameDoesNotAnswerAnOpenQuestion(t *testing.T) {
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
			{Name: commandList, Description: listsText, Origin: owned.OriginOwner},
			{Name: commandStop, Description: stopsText, Origin: owned.OriginOwner},
		},
	}

	t.Cleanup(session.Stop)

	current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	current.handleSessionEvent(t.Context(), sessionEvent{
		live: current.live[topicKey{chatID: deskChat, threadID: deskThread}],
		event: owned.Event{
			Kind: owned.EventQuestion, Text: "", Failed: false, Stopped: false,
			Request: owned.Request{ID: "asked", Tool: "", Summary: ""},
			Step:    owned.Step{Tool: "", Detail: ""}, Arguments: nil,
			Questions: []owned.Question{{
				Header: "Pick", Text: "Which one?", Multi: false,
				Options: []owned.Option{{Label: "This", Description: ""}},
			}},
		},
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: escapedList, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})

	if got := session.texts(); !slices.Equal(got, []string{"/" + commandList}) ||
		len(current.questions) != 1 {
		t.Fatalf("sent = %q, questions = %d, want the command and an open question",
			got, len(current.questions))
	}
}

func TestAClearAsTheFirstMessageDoesNotNameTheTopic(t *testing.T) {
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
				TopicName: newSessionTitle, Status: store.StatusOpen, StartedAt: time.Now(),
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

	session := &listingSession{
		fakeSession: &fakeSession{
			mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
			status: nil,
		},
		listed: []owned.Command{{Name: clearName, Description: "", Origin: owned.OriginAgent}},
	}

	t.Cleanup(session.Stop)

	live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, false)

	current.prompt(live, 11, plainPrompt("/"+clearName))

	if len(current.renamedByTgc) != 0 || !slices.Equal(session.texts(), []string{"/" + clearName}) {
		t.Fatalf("renamed = %v, sent = %q", current.renamedByTgc, session.texts())
	}
}
