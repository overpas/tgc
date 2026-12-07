package reconcile

import (
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/store"
)

func TestPauseKeepsTheRecordOpenWhileItsNoteIsNotSent(t *testing.T) {
	t.Parallel()

	var saved store.State

	options := Options{
		Bot: nil, Account: nil, SaveState: func(state store.State) error {
			saved = state

			return nil
		},
		State: store.State{
			Version: 0, OwnerID: 0, BotUserName: "", CommunityChannelID: 0,
			Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
			Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: "a", Folder: "/p", ChatID: 1, ThreadID: 2, TopicName: "n",
				Status: store.StatusOpen, StartedAt: time.Time{}, EndedAt: time.Time{}, ProcessID: 7,
				ProgressMessageID: 0, Prompted: false,
			}},
		},
		Settings: store.Settings{Folders: 0, KeepDays: 0}, Home: "", Out: nil,
	}
	current := newLoop(options)
	current.sends = bot.NewSendQueue(nil, func(error) {}, nil)

	live := &liveSession{
		key: topicKey{chatID: 1, threadID: 2}, id: "a", folder: "/p", changed: time.Time{},
		session: nil, named: false, busy: false, closing: false, queue: nil, turn: nil, turns: 0,
		dropped: 0,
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
