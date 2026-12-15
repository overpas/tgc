package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/store"
)

var errRefused = errors.New("CHAT_DELETE_REFUSED")

type refusingAccount struct {
	provision.Account

	created   []string
	firstPeer provision.Peer
}

func (a *refusingAccount) FindCommunity(
	context.Context, string,
) (provision.Community, bool, error) {
	return provision.Community{ChannelID: 0, AccessHash: 0}, false, nil
}

func (a *refusingAccount) CreateGroup(
	_ context.Context, title, about string, _ bool,
) (provision.Group, error) {
	a.created = append(a.created, title, about)

	return provision.Group{ChannelID: 1000, AccessHash: 31000}, nil
}

func (a *refusingAccount) AddBot(context.Context, provision.Group, string, bool) error {
	return nil
}

func (a *refusingAccount) CreateCommunity(
	_ context.Context, _ string, first provision.Peer,
) (provision.Community, error) {
	a.firstPeer = first

	return provision.Community{ChannelID: 1001, AccessHash: 31031}, nil
}

func (a *refusingAccount) Link(context.Context, int64, provision.Peer) error {
	return nil
}

func (a *refusingAccount) DeleteGroup(context.Context, provision.Group, provision.Community) error {
	return errRefused
}

func TestSetupMakesTheServiceGroupFirstAndKeepsItWhenTelegramRefusesTheDeletion(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}

	account := new(refusingAccount)
	state := store.State{
		Version: 0, OwnerID: 0, BotUserName: "tgc_aaaaaa_bot", CommunityChannelID: 0,
		CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
		MainLinked: false, Projects: nil, Sessions: nil,
	}
	stderr := new(bytes.Buffer)
	term := terminal{stdin: nil, reader: nil, stdout: io.Discard, stderr: stderr}

	err = ensureCommunity(t.Context(), dir, &state, account)
	if err != nil {
		t.Fatal(err)
	}

	deleteSetupGroup(t.Context(), term, dir, &state, account)

	saved, _, loadErr := dir.LoadState()

	wantCreated := []string{
		"tgc · setup", "A service group for setup. tgc deletes it when setup ends.",
	}

	if loadErr != nil || strings.Join(account.created, "|") != strings.Join(wantCreated, "|") ||
		account.firstPeer != provision.GroupPeer(provision.Group{ChannelID: 1000, AccessHash: 31000}) ||
		saved.Group.ChannelID != 1000 ||
		!strings.Contains(stderr.String(), `"tgc · setup"`) ||
		!strings.Contains(stderr.String(), "next tgc setup deletes it") {
		t.Fatalf("created %q, first %+v, saved %+v, %v, stderr %q, want the service group first, "+
			"kept, and a warning", account.created, account.firstPeer, saved.Group, loadErr, stderr)
	}
}
