package reconcile

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/store"
)

var errNoTopic = errors.New("no topic")

func newPermissionLoop(t *testing.T) (*loop, *fakeTelegram, *[]string, *[]string) {
	t.Helper()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}

	answered := new([]string)
	released := new([]string)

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
		DeskAnswer: func(id string, _ bool, _ string) error {
			*answered = append(*answered, id)

			return nil
		},
		DeskRelease: func(id string) error {
			*released = append(*released, id)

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

	return current, fake, answered, released
}

func requestEventOf(requestID, inputKey string) attached.Event {
	return attached.Event{
		Busy: false, PlaceholderName: "", RequestID: requestID, InputKey: inputKey,
		Kind: attached.EventRequest, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: requestText,
		Step: attached.Step{Tool: toolBash, Detail: requestText},
	}
}

func TestDeskPermissionClosesOnlyTheRequestWithTheInputOfTheFinishedTool(t *testing.T) {
	t.Parallel()

	current, fake, answered, released := newPermissionLoop(t)

	current.handleDeskEvent(t.Context(), attached.Event{
		Busy: false, PlaceholderName: "", RequestID: "", InputKey: "",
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

	current.handleDeskEvent(t.Context(), requestEventOf(requestFirst, inputBash))
	current.handleDeskEvent(t.Context(), requestEventOf(requestSecond, inputOther))

	waitForAsked(t, fake, 2)

	finished := requestEventOf("", inputOther)
	finished.Kind = attached.EventFinished

	current.handleDeskEvent(t.Context(), finished)

	open := current.requestsOf(deskKey)

	stayed := len(open) == 1 && open[0].requestID == requestFirst

	if !stayed || !slices.Equal(*released, []string{requestSecond}) || len(*answered) != 0 {
		t.Fatalf("open = %d, released = %v, answered = %v", len(open), *released, *answered)
	}
}

func TestDeskPermissionReleasesTheRequestsThatNoPathShows(t *testing.T) {
	t.Parallel()

	current, _, answered, released := newPermissionLoop(t)

	current.live[topicKey{chatID: deskChat, threadID: 9}] = &liveSession{
		key: topicKey{chatID: deskChat, threadID: 9}, id: deskKey, changed: time.Time{},
		session: nil, named: false, busy: false, closing: false, queue: nil, turn: nil,
		turns: 0, dropped: 0,
	}

	current.handleDeskEvent(t.Context(), requestEventOf("owned", inputBash))

	prompt := requestEventOf("", "")
	prompt.Kind = attached.EventPrompt

	current.deskTopicFailed(
		t.Context(), prompt,
		[]attached.Event{requestEventOf("queued", inputBash)},
		errNoTopic,
	)

	if !slices.Equal(*released, []string{"owned", "queued"}) || len(*answered) != 0 {
		t.Fatalf("released = %v, answered = %v", *released, *answered)
	}
}
