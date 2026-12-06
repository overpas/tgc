package reconcile

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/overpas/tgc/internal/bot"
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

func (f *fakeAccount) CreateGroup(_ context.Context, title, _ string, _ bool) (int64, error) {
	f.created++
	f.lastTitle = title

	return int64(500 + f.created), nil
}

func (f *fakeAccount) AddBot(_ context.Context, _ int64, _ string, _ bool) error {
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

func TestChatIsGoneOnlyForRemovedChatOrBot(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "chat not found",
			err:  &bot.APIError{Code: 400, Description: "Bad Request: chat not found"},
			want: true,
		},
		{
			name: "bot was kicked",
			err: &bot.APIError{
				Code: 403, Description: "Forbidden: bot was kicked from the supergroup chat",
			},
			want: true,
		},
		{
			name: "bot is not a member",
			err: &bot.APIError{
				Code: 403, Description: "Forbidden: bot is not a member of the supergroup chat",
			},
			want: true,
		},
		{
			name: "not enough rights",
			err: &bot.APIError{
				Code: 400, Description: "Bad Request: not enough rights to create a topic",
			},
			want: false,
		},
		{
			name: "chat is not a forum",
			err:  &bot.APIError{Code: 400, Description: "Bad Request: the chat is not a forum"},
			want: false,
		},
		{
			name: "other forbidden",
			err:  &bot.APIError{Code: 403, Description: "Forbidden: bot can't initiate conversation"},
			want: false,
		},
		{name: "transport error", err: errNetwork, want: false},
		{name: "no error", err: nil, want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := chatIsGone(test.err); got != test.want {
				t.Fatalf("chatIsGone(%v) = %v, want %v", test.err, got, test.want)
			}
		})
	}
}

func TestGroupForContinuesFromStepsThatAreDone(t *testing.T) {
	t.Parallel()

	dir, err := store.At(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	account := &fakeAccount{Account: nil, created: 0, addFails: 1, added: 0, linked: 0, lastTitle: ""}
	state := store.State{
		Version: 0, OwnerID: 0, BotUserName: "", BotID: 0, CommunityChannelID: 7,
		GroupChannelID: 0, GroupBotAdded: false, MainLinked: false,
		Projects: map[string]store.Project{},
	}
	options := Options{
		Bot: nil, Account: account, Dir: dir, State: state, Settings: store.Settings{Folders: 0},
		BotUserName: "tgc_x_bot", Home: "", Out: nil,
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
