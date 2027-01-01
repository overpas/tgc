package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/store"
)

var errRefused = errors.New("CHAT_DELETE_REFUSED")

type recordingAccount struct {
	provision.Account

	created   []string
	firstPeer provision.Peer
}

func (a *recordingAccount) FindCommunity(
	context.Context, string,
) (provision.Community, bool, error) {
	return provision.Community{ChannelID: 0, AccessHash: 0}, false, nil
}

func (a *recordingAccount) CreateGroup(
	_ context.Context, title, about string, _ bool,
) (provision.Group, error) {
	a.created = append(a.created, title, about)

	return provision.Group{ChannelID: 1000, AccessHash: 31000}, nil
}

func (a *recordingAccount) AddBot(context.Context, provision.Group, string, bool) error {
	return nil
}

func (a *recordingAccount) CreateCommunity(
	_ context.Context, _ string, first provision.Peer,
) (provision.Community, error) {
	a.firstPeer = first

	return provision.Community{ChannelID: 1001, AccessHash: 31031}, nil
}

func (a *recordingAccount) Link(context.Context, int64, provision.Peer) error {
	return nil
}

func (a *recordingAccount) DeleteGroup(
	context.Context, provision.Group, provision.Community,
) error {
	return errRefused
}

func TestSetupMakesTheServiceGroupWithItsNameAndDescriptionAsTheFirstChat(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}

	account := new(recordingAccount)
	state := store.State{
		ArchivesSince: time.Time{},
		Version:       0, OwnerID: 0, BotUserName: "tgc_aaaaaa_bot", CommunityChannelID: 0,
		CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
		MainLinked: false, Projects: nil, Sessions: nil,
	}

	err = ensureCommunity(t.Context(), dir, &state, account)
	if err != nil {
		t.Fatal(err)
	}

	wantCreated := []string{
		"tgc · setup", "A service group for setup. tgc deletes it when setup ends.",
	}
	wantFirst := provision.GroupPeer(provision.Group{ChannelID: 1000, AccessHash: 31000})

	if strings.Join(account.created, "|") != strings.Join(wantCreated, "|") ||
		account.firstPeer != wantFirst {
		t.Fatalf("created %q, first %+v, want %q and %+v",
			account.created, account.firstPeer, wantCreated, wantFirst)
	}
}

func TestSetupKeepsTheGroupInTheStateAndWarnsWhenTelegramRefusesTheDeletion(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}

	state := store.State{
		ArchivesSince: time.Time{},
		Version:       0, OwnerID: 0, BotUserName: "tgc_aaaaaa_bot", CommunityChannelID: 1001,
		CommunityAccessHash: 31031,
		Group:               store.Group{ChannelID: 1000, AccessHash: 31000, BotAdded: true},
		MainLinked:          true, Projects: nil, Sessions: nil,
	}
	stderr := new(bytes.Buffer)
	term := terminal{stdin: nil, reader: nil, stdout: io.Discard, stderr: stderr}

	deleteSetupGroup(t.Context(), term, dir, &state, new(recordingAccount))

	if state.Group.ChannelID != 1000 ||
		!strings.Contains(stderr.String(), "the setup group of tgc") ||
		!strings.Contains(stderr.String(), "next tgc setup deletes it") {
		t.Fatalf("group %+v, stderr %q, want the group kept and a warning", state.Group, stderr)
	}
}
