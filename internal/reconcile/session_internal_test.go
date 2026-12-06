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
	provision.Account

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
	t.Setenv("HOME", t.TempDir())

	dir, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}

	account := &fakeAccount{Account: nil, created: 0, addFails: 1, added: 0, linked: 0, lastTitle: ""}
	state := store.State{
		Version: 0, OwnerID: 0, BotUserName: "tgc_x_bot", CommunityChannelID: 7,
		GroupChannelID: 0, GroupAccessHash: 0, GroupBotAdded: false, MainLinked: false,
		Projects: map[string]store.Project{},
	}
	options := Options{
		Bot: nil, Account: account, Dir: dir, State: state, Settings: store.Settings{Folders: 0},
		Home: "", Out: nil,
	}
	current := &loop{
		options: options, state: state, live: nil, pending: nil, nextRequest: 0, inbox: nil,
		quit: nil, forwarders: sync.WaitGroup{},
	}

	_, firstErr := current.groupFor(t.Context(), "/work/alpha")

	saved, _, loadErr := dir.LoadState()
	if loadErr != nil {
		t.Fatal(loadErr)
	}

	chatID, secondErr := current.groupFor(t.Context(), "/work/alpha")

	if firstErr == nil || secondErr != nil {
		t.Fatalf("groupFor() = %v, then %v, want a failure, then success", firstErr, secondErr)
	}

	if saved.Projects["/work/alpha"].BotChatID == 0 || saved.Projects["/work/alpha"].BotAdded {
		t.Fatalf("state after the failure = %+v, want the group saved with no bot yet", saved)
	}

	if account.created != 1 || account.added != 1 || account.linked != 1 ||
		chatID != provision.BotChatID(501) || account.lastTitle != "alpha" {
		t.Fatalf("calls = %+v, chat %d, want one group, one bot add and one link", account, chatID)
	}
}
