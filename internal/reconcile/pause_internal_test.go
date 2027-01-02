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
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

var errNoRights = errors.New("not enough rights")

func TestPauseKeepsTheRecordOpenWhileItsNoteIsNotSent(t *testing.T) {
	t.Parallel()

	var saved store.State

	options := Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: nil, Account: nil, SaveState: func(state store.State) error {
			saved = state

			return nil
		},
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: 0, BotUserName: "", CommunityChannelID: 0,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: "n",
				Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 7,
				ProgressMessageID: 0, Prompted: false, Desk: false,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 0, KeepDays: 14, KeepForever: true,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: nil,
		DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	}
	current := newLoop(options)
	current.sends = bot.NewSendQueue(nil, func(error) {}, func(int64, int64) {}, func(int64) {})

	live := &liveSession{
		key: topicKey{chatID: 1, threadID: 2}, id: "a", changed: time.Time{},
		session: nil, prompted: false, busy: false, closing: false, queue: nil, turn: nil, turns: 0,
		dropped: 0, cleared: false, openAtTurnEnd: nil,
	}
	current.live[live.key] = live

	current.pauseSession(live)
	current.confirmPauses()

	if got := saved.Sessions; len(got) != 0 {
		t.Fatalf("saved sessions = %+v, want no save before the note is sent", got)
	}

	if status := current.record("a").Status; status != store.StatusOpen {
		t.Fatalf("status = %v, want open so that the next start posts the note", status)
	}
}

func TestFinishProbeReportsAPostedProbeOnceAndStopsProbing(t *testing.T) {
	t.Parallel()

	var out strings.Builder

	options := Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: nil, Account: nil, SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: 0, BotUserName: "", CommunityChannelID: 0,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: "n",
				Status: store.StatusPaused, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
				ProgressMessageID: 0, Prompted: false, Desk: false,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 0, KeepDays: 14, KeepForever: true,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: &out,
		DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	}
	current := newLoop(options)
	current.sends = bot.NewSendQueue(nil, func(error) {}, func(int64, int64) {}, func(int64) {})

	current.finishProbe("a", 1, bot.ErrProbePosted)
	current.finishProbe("a", 1, bot.ErrProbePosted)
	current.probeTopic(current.state.Sessions[0])

	if lines := strings.Count(out.String(), "\n"); lines != 1 || current.pauses.probing["a"] {
		t.Fatalf("report %q and probing %v, want one report line and no new probe",
			out.String(), current.pauses.probing)
	}
}

func TestFinishProbeChangesNoRecordOnAnotherError(t *testing.T) {
	t.Parallel()

	saves := 0

	options := Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: nil, Account: nil, SaveState: func(store.State) error {
			saves++

			return nil
		},
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: 0, BotUserName: "", CommunityChannelID: 0,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: "n",
				Status: store.StatusPaused, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
				ProgressMessageID: 0, Prompted: false, Desk: false,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 0, KeepDays: 14, KeepForever: true,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: nil,
		DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	}
	current := newLoop(options)

	current.finishProbe("a", 1, errNoRights)

	if got := len(current.state.Sessions); got != 1 || saves != 0 {
		t.Fatalf("sessions %d and saves %d, want the record kept and no save", got, saves)
	}
}

func TestFinishProbeForgetsTheSessionOfAGoneTopic(t *testing.T) {
	t.Parallel()

	options := Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: nil, Account: nil, SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: 0, BotUserName: "", CommunityChannelID: 0,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: "n",
				Status: store.StatusPaused, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 0,
				ProgressMessageID: 0, Prompted: false, Desk: false,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 0, KeepDays: 14, KeepForever: true,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "", Out: nil,
		DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	}
	current := newLoop(options)

	current.finishProbe("a", 1, bot.ErrTopicGone)

	if got := len(current.state.Sessions); got != 0 {
		t.Fatalf("sessions = %d, want the session forgotten", got)
	}
}

func TestInAPausedTopicTheCommandListStartsNothingAndADoubleSlashNameRuns(t *testing.T) {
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
				TopicName: deskName, Status: store.StatusPaused, StartedAt: time.Now(),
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

	continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, err: nil, session: nil}
	current.startContinued = continuer.start

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: commandsText, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+commandsNeedRunning+noticeClose
	})

	if len(continuer.started()) != 0 || len(current.live) != 0 {
		t.Fatalf("calls = %+v, want no session", continuer.started())
	}

	session := &fakeSession{
		mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
		status: nil,
	}
	continuer.session = session

	t.Cleanup(session.Stop)

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: escapedList, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})

	if got := session.texts(); !slices.Equal(got, []string{listCommand}) {
		t.Fatalf("sent = %q, want the command of the session", got)
	}
}

func TestATopicCommandInAPausedTopicStartsNothing(t *testing.T) {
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
			MainLinked: false, Projects: map[string]store.Project{deskFolder: {
				Group: store.Group{ChannelID: 701, AccessHash: 0, BotAdded: true}, Linked: true,
			}}, Sessions: []store.Session{{
				ID: listedSessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: deskName, Status: store.StatusPaused, StartedAt: time.Now(),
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
			mutex: sync.Mutex{}, id: listedSessionID, pid: 0, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil,
			status: nil,
		},
	}
	current.startContinued = continuer.start

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "/" + commandMode, Caption: "",
		AlbumID: "", Attachments: nil, TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+pausedCommandText+noticeClose
	})

	if calls := continuer.started(); len(calls) != 0 {
		t.Fatalf("calls = %+v, want no start", calls)
	}
}
