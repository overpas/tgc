package reconcile

import (
	"sync"
	"testing"

	"github.com/overpas/tgc/internal/provision"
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
		Version: 0, OwnerID: 0, BotUserName: botUserName, CommunityChannelID: 7,
		Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
		Projects: map[string]store.Project{}, Sessions: nil,
	}
	options := Options{
		Bot: nil, Account: account, SaveState: save, State: state,
		Settings: store.Settings{Folders: 0, KeepDays: 14, KeepForever: true}, Home: "", Out: nil,
		Desk: nil, DeskAlive: func(int, string) bool { return true },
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
