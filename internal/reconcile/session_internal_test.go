package reconcile

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/store"
)

var errNetwork = errors.New("network down")

type fakeAccount struct {
	created   int
	addFails  int
	added     int
	linked    int
	lastTitle string
}

func (f *fakeAccount) CreateGroup(
	_ context.Context, title, _ string, _ bool,
) (provision.Group, error) {
	f.created++
	f.lastTitle = title

	return provision.Group{ChannelID: int64(500 + f.created), AccessHash: 9}, nil
}

func (f *fakeAccount) AddBot(_ context.Context, _ provision.Group, _ string, _ bool) error {
	if f.addFails > 0 {
		f.addFails--

		return errNetwork
	}

	f.added++

	return nil
}

func (f *fakeAccount) Link(_ context.Context, _ int64, _ provision.Peer) error {
	f.linked++

	return nil
}

func TestGroupForContinuesFromStepsThatAreDone(t *testing.T) {
	t.Parallel()

	var saved store.State

	save := func(state store.State) error {
		saved = state

		return nil
	}

	account := &fakeAccount{created: 0, addFails: 1, added: 0, linked: 0, lastTitle: ""}
	state := store.State{
		Version: 0, OwnerID: 0, BotUserName: "tgc_x_bot", CommunityChannelID: 7,
		Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}, MainLinked: false,
		Projects: map[string]store.Project{}, Sessions: nil,
	}
	options := Options{
		Bot: nil, Account: account, SaveState: save, State: state,
		Settings: store.Settings{Folders: 0, KeepDays: 0}, Home: "", Out: nil,
	}
	current := &loop{
		options: options, state: state, live: nil, pending: nil, questions: nil, plans: nil,
		pickers: nil, lastButtonKey: 0, keyToken: "", inbox: nil,
		quit: nil, forwarders: sync.WaitGroup{}, sends: nil, reporting: sync.Mutex{},
		sending: sync.WaitGroup{},
	}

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
		chatID != provision.BotChatID(501) || account.lastTitle != "alpha" {
		t.Fatalf("calls = %+v, chat %d, want one group, one bot add and one link", account, chatID)
	}
}
