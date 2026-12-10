package reconcile

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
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
	methodReopen   = "reopenForumTopic"
	methodClose    = "closeForumTopic"
	methodDelete   = "deleteForumTopic"
	methodEdit     = "editMessageText"
	endedProject   = "/work/ended"
	endedTopicName = "Fix build"
	sentinelText   = "sentinel"
	goOnText       = "go on"
	hostKey        = "local_k"
	otherTopicName = "Other"
	testDetail     = "go test"
	ownName        = "Own"
)

func TestCommandsAndEmptyMessagesInAnEndedTopicAreAnswered(t *testing.T) {
	t.Parallel()

	ended := time.Now().AddDate(0, 0, -1)

	tests := []struct {
		name       string
		text       string
		desk       bool
		inProgress bool
		answers    []string
	}{
		{"no text", "", false, false, []string{onlyTextText}},
		{"stop", "/" + commandStop, false, false, []string{endedCommandText}},
		{"mode", "/" + commandMode, false, false, []string{endedCommandText}},
		{"model", "/" + commandModel, false, false, []string{endedCommandText}},
		{"effort", "/" + commandEffort, false, false, []string{endedCommandText}},
		{"close", "/" + commandClose, false, false, []string{endedCommandText}},
		{"desk session with no conversation id", goOnText, true, false, []string{noConversationText}},
		{"topic deletion in progress", goOnText, false, true, nil},
	}

	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			sessionID := "ended-answered-" + strconv.Itoa(index)

			current := newLoop(Options{
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
					Projects: map[string]store.Project{
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended,
						EndedAt: ended, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: test.desk, ConversationID: "",
					}},
				},
				Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false},
				Home:     t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				DeskRelease: nil,
			})

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.deletions.inProgress[sessionID] = test.inProgress

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: test.text,
			})
			current.send(topicKey{chatID: deskChat, threadID: deskThread}, sentinelText)

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == sentinelText
			})

			var answers []string

			for _, call := range fake.all(methodSendMessage) {
				if call.text() != sentinelText {
					answers = append(answers, call.text())
				}
			}

			found := current.record(sessionID)
			got := []any{
				answers, len(fake.all(methodReopen)), len(current.live), found.Status,
				found.EndedAt.Equal(ended),
			}

			if want := []any{test.answers, 0, 0, store.StatusEnded, true}; !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v: one answer and a session that stays ended", got, want)
			}
		})
	}
}

func TestStartThatItsSurroundingsRefuseLeavesTheEndedSessionEnded(t *testing.T) {
	t.Parallel()

	ended := time.Now().AddDate(0, 0, -1)

	tests := []struct {
		name      string
		subfolder string
		live      bool
		prefix    string
		suffix    string
	}{
		{
			"folder gone", "gone", false, "Cannot continue this session. The folder ",
			" no longer exists. The session stays ended.",
		},
		{"open at the desk", "", true, deskText, ""},
		{
			"claude cannot continue", "", false, "Cannot continue this session: ",
			" The session stays ended.",
		},
	}

	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			home := t.TempDir()
			sessionID := "ended-refused-" + strconv.Itoa(index)
			liveID := "unrelated"

			if test.live {
				liveID = sessionID
			}

			pid := strconv.Itoa(os.Getpid())

			record, err := json.Marshal(map[string]any{
				"sessionId": liveID, "pid": os.Getpid(), "cwd": home, "kind": "interactive",
			})
			if err == nil {
				err = os.MkdirAll(filepath.Join(home, ".claude", "sessions"), 0o750)
			}

			if err == nil {
				err = os.WriteFile(
					filepath.Join(home, ".claude", "sessions", pid+".json"), record, 0o600,
				)
			}

			if err != nil {
				t.Fatal(err)
			}

			current := newLoop(Options{
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
					Projects: map[string]store.Project{
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: sessionID, Folder: filepath.Join(t.TempDir(), test.subfolder),
						ChatID: deskChat, ThreadID: deskThread, TopicName: endedTopicName,
						Status: store.StatusEnded, StartedAt: ended, EndedAt: ended, ProcessID: 0,
						ProgressMessageID: 0, Prompted: true, Desk: false, ConversationID: "",
					}},
				},
				Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false},
				Home:     home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				DeskRelease: nil,
			})

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: goOnText,
			})

			answer := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.HasPrefix(call.text(), test.prefix) &&
					strings.HasSuffix(call.text(), test.suffix)
			})

			found := current.record(sessionID)
			got := []any{
				len(fake.all(methodSendMessage)), len(fake.all(methodReopen)), len(current.live),
				found.Status, found.EndedAt.Equal(ended),
			}

			if want := []any{1, 0, 0, store.StatusEnded, true}; !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v after the answer %q", got, want, answer.text())
			}
		})
	}
}

