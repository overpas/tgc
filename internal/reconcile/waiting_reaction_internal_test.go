package reconcile

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

func clearsReaction(messageID float64) func(call telegramCall) bool {
	return func(call telegramCall) bool {
		return call.params["message_id"] == messageID && fmt.Sprint(call.params["reaction"]) == "[]"
	}
}

func busyDeskLoop(t *testing.T) (*loop, *fakeTelegram, *fakeHandOver) {
	t.Helper()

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
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName,
			CommunityChannelID: 9, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			CommunityAccessHash: 0, MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: port.offer,
		DeskAllow:    nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil,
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
		Kind: attached.EventListed, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Busy: true, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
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

	return current, fake, port
}

func TestDeskMessageLosesItsEyesWhenItsHandOverIsRefused(t *testing.T) {
	t.Parallel()

	current, fake, port := busyDeskLoop(t)
	found := current.record(deskKey)

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: phoneText,
		Caption: "", AlbumID: "", Attachments: nil,
	})

	fake.waitFor(t, "setMessageReaction", func(call telegramCall) bool {
		return call.params["message_id"] == float64(11) && fmt.Sprint(call.params["reaction"]) != "[]"
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: phoneText,
		Caption: "", AlbumID: "", Attachments: nil,
	})

	port.finish(0, attached.PromptFailed)

	select {
	case call := <-current.calls:
		call()
	case <-time.After(waitForFinish):
		t.Fatal("the refusal was never reported")
	}

	fake.waitFor(t, "setMessageReaction", clearsReaction(11))

	handed := current.desks.sessions[deskKey].handed

	if len(handed) != 1 {
		t.Fatalf("handed = %+v, want only the second message of the same text", handed)
	}
}

func TestDeskMessageLosesItsEyesWhenTheDeskSessionEnds(t *testing.T) {
	t.Parallel()

	current, fake, _ := busyDeskLoop(t)
	found := current.record(deskKey)

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: phoneText,
		Caption: "", AlbumID: "", Attachments: nil,
	})

	current.endDesk(current.desks.sessions[deskKey])

	fake.waitFor(t, "setMessageReaction", clearsReaction(11))
}

func TestPausedSessionClearsTheEyesOfItsWaitingMessagesAndCountsThem(t *testing.T) {
	t.Parallel()

	const sessionID = "tgc-paused-waiting"

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	current := newLoop(Options{
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil),
		Account: &fakeAccount{
			mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
			posts: nil, failOnPost: 0,
		},
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: sessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
				EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: false, ConversationID: "", WorkFolder: "",
			}},
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil,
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
		mutex: sync.Mutex{}, id: sessionID, pid: 0, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0,
	}

	t.Cleanup(session.Stop)

	live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	current.prompt(live, 21, "first")
	current.prompt(live, 22, "second")
	current.prompt(live, 23, "third")

	current.pauseSession(live)

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread &&
			call.text() == noticeOpen+pausedText+droppedText(2)+noticeClose
	})

	fake.waitFor(t, "setMessageReaction", clearsReaction(22))
	fake.waitFor(t, "setMessageReaction", clearsReaction(23))
}
