package reconcile

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

func TestGroupForContinuesFromStepsThatAreDone(t *testing.T) {
	t.Parallel()

	var saved store.State

	save := func(state store.State) error {
		saved = state

		return nil
	}

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 1, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	state := store.State{
		ArchivesSince: time.Time{},
		Version:       0, OwnerID: 0, BotUserName: botUserName, CommunityChannelID: 7,
		CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
		MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
	}
	options := Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: nil, Account: account, SaveState: save, State: state,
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

	_, firstErr := current.groupFor(t.Context(), "/work/alpha")

	snapshot := saved.Projects["/work/alpha"]

	chatID, secondErr := current.groupFor(t.Context(), "/work/alpha")

	if firstErr == nil || secondErr != nil {
		t.Fatalf("groupFor() = %v, then %v, want a failure, then success", firstErr, secondErr)
	}

	if snapshot.Group.ChannelID == 0 || snapshot.Group.BotAdded {
		t.Fatalf("state after the failure = %+v, want the group saved with no bot yet", saved)
	}

	if account.created != 1 || account.added != 1 || account.linked != 1 ||
		chatID != provision.BotChatID(701) || account.lastTitle != "alpha" {
		t.Fatalf("calls = %+v, chat %d, want one group, one bot add and one link", account, chatID)
	}
}

func TestGroupForTheRootFolderMakesAGroupWithATitle(t *testing.T) {
	t.Parallel()

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: nil, Account: account, SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: 0, BotUserName: botUserName, CommunityChannelID: 7,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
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
	})

	_, err := current.groupFor(t.Context(), "/")

	if err != nil || account.created != 1 || account.lastTitle == "" {
		t.Fatalf("groupFor() = %v with %d groups titled %q, want one group with a title",
			err, account.created, account.lastTitle)
	}
}

func TestRenameOfASessionTopicWaitsOutALimitAndStillRenames(t *testing.T) {
	t.Parallel()

	var refused atomic.Bool

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(refusingTelegram{
		fakeTelegram: fake, code: http.StatusTooManyRequests, description: "Too Many Requests",
		refuses: func(method string, _ map[string]any) bool {
			return method == editTopicMethod && refused.CompareAndSwap(false, true)
		},
	})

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
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: "New session",
				Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 7,
				ProgressMessageID: 0, Prompted: false, Desk: false,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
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
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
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

	live := &liveSession{
		key: topicKey{chatID: 1, threadID: 2}, id: "a", changed: time.Time{},
		session: nil, prompted: false, busy: false, closing: false, queue: nil, turn: nil, turns: 0,
		dropped: 0, cleared: false, openAtTurnEnd: nil,
	}

	current.applyFirstWords(live, "Fix the build")

	fake.waitFor(t, editTopicMethod, func(call telegramCall) bool {
		return call.name() == "Fix the build"
	})

	if !refused.Load() {
		t.Fatal("the first rename request was not refused with a limit")
	}
}

func TestRefusedRenameOfASessionTopicKeepsTheOldNameInTheRecord(t *testing.T) {
	t.Parallel()

	var refused atomic.Bool

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(refusingTelegram{
		fakeTelegram: fake, code: http.StatusBadRequest, description: "Bad Request: TOPIC_CLOSED",
		refuses: func(method string, _ map[string]any) bool {
			if method != editTopicMethod {
				return false
			}

			refused.Store(true)

			return true
		},
	})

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
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: newSessionTitle,
				Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 7,
				ProgressMessageID: 0, Prompted: false, Desk: false,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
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
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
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

	live := &liveSession{
		key: topicKey{chatID: 1, threadID: 2}, id: "a", changed: time.Time{},
		session: nil, prompted: false, busy: false, closing: false, queue: nil, turn: nil, turns: 0,
		dropped: 0, cleared: false, openAtTurnEnd: nil,
	}

	current.applyFirstWords(live, "Fix the build")

	deadline := time.Now().Add(5 * time.Second)

	for !refused.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	if !refused.Load() {
		t.Fatal("the rename request did not reach Telegram")
	}

	select {
	case <-current.calls:
		t.Fatal("the loop was told that a refused rename succeeded")
	case <-time.After(300 * time.Millisecond):
	}

	found := current.record("a")
	if found == nil || found.TopicName != newSessionTitle {
		t.Fatalf("record = %+v, want the old name after a refused rename", found)
	}
}

func TestTurnWithAnEmptyResultSendsNoNoteOnlyAfterACompaction(t *testing.T) {
	t.Parallel()

	compaction := bot.Step(owned.CompactionStep())
	cases := []struct {
		name  string
		steps []bot.Step
		noted bool
	}{
		{name: "only a compaction", steps: []bot.Step{compaction}, noted: false},
		{name: "no step", steps: nil, noted: true},
		{
			name:  "a compaction and one more step",
			steps: []bot.Step{compaction, {Tool: "Read", Detail: "main.go"}},
			noted: true,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil),
				Account: &fakeAccount{
					mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
					posts: nil, failOnPost: 0,
				},
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false, OpensDesktopApp: false,
					ReadableTitles: false, VoiceAnswers: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests:  nil,
				OwnerMessages: nil, SettingsFiles: absentSettingsFiles{}, AssistantFolder: "",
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
				mutex: sync.Mutex{}, id: "tgc-empty-result", pid: 0, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}

			t.Cleanup(session.Stop)

			topic := topicKey{chatID: deskChat, threadID: deskThread}
			live := current.adopt(topic, session, true)
			live.turn = newTurn(1, nil)

			for _, step := range testCase.steps {
				live.turn.addStep(step.Tool, step.Detail)
			}

			current.finishTurn(runCtx, live, owned.Event{
				Kind: owned.EventResult, Request: owned.Request{ID: "", Tool: "", Summary: ""},
				Questions: nil, Step: owned.Step{Tool: "", Detail: ""}, Text: "", Failed: false,
				Stopped: false, Arguments: nil,
			})
			current.sendNotice(topic, "after the turn")

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == noticeOpen+"after the turn"+noticeClose
			})

			noted := slices.ContainsFunc(fake.all(methodSendMessage), func(call telegramCall) bool {
				return call.text() == noticeOpen+noTextNote+noticeClose
			})

			if noted != testCase.noted {
				t.Fatalf("noted = %v, want %v", noted, testCase.noted)
			}
		})
	}
}