func TestMessageInTheTopicOfAnEndedSessionOfTgcStartsItAgain(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	ended := time.Now().AddDate(0, 0, -30)

	const (
		sessionID = "ended-again-tgc"
		text      = "write the report again"
	)

	logPath := os.Getenv(standinLogEnv)

	standin, err := os.OpenRoot(filepath.Dir(logPath))
	if err == nil {
		err = standin.WriteFile("served-"+sessionID, nil, 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	current := newLoop(Options{
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
			Projects: map[string]store.Project{
				endedProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended, EndedAt: ended,
				ProcessID: 0, ProgressMessageID: 0, Prompted: true, Desk: false, ConversationID: "",
			}},
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false},
		Home:     t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	dueBefore := dueForDeletion(*current.record(sessionID), time.Now(), current.options.Settings)
	topic := topicKey{chatID: deskChat, threadID: deskThread}

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: text,
	})

	live := current.live[topic]
	if live == nil {
		t.Fatalf("live = %+v, want the session started again in its topic", current.live)
	}

	t.Cleanup(live.session.Stop)

	answerDeadline := time.Now().Add(waitForFinish)
	answered := false

	for !answered && time.Now().Before(answerDeadline) {
		select {
		case item := <-current.inbox:
			current.handleSessionEvent(item)
		case <-time.After(10 * time.Millisecond):
		}

		for _, call := range fake.all(methodSendMessage) {
			answered = answered || strings.Contains(call.text(), "You said: "+text)
		}
	}

	current.deleteDue()
	current.send(topic, sentinelText)

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == sentinelText
	})

	data, _ := standin.ReadFile(filepath.Base(logPath))
	found := current.record(sessionID)

	got := []any{
		dueBefore, answered, strings.Contains(string(data), `"--resume","`+sessionID+`"`),
		len(fake.all(methodReopen)), len(fake.all(methodDelete)), len(fake.all(methodClose)),
		found.Status, found.EndedAt.IsZero(), found.Desk, found.ProcessID != 0, found.ID,
	}

	want := []any{true, true, true, 1, 0, 0, store.StatusOpen, true, false, true, sessionID}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: a resumed session of tgc that no timer deletes", got, want)
	}
}

func TestMessageInTheTopicOfAnEndedDeskSessionStartsItUnderTgc(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	ended := time.Now().AddDate(0, 0, -1)

	const (
		conversationID = "ended-again-conversation"
		text           = "continue from the phone"
	)

	logPath := os.Getenv(standinLogEnv)

	standin, err := os.OpenRoot(filepath.Dir(logPath))
	if err == nil {
		err = standin.WriteFile("served-"+conversationID, nil, 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	current := newLoop(Options{
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
			Projects: map[string]store.Project{
				endedProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: deskKey, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended, EndedAt: ended,
				ProcessID: 0, ProgressMessageID: 0, Prompted: false, Desk: true,
				ConversationID: conversationID,
			}},
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false},
		Home:     t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.desks.sessions[deskKey] = newDeskSession(*current.record(deskKey))
	current.desks.unlisted[deskKey] = true
	current.desks.retryAt[deskKey] = time.Now().Add(time.Hour)

	topic := topicKey{chatID: deskChat, threadID: deskThread}

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: text,
	})

	live := current.live[topic]
	if live == nil {
		t.Fatalf("live = %+v, want the desk session started under tgc", current.live)
	}

	t.Cleanup(live.session.Stop)

	answerDeadline := time.Now().Add(waitForFinish)
	answered := false

	for !answered && time.Now().Before(answerDeadline) {
		select {
		case item := <-current.inbox:
			current.handleSessionEvent(item)
		case <-time.After(10 * time.Millisecond):
		}

		for _, call := range fake.all(methodSendMessage) {
			answered = answered || strings.Contains(call.text(), "You said: "+text)
		}
	}

	var texts []string

	fake.mutex.Lock()

	for _, call := range fake.calls {
		if call.method == methodSendMessage || call.method == methodReopen {
			texts = append(texts, call.method+":"+call.text())
		}
	}

	fake.mutex.Unlock()

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: ownerChatID, ThreadID: 0, Text: listCommand,
	})

	listing := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == 0 && strings.Contains(call.text(), endedTopicName)
	})

	data, _ := standin.ReadFile(filepath.Base(logPath))
	found := current.record(conversationID)

	_, hasDesk := current.desks.sessions[deskKey]
	_, isUnlisted := current.desks.unlisted[deskKey]
	_, waits := current.desks.retryAt[deskKey]

	got := []any{
		answered, strings.Contains(string(data), `"--resume","`+conversationID+`"`),
		current.record(deskKey) == nil, found.Desk, found.ConversationID, found.Status,
		found.EndedAt.IsZero(), found.ProcessID != 0, hasDesk, isUnlisted, waits,
		strings.Contains(listing.text(), separator+deskMark+separator),
	}

	want := []any{
		true, true, true, false, "", store.StatusOpen, true, true, false, false, false, false,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: a session of tgc with the conversation id as its id", got, want)
	}

	wantCalls := []string{
		methodReopen + ":", methodSendMessage + ":" + runsInTgcText,
		methodSendMessage + ":You said: " + text,
	}
	if len(texts) < len(wantCalls) || !reflect.DeepEqual(texts[:len(wantCalls)], wantCalls) {
		t.Fatalf("calls = %q, want the reopen, the note, then the answer", texts)
	}
}

func TestDeskEventsKeepTheConversationIDOfTheirRecord(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	current := newLoop(Options{
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
			Projects: map[string]store.Project{}, Sessions: []store.Session{{
				ID: deskKey, Folder: deskFolder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: deskName, Status: store.StatusOpen, StartedAt: time.Time{},
				EndedAt: time.Time{}, ProcessID: 4242, ProgressMessageID: 0, Prompted: false,
				Desk: true, ConversationID: "",
			}},
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.desks.sessions[deskKey] = newDeskSession(*current.record(deskKey))

	got := make([]string, 0, 2)

	for _, conversation := range []string{"conversation-1", "conversation-2"} {
		current.handleDeskEvent(t.Context(), attached.Event{
			Busy: false, PlaceholderName: "", RequestID: "", InputKey: "",
			Kind: attached.EventStep, Key: deskKey, SessionID: conversation, Folder: deskFolder,
			Name: deskName, ProcessID: 4242, Text: "",
			Step: attached.Step{Tool: toolBash, Detail: testDetail},
		})

		got = append(got, current.record(deskKey).ConversationID)
	}

	if want := []string{"conversation-1", "conversation-2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("conversation ids = %q, want %q: the id of the latest event each time", got, want)
	}
}

func TestSessionOfTgcWithARunningTurnContinuesAtTheDeskAndItsProcessStops(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	const sessionID = "tgc-to-desk-running"

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
			Projects: map[string]store.Project{
				deskFolder: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{
				{
					ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
					TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
					EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
					Desk: false, ConversationID: "",
				},
				{
					ID: "other-tgc", Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread + 1,
					TopicName: otherTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
					EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
					Desk: false, ConversationID: "",
				},
			},
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	topic := topicKey{chatID: deskChat, threadID: deskThread}
	otherTopic := topicKey{chatID: deskChat, threadID: deskThread + 1}

	for _, started := range []struct {
		id    string
		topic topicKey
	}{{sessionID, topic}, {"other-tgc", otherTopic}} {
		session, err := owned.Start(t.Context(), current.record(started.id).Folder, started.id)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(session.Stop)

		current.adopt(started.topic, session, true)
	}

	live := current.live[topic]

	current.prompt(live, "work until stopped")

	for live.turn == nil || len(live.turn.steps) == 0 {
		select {
		case item := <-current.inbox:
			current.handleSessionEvent(item)
		case <-time.After(waitForFinish):
			t.Fatal("the turn never showed a step")
		}
	}

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread && strings.Contains(call.text(), "Working")
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: "", InputKey: "",
		Kind: attached.EventPrompt, Key: hostKey, SessionID: sessionID, Folder: deskFolder,
		Name: ownName, ProcessID: 4242, Text: "from the desk",
		Step: attached.Step{Tool: "", Detail: ""},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread && call.text() == continuesAtDeskText
	})
	fake.waitFor(t, methodEdit, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), "<b>Stopped")
	})

	current.handleSessionEvent(sessionEvent{
		live: live, event: owned.Event{
			Kind: owned.EventEnded, Text: "", Failed: false, Stopped: false,
			Request: owned.Request{ID: "", Tool: "", Summary: ""},
			Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
		},
	})
	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: "", InputKey: "",
		Kind: attached.EventStep, Key: hostKey, SessionID: sessionID, Folder: deskFolder,
		Name: ownName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: toolBash, Detail: testDetail},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread && strings.Contains(call.text(), "Working · 1 step")
	})

	found := current.record(hostKey)
	other := current.live[otherTopic]

	var ended []string

	for _, call := range fake.all(methodSendMessage) {
		if strings.Contains(call.text(), "ended") || strings.Contains(call.text(), "--resume") {
			ended = append(ended, call.text())
		}
	}

	got := []any{
		len(fake.all(methodClose)), ended, len(current.live), other != nil && !other.closing,
		found.Status, found.Desk, found.ProcessID, found.ConversationID, found.ThreadID,
		len(account.posted()), current.record(sessionID) == nil,
	}

	want := []any{
		0, []string(nil), 1, true, store.StatusOpen, true, 4242, sessionID, deskThread, 1, true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: an open desk session and the other session untouched", got, want)
	}
}

func TestWaitingRequestsOfASessionOfTgcAreNotAnsweredWhenItContinuesAtTheDesk(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		prompt  string
		waiting func(current *loop) bool
	}{
		{
			"permission request", "run bash",
			func(current *loop) bool { return len(current.pending) > 0 },
		},
		{
			"question", "ask one question",
			func(current *loop) bool { return len(current.questions) > 0 },
		},
		{"plan for approval", "make a plan", func(current *loop) bool { return len(current.plans) > 0 }},
	}

	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			sessionID := "tgc-to-desk-waiting-" + strconv.Itoa(index)
			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}
			current := newLoop(Options{
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
					Projects: map[string]store.Project{
						deskFolder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: false, ConversationID: "",
					}},
				},
				Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
				Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
			})

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			session, err := owned.Start(t.Context(), current.record(sessionID).Folder, sessionID)
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(session.Stop)

			live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

			current.prompt(live, test.prompt)

			for !test.waiting(current) {
				select {
				case item := <-current.inbox:
					current.handleSessionEvent(item)
				case <-time.After(waitForFinish):
					t.Fatal("the session never asked")
				}
			}

			current.handleDeskEvent(t.Context(), attached.Event{
				Busy: false, PlaceholderName: "", RequestID: "", InputKey: "",
				Kind: attached.EventStep, Key: hostKey, SessionID: sessionID, Folder: deskFolder,
				Name: ownName, ProcessID: 4242, Text: "",
				Step: attached.Step{Tool: toolBash, Detail: testDetail},
			})

			closed := fake.waitFor(t, methodEdit, func(call telegramCall) bool {
				return strings.Contains(call.text(), continuesAtDeskOutcome)
			})

			markup, _ := closed.params["reply_markup"].(map[string]any)
			rows, _ := markup["inline_keyboard"].([]any)

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.thread() == deskThread && call.text() == continuesAtDeskText
			})

			got := []any{len(rows), len(current.pending), len(current.questions), len(current.plans)}
			if want := []any{0, 0, 0, 0}; !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v: the request shows the outcome and no buttons", got, want)
			}
		})
	}
}

func TestDeskEventsOfEachKindHandASessionOfTgcOverToTheDesk(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		kind   attached.EventKind
		listed bool
		key    string
	}{
		{"listed", attached.EventListed, true, hostKey},
		{"prompt", attached.EventPrompt, false, hostKey},
		{"hook event with the session id as the key", attached.EventStep, false, ""},
	}

	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			sessionID := "tgc-to-desk-kind-" + strconv.Itoa(index)
			key := test.key

			if key == "" {
				key = sessionID
			}

			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}
			current := newLoop(Options{
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
					Projects: map[string]store.Project{
						deskFolder: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
						Desk: false, ConversationID: "",
					}},
				},
				Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
				Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
			})

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			session, err := owned.Start(t.Context(), current.record(sessionID).Folder, sessionID)
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(session.Stop)

			current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

			event := attached.Event{
				Busy: false, PlaceholderName: "", RequestID: "", InputKey: "",
				Kind: test.kind, Key: key, SessionID: sessionID, Folder: deskFolder, Name: ownName,
				ProcessID: 4242, Text: "from the desk",
				Step: attached.Step{Tool: toolBash, Detail: testDetail},
			}

			if test.listed {
				current.handleListed(t.Context(), event)
			} else {
				current.handleDeskEvent(t.Context(), event)
			}

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.thread() == deskThread && call.text() == continuesAtDeskText
			})

			found := current.record(key)
			got := []any{
				len(current.live), found.Status, found.Desk, found.ProcessID, found.ConversationID,
				len(fake.all(methodClose)),
			}

			if want := []any{0, store.StatusOpen, true, 4242, sessionID, 0}; !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v: an open desk session and an open topic", got, want)
			}
		})
	}
}
