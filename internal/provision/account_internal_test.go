//go:build !standin

package provision

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/overpas/tgc/internal/store"
)

type floodingAPI struct {
	rawAPI

	groupCalls     int
	communityCalls int
}

func (f *floodingAPI) CreateChannel(
	context.Context, *tg.ChannelsCreateChannelRequest,
) ([]tg.ChatClass, error) {
	f.groupCalls++
	if f.groupCalls == 1 {
		return nil, fmt.Errorf("channels.createChannel: %w", tgerr.New(420, "FLOOD_WAIT_6"))
	}

	channel := new(tg.Channel)
	channel.ID = 77
	channel.AccessHash = 5

	return []tg.ChatClass{channel}, nil
}

func (f *floodingAPI) CreateCommunity(
	context.Context, *tg.CommunitiesCreateRequest,
) ([]tg.ChatClass, error) {
	f.communityCalls++
	if f.communityCalls <= 2 {
		return nil, fmt.Errorf("communities.create: %w", tgerr.New(420, "FLOOD_WAIT_6"))
	}

	community := new(tg.Community)
	community.ID = 88

	return []tg.ChatClass{community}, nil
}

func TestCreationsWaitOnFloodWaitAndRepeat(t *testing.T) {
	t.Parallel()

	api := new(floodingAPI)

	var waits []time.Duration

	var messages []string

	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(message string) { messages = append(messages, message) },
		func(_ context.Context, wait time.Duration) error {
			waits = append(waits, wait)

			return nil
		},
	)

	group, groupErr := account.CreateGroup(t.Context(), "tgc", "about", false)
	community, communityErr := account.CreateCommunity(
		t.Context(), "Claude Code", GroupPeer(group),
	)

	if groupErr != nil || group != (Group{ChannelID: 77, AccessHash: 5}) || api.groupCalls != 2 {
		t.Fatalf("CreateGroup() = %+v, %v after %d calls", group, groupErr, api.groupCalls)
	}

	if communityErr != nil || community.ChannelID != 88 || api.communityCalls != 3 {
		t.Fatalf(
			"CreateCommunity() = %+v, %v after %d calls", community, communityErr, api.communityCalls,
		)
	}

	if len(waits) != 3 || waits[0] != 7*time.Second {
		t.Fatalf("waits = %v, want three waits of 7s", waits)
	}

	if len(messages) != 3 || !strings.Contains(messages[0], "6s") {
		t.Fatalf("messages = %v, want a message with the wait for each wait", messages)
	}
}

type failingCommunityAPI struct {
	rawAPI

	failures     int
	createCalls  int
	madeByFailed bool
}

func (f *failingCommunityAPI) CreateCommunity(
	context.Context, *tg.CommunitiesCreateRequest,
) ([]tg.ChatClass, error) {
	f.createCalls++
	if f.createCalls <= f.failures {
		return nil, fmt.Errorf("communities.create: %w", tgerr.New(500, "CHAT_SAVE_PMC_FAILED"))
	}

	community := new(tg.Community)
	community.ID = 88

	return []tg.ChatClass{community}, nil
}

func (f *failingCommunityAPI) JoinedCommunities(context.Context) ([]tg.ChatClass, error) {
	if !f.madeByFailed {
		return nil, nil
	}

	community := new(tg.Community)
	community.ID = 99
	community.Title = "Claude Code"
	community.Creator = true

	return []tg.ChatClass{community}, nil
}

func TestCreateCommunityTriesAgainAfterAServerError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		failures     int
		madeByFailed bool
		wantID       int64
		wantCalls    int
		wantErr      bool
	}{
		{
			name: "one server error", failures: 1, madeByFailed: false,
			wantID: 88, wantCalls: 2, wantErr: false,
		},
		{
			name: "Community made by the failed call", failures: 1, madeByFailed: true,
			wantID: 99, wantCalls: 1, wantErr: false,
		},
		{
			name: "server errors at each try", failures: 3, madeByFailed: false,
			wantID: 0, wantCalls: 3, wantErr: true,
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			api := new(failingCommunityAPI)
			api.failures = test.failures
			api.madeByFailed = test.madeByFailed

			var messages []string

			account := newTelegramAccount(
				api,
				func(context.Context, UI) (int64, error) { return 0, nil },
				func(message string) { messages = append(messages, message) },
				func(context.Context, time.Duration) error { return nil },
			)

			community, err := account.CreateCommunity(
				t.Context(), "Claude Code", GroupPeer(Group{ChannelID: 77, AccessHash: 5}),
			)

			if (err != nil) != test.wantErr || community.ChannelID != test.wantID ||
				api.createCalls != test.wantCalls || len(messages) == 0 {
				t.Fatalf("CreateCommunity() = %+v, %v after %d calls and messages %q, "+
					"want %d, error %v after %d calls and a message",
					community, err, api.createCalls, messages, test.wantID, test.wantErr, test.wantCalls)
			}
		})
	}
}

type recordingAPI struct {
	rawAPI

	invited  []*tg.ChannelsInviteToChannelRequest
	promoted []*tg.ChannelsEditAdminRequest
	linked   []*tg.CommunitiesTogglePeerLinkRequest
	linkErrs []error
}

func (r *recordingAPI) ResolveUsername(
	context.Context, *tg.ContactsResolveUsernameRequest,
) ([]tg.UserClass, error) {
	bot := new(tg.User)
	bot.ID = 31
	bot.AccessHash = 32
	bot.Bot = true

	return []tg.UserClass{bot}, nil
}

func (r *recordingAPI) InviteToChannel(
	_ context.Context, request *tg.ChannelsInviteToChannelRequest,
) error {
	r.invited = append(r.invited, request)

	return nil
}

func (r *recordingAPI) EditAdmin(_ context.Context, request *tg.ChannelsEditAdminRequest) error {
	r.promoted = append(r.promoted, request)

	return nil
}

func (r *recordingAPI) JoinedCommunities(context.Context) ([]tg.ChatClass, error) {
	community := new(tg.Community)
	community.ID = 88
	community.AccessHash = 89
	community.Creator = true

	return []tg.ChatClass{community}, nil
}

func (r *recordingAPI) TogglePeerLink(
	_ context.Context, request *tg.CommunitiesTogglePeerLinkRequest,
) error {
	r.linked = append(r.linked, request)

	if len(r.linked) > len(r.linkErrs) {
		return nil
	}

	return r.linkErrs[len(r.linked)-1]
}

func TestGroupOfAnEarlierRunIsUsableFromItsSavedValue(t *testing.T) {
	t.Parallel()

	api := new(recordingAPI)
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)
	saved := Group{ChannelID: 77, AccessHash: 5}

	addErr := account.AddBot(t.Context(), saved, "tgc_aaaaaa_bot", true)
	linkErr := account.Link(
		t.Context(), 88, GroupPeer(saved),
	)

	if addErr != nil || linkErr != nil {
		t.Fatalf("AddBot() = %v, Link() = %v, want both to succeed", addErr, linkErr)
	}

	invitedTo, isChannel := api.invited[0].Channel.(*tg.InputChannel)
	linkedPeer, isPeer := api.linked[0].Peer.(*tg.InputPeerChannel)

	if !isChannel || invitedTo.ChannelID != 77 || invitedTo.AccessHash != 5 ||
		!isPeer || linkedPeer.ChannelID != 77 || linkedPeer.AccessHash != 5 || len(api.promoted) != 1 {
		t.Fatalf("calls = %+v, %+v, want the saved group id and access hash", api.invited, api.linked)
	}
}

func TestLinkCountsAGroupThatIsAlreadyLinkedAsLinked(t *testing.T) {
	t.Parallel()

	notModified := fmt.Errorf("communities.togglePeerLink: %w",
		tgerr.New(400, "PEER_LINK_NOT_MODIFIED"))
	refused := fmt.Errorf("communities.togglePeerLink: %w", tgerr.New(400, "CHAT_ADMIN_REQUIRED"))

	cases := []struct {
		name      string
		linkErrs  []error
		wantCalls int
		wantErr   bool
	}{
		{
			name: "first request not modified", linkErrs: []error{notModified},
			wantCalls: 1, wantErr: false,
		},
		{
			name: "visible request not modified", linkErrs: []error{refused, notModified},
			wantCalls: 2, wantErr: false,
		},
		{name: "both requests refused", linkErrs: []error{refused, refused}, wantCalls: 2, wantErr: true},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			api := new(recordingAPI)
			api.linkErrs = test.linkErrs
			account := newTelegramAccount(
				api,
				func(context.Context, UI) (int64, error) { return 0, nil },
				func(string) {},
				func(context.Context, time.Duration) error { return nil },
			)

			err := account.Link(t.Context(), 88, GroupPeer(Group{ChannelID: 77, AccessHash: 5}))

			if (err != nil) != test.wantErr || len(api.linked) != test.wantCalls {
				t.Fatalf("Link() = %v after %d calls, want error %v after %d calls",
					err, len(api.linked), test.wantErr, test.wantCalls)
			}
		})
	}
}

func TestParseTokenReadsBotFatherReply(t *testing.T) {
	t.Parallel()

	reply := "Done! Congratulations on your new bot. You will find it at t.me/tgc_3f9a2c_bot.\n\n" +
		"Use this token to access the HTTP API:\n" +
		"7123456789:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw0\n" +
		"Keep your token secure and store it safely."

	token, found := parseToken(reply)
	_, foundInNoise := parseToken("Sorry, this username is already taken.")

	if !found || token != "7123456789:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw0" {
		t.Fatalf("parseToken() = %q, %v", token, found)
	}

	if foundInNoise {
		t.Fatal("parseToken() found a token in a reply with none")
	}
}

func TestUnauthorizedErrorIsMarkedAsEndedSignIn(t *testing.T) {
	t.Parallel()

	unregistered := fmt.Errorf("get the chats: %w", tgerr.New(401, "AUTH_KEY_UNREGISTERED"))
	revoked := fmt.Errorf("get the chats: %w", tgerr.New(401, "SESSION_REVOKED"))
	flood := fmt.Errorf("get the chats: %w", tgerr.New(420, "FLOOD_WAIT_6"))

	if !errors.Is(endedSignIn(unregistered), ErrSignInEnded) ||
		!errors.Is(endedSignIn(revoked), ErrSignInEnded) {
		t.Fatal("endedSignIn() did not mark a 401 error as an ended sign-in")
	}

	if errors.Is(endedSignIn(flood), ErrSignInEnded) {
		t.Fatal("endedSignIn() marked a flood wait as an ended sign-in")
	}
}

type deletingAPI struct {
	rawAPI

	deleted       []*tg.InputChannel
	deleteErr     error
	unlinked      []*tg.CommunitiesTogglePeerLinkRequest
	unlinkErr     error
	steps         []string
	full          tg.MessagesChatFull
	keepCommunity bool
	communityGone bool
	joinedFloods  int
	hidden        bool
}

func (d *deletingAPI) DeleteChannel(_ context.Context, channel tg.InputChannelClass) error {
	input, isInput := channel.(*tg.InputChannel)
	if isInput {
		d.deleted = append(d.deleted, input)
		d.steps = append(d.steps, fmt.Sprintf("delete %d", input.ChannelID))
		d.communityGone = d.communityGone ||
			(input.ChannelID == 88 && d.deleteErr == nil && !d.keepCommunity)
	}

	return d.deleteErr
}

func (d *deletingAPI) JoinedCommunities(context.Context) ([]tg.ChatClass, error) {
	if d.joinedFloods > 0 {
		d.joinedFloods--

		return nil, fmt.Errorf("communities.getJoinedCommunities: %w", tgerr.New(420, "FLOOD_WAIT_5"))
	}

	if d.communityGone || d.hidden {
		return nil, nil
	}

	community := new(tg.Community)
	community.ID = 88
	community.AccessHash = 89
	community.Creator = true

	return []tg.ChatClass{community}, nil
}

func (d *deletingAPI) TogglePeerLink(
	_ context.Context, request *tg.CommunitiesTogglePeerLinkRequest,
) error {
	d.unlinked = append(d.unlinked, request)

	switch peer := request.Peer.(type) {
	case *tg.InputPeerChannel:
		d.steps = append(d.steps, fmt.Sprintf("unlink %d/%d", peer.ChannelID, peer.AccessHash))
	case *tg.InputPeerUser:
		d.steps = append(d.steps, fmt.Sprintf("unlink %d/%d", peer.UserID, peer.AccessHash))
	}

	return d.unlinkErr
}

func (d *deletingAPI) FullChannel(
	context.Context, tg.InputChannelClass,
) (*tg.MessagesChatFull, error) {
	if d.communityGone {
		return nil, fmt.Errorf("channels.getFullChannel: %w", tgerr.New(400, "CHANNEL_INVALID"))
	}

	if d.full.FullChat == nil {
		return &tg.MessagesChatFull{
			FullChat: new(tg.CommunityFull), Chats: []tg.ChatClass{}, Users: []tg.UserClass{},
		}, nil
	}

	return &d.full, nil
}

func TestDeleteGroupUnlinksItAndCallsDeleteChannel(t *testing.T) {
	t.Parallel()

	api := new(deletingAPI)
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)

	err := account.DeleteGroup(
		t.Context(), Group{ChannelID: 77, AccessHash: 5}, Community{ChannelID: 88, AccessHash: 0},
	)

	if err != nil || len(api.deleted) != 1 || api.deleted[0].ChannelID != 77 ||
		api.deleted[0].AccessHash != 5 {
		t.Fatalf("DeleteGroup() = %v, deleted %+v, want one deletion of group 77", err, api.deleted)
	}

	if len(api.unlinked) != 1 || !api.unlinked[0].Deleted {
		t.Fatalf("unlinked = %+v, want the group removed from the Community first", api.unlinked)
	}
}

func TestDeleteGroupDeletesAGroupThatIsAlreadyUnlinked(t *testing.T) {
	t.Parallel()

	api := new(deletingAPI)
	api.unlinkErr = fmt.Errorf("communities.togglePeerLink: %w",
		tgerr.New(400, "PEER_LINK_NOT_MODIFIED"))
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)

	err := account.DeleteGroup(
		t.Context(), Group{ChannelID: 77, AccessHash: 5}, Community{ChannelID: 88, AccessHash: 0},
	)

	if err != nil || len(api.unlinked) != 1 || len(api.deleted) != 1 ||
		api.deleted[0].ChannelID != 77 {
		t.Fatalf("DeleteGroup() = %v, unlinked %d, deleted %+v, want group 77 deleted",
			err, len(api.unlinked), api.deleted)
	}
}

func TestDeleteCommunityCallsDeleteChannelWithItsAccessHash(t *testing.T) {
	t.Parallel()

	api := new(deletingAPI)
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)

	err := account.DeleteCommunity(t.Context(), Community{ChannelID: 88, AccessHash: 0})
	missingErr := account.DeleteCommunity(t.Context(), Community{ChannelID: 99, AccessHash: 0})

	if err != nil || missingErr != nil || len(api.deleted) != 1 || api.deleted[0].ChannelID != 88 ||
		api.deleted[0].AccessHash != 89 {
		t.Fatalf("DeleteCommunity() = %v, %v, deleted %+v, want only Community 88 deleted",
			err, missingErr, api.deleted)
	}
}

func TestDeleteCommunityRemovesEachChatThatTelegramListsInItBeforeTheDeletion(t *testing.T) {
	t.Parallel()

	deadGroup := new(tg.ChannelForbidden)
	deadGroup.ID = 77
	deadGroup.AccessHash = 5

	liveGroup := new(tg.Channel)
	liveGroup.ID = 78
	liveGroup.AccessHash = 6

	deletedBot := new(tg.User)
	deletedBot.ID = 55
	deletedBot.AccessHash = 7
	deletedBot.Deleted = true

	details := new(tg.CommunityFull)
	details.ID = 88
	details.LinkedPeers = []tg.CommunityPeer{
		{Flags: 0, CanViewHistory: false, Visible: true, Peer: &tg.PeerChannel{ChannelID: 77}},
		{Flags: 0, CanViewHistory: false, Visible: false, Peer: &tg.PeerChannel{ChannelID: 78}},
		{Flags: 0, CanViewHistory: false, Visible: false, Peer: &tg.PeerUser{UserID: 55}},
	}

	api := new(deletingAPI)
	api.full = tg.MessagesChatFull{
		FullChat: details,
		Chats:    []tg.ChatClass{deadGroup, liveGroup},
		Users:    []tg.UserClass{deletedBot},
	}
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)

	err := account.DeleteCommunity(t.Context(), Community{ChannelID: 88, AccessHash: 0})

	want := []string{unlinkedGroup, "unlink 78/6", "unlink 55/7", "delete 88"}
	if err != nil || !slices.Equal(api.steps, want) {
		t.Fatalf("DeleteCommunity() = %v after %q, want no error after %q", err, api.steps, want)
	}
}

func TestDeleteCommunityReportsACommunityThatTelegramKeepsAfterTheDeletion(t *testing.T) {
	t.Parallel()

	details := new(tg.CommunityFull)
	details.ID = 88
	details.LinkedPeers = []tg.CommunityPeer{
		{Flags: 0, CanViewHistory: false, Visible: false, Peer: &tg.PeerChannel{ChannelID: 77}},
	}

	deadGroup := new(tg.ChannelForbidden)
	deadGroup.ID = 77
	deadGroup.AccessHash = 5

	api := new(deletingAPI)
	api.keepCommunity = true
	api.unlinkErr = fmt.Errorf("communities.togglePeerLink: %w",
		tgerr.New(400, "PEER_LINK_NOT_MODIFIED"))
	api.full = tg.MessagesChatFull{
		FullChat: details, Chats: []tg.ChatClass{deadGroup}, Users: []tg.UserClass{},
	}
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)

	err := account.DeleteCommunity(t.Context(), Community{ChannelID: 88, AccessHash: 0})

	if !errors.Is(err, errCommunityKept) || len(api.deleted) != 1 {
		t.Fatalf("DeleteCommunity() = %v after %d deletions, want %v after one deletion",
			err, len(api.deleted), errCommunityKept)
	}
}

func TestDeleteCommunityCountsACommunityThatTelegramAlreadyRemovedAsDeleted(t *testing.T) {
	t.Parallel()

	api := new(deletingAPI)
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)

	unlinkErr := account.DeleteGroup(
		t.Context(), Group{ChannelID: 77, AccessHash: 5}, Community{ChannelID: 88, AccessHash: 0},
	)

	api.communityGone = true
	api.deleteErr = fmt.Errorf("channels.deleteChannel: %w", tgerr.New(400, "CHANNEL_INVALID"))

	err := account.DeleteCommunity(t.Context(), Community{ChannelID: 88, AccessHash: 0})

	if unlinkErr != nil || err != nil {
		t.Fatalf("DeleteGroup() = %v, DeleteCommunity() = %v, want no errors", unlinkErr, err)
	}
}

func TestDeleteCommunityReachesAndChecksACommunityThatTelegramDoesNotList(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		kept    bool
		wantErr error
	}{
		{name: "deleted", kept: false, wantErr: nil},
		{name: "kept by Telegram", kept: true, wantErr: errCommunityKept},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			api := new(deletingAPI)
			api.hidden = true
			api.keepCommunity = test.kept
			account := newTelegramAccount(
				api,
				func(context.Context, UI) (int64, error) { return 0, nil },
				func(string) {},
				func(context.Context, time.Duration) error { return nil },
			)
			community := Community{ChannelID: 88, AccessHash: 89}

			groupErr := account.DeleteGroup(t.Context(), Group{ChannelID: 77, AccessHash: 5}, community)
			err := account.DeleteCommunity(t.Context(), community)

			want := []string{unlinkedGroup, "delete 77", "delete 88"}
			if groupErr != nil || !errors.Is(err, test.wantErr) || (err == nil) != (test.wantErr == nil) ||
				!slices.Equal(api.steps, want) {
				t.Fatalf("DeleteGroup() = %v, DeleteCommunity() = %v after %q, want %v after %q",
					groupErr, err, api.steps, test.wantErr, want)
			}
		})
	}
}

func TestDeleteGroupKeepsTheGroupWhenTelegramRefusesToRemoveItFromTheCommunity(t *testing.T) {
	t.Parallel()

	api := new(deletingAPI)
	api.unlinkErr = fmt.Errorf("communities.togglePeerLink: %w",
		tgerr.New(400, "CHAT_ADMIN_REQUIRED"))
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)

	err := account.DeleteGroup(
		t.Context(), Group{ChannelID: 77, AccessHash: 5}, Community{ChannelID: 88, AccessHash: 0},
	)

	if err == nil || len(api.deleted) != 0 {
		t.Fatalf("DeleteGroup() = %v, deleted %+v, want an error and no deletion", err, api.deleted)
	}
}

func TestDeleteGroupWaitsOnFloodWaitWhileItLooksForTheCommunity(t *testing.T) {
	t.Parallel()

	api := new(deletingAPI)
	api.joinedFloods = 1
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)

	err := account.DeleteGroup(
		t.Context(), Group{ChannelID: 77, AccessHash: 5}, Community{ChannelID: 88, AccessHash: 0},
	)

	want := []string{unlinkedGroup, "delete 77"}
	if err != nil || !slices.Equal(api.steps, want) {
		t.Fatalf("DeleteGroup() = %v after %q, want no error after %q", err, api.steps, want)
	}
}

func TestDeleteGroupCountsAChatThatTelegramNoLongerKnowsAsDeleted(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"CHANNEL_INVALID", "CHANNEL_PRIVATE", "PEER_ID_INVALID"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api := new(deletingAPI)
			api.unlinkErr = fmt.Errorf("communities.togglePeerLink: %w", tgerr.New(400, name))
			api.deleteErr = fmt.Errorf("channels.deleteChannel: %w", tgerr.New(400, name))
			account := newTelegramAccount(
				api,
				func(context.Context, UI) (int64, error) { return 0, nil },
				func(string) {},
				func(context.Context, time.Duration) error { return nil },
			)

			err := account.DeleteGroup(
				t.Context(), Group{ChannelID: 77, AccessHash: 5}, Community{ChannelID: 88, AccessHash: 0},
			)
			if err != nil {
				t.Fatalf("DeleteGroup() = %v, want no error for a chat that is gone", err)
			}
		})
	}

	api := new(deletingAPI)
	api.deleteErr = fmt.Errorf("channels.deleteChannel: %w", tgerr.New(400, "CHAT_ADMIN_REQUIRED"))
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)

	err := account.DeleteGroup(
		t.Context(), Group{ChannelID: 77, AccessHash: 5}, Community{ChannelID: 0, AccessHash: 0},
	)
	if err == nil {
		t.Fatal("DeleteGroup() = nil, want the error of a refused deletion")
	}
}

const unlinkedGroup = "unlink 77/5"

const (
	cancelText  = "/cancel"
	deleteText  = "/deletebot"
	botText     = "@tgc_aaaaaa_bot"
	testBotName = "tgc_aaaaaa_bot"
)

type fatherAPI struct {
	rawAPI

	replies  map[string]string
	sent     []string
	incoming []tg.MessageClass
}

func (f *fatherAPI) ResolveUsername(
	_ context.Context, request *tg.ContactsResolveUsernameRequest,
) ([]tg.UserClass, error) {
	user := new(tg.User)
	user.ID = 31
	user.AccessHash = 32
	user.Bot = true
	user.Verified = request.Username == "BotFather"

	return []tg.UserClass{user}, nil
}

func (f *fatherAPI) History(
	context.Context, *tg.MessagesGetHistoryRequest,
) ([]tg.MessageClass, error) {
	return f.incoming, nil
}

func (f *fatherAPI) SendMessage(
	_ context.Context, request *tg.MessagesSendMessageRequest,
) ([]tg.UpdateClass, error) {
	f.sent = append(f.sent, request.Message)

	reply, answered := f.replies[request.Message]
	if !answered {
		return nil, nil
	}

	message := new(tg.Message)
	message.ID = len(f.incoming) + 1
	message.Message = reply
	f.incoming = append([]tg.MessageClass{message}, f.incoming...)

	return nil, nil
}

func TestDeleteBotFollowsTheConversationWithBotFather(t *testing.T) {
	t.Parallel()

	api := new(fatherAPI)
	api.replies = map[string]string{
		cancelText:                "The command has been cancelled.",
		deleteText:                "Choose a bot to delete.",
		botText:                   "You selected @tgc_aaaaaa_bot. Are you sure?",
		"Yes, I am totally sure.": "Done! The bot is gone.",
	}
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)

	err := account.DeleteBot(t.Context(), testBotName, Community{ChannelID: 0, AccessHash: 0})

	want := []string{cancelText, deleteText, botText, "Yes, I am totally sure."}
	if err != nil || !slices.Equal(api.sent, want) {
		t.Fatalf("DeleteBot() = %v, sent %q, want the conversation %q", err, api.sent, want)
	}
}

func TestDeleteBotStopsWhenBotFatherDoesNotNameTheBot(t *testing.T) {
	t.Parallel()

	api := new(fatherAPI)
	api.replies = map[string]string{
		cancelText: "The command has been cancelled.",
		deleteText: "Choose a bot to delete.",
		botText:    "Invalid bot selected.",
	}
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)

	err := account.DeleteBot(t.Context(), testBotName, Community{ChannelID: 0, AccessHash: 0})

	if !errors.Is(err, errBotKept) || slices.Contains(api.sent, "Yes, I am totally sure.") ||
		api.sent[len(api.sent)-1] != cancelText {
		t.Fatalf("DeleteBot() = %v, sent %q, want an error, a cancel and no confirmation", err, api.sent)
	}
}

type postingAPI struct {
	rawAPI

	requests []*tg.MessagesSendMessageRequest
	floods   int
}

func (p *postingAPI) SendMessage(
	_ context.Context, request *tg.MessagesSendMessageRequest,
) ([]tg.UpdateClass, error) {
	p.requests = append(p.requests, request)

	if len(p.requests) <= p.floods {
		return nil, fmt.Errorf("messages.sendMessage: %w", tgerr.New(420, "FLOOD_WAIT_6"))
	}

	mapping := new(tg.UpdateMessageID)
	mapping.ID = 321
	mapping.RandomID = request.RandomID

	other := new(tg.UpdateMessageID)
	other.ID = 5
	other.RandomID = request.RandomID + 1

	return []tg.UpdateClass{other, mapping}, nil
}

func TestPostToTopicSendsTheTextIntoTheTopicAndReturnsItsMessageId(t *testing.T) {
	t.Parallel()

	api := new(postingAPI)
	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(context.Context, time.Duration) error { return nil },
	)

	messageID, err := account.PostToTopic(
		t.Context(), Group{ChannelID: 77, AccessHash: 5}, 12, "fix the bug",
	)

	peer, isChannel := api.requests[0].Peer.(*tg.InputPeerChannel)
	reply, isReply := api.requests[0].ReplyTo.(*tg.InputReplyToMessage)

	if err != nil || messageID != 321 || !isChannel || !isReply {
		t.Fatalf("PostToTopic() = %d, %v, request %+v", messageID, err, api.requests[0])
	}

	if peer.ChannelID != 77 || peer.AccessHash != 5 || reply.ReplyToMsgID != 12 ||
		reply.TopMsgID != 12 || api.requests[0].Message != "fix the bug" {
		t.Fatalf("request = %+v, %+v, want the group, the topic and the text", peer, reply)
	}
}

func TestPostToTopicWaitsOnFloodWaitAndRepeats(t *testing.T) {
	t.Parallel()

	api := new(postingAPI)
	api.floods = 1

	var waits []time.Duration

	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(_ context.Context, wait time.Duration) error {
			waits = append(waits, wait)

			return nil
		},
	)

	messageID, err := account.PostToTopic(t.Context(), Group{ChannelID: 77, AccessHash: 5}, 12, "x")

	if err != nil || messageID != 321 || len(api.requests) != 2 || len(waits) != 1 {
		t.Fatalf("PostToTopic() = %d, %v after %d calls and %v", messageID, err, len(api.requests), waits)
	}
}

const pictureName = "picture.png"

type uploadCall struct {
	name string
	data string
}

type picturingAPI struct {
	rawAPI

	botPhoto       tg.UserProfilePhotoClass
	communityPhoto tg.ChatPhotoClass
	uploads        []uploadCall
	botRequests    []*tg.PhotosUploadProfilePhotoRequest
	editRequests   []*tg.ChannelsEditPhotoRequest
	botFloods      int
}

func (p *picturingAPI) ResolveUsername(
	context.Context, *tg.ContactsResolveUsernameRequest,
) ([]tg.UserClass, error) {
	user := new(tg.User)
	user.ID = 41
	user.AccessHash = 42
	user.Bot = true
	user.Photo = p.botPhoto

	return []tg.UserClass{user}, nil
}

func (p *picturingAPI) JoinedCommunities(context.Context) ([]tg.ChatClass, error) {
	community := new(tg.Community)
	community.ID = 88
	community.AccessHash = 89
	community.Photo = p.communityPhoto

	return []tg.ChatClass{community}, nil
}

func (p *picturingAPI) UploadFile(
	_ context.Context, name string, data []byte,
) (uploadedFile, error) {
	p.uploads = append(p.uploads, uploadCall{name: name, data: string(data)})

	file := new(tg.InputFile)
	file.ID = int64(len(p.uploads))
	file.Parts = 1
	file.Name = name

	return uploadedFile{input: file}, nil
}

func (p *picturingAPI) UploadProfilePhoto(
	_ context.Context, request *tg.PhotosUploadProfilePhotoRequest,
) error {
	p.botRequests = append(p.botRequests, request)

	if p.botFloods > 0 {
		p.botFloods--

		return fmt.Errorf("photos.uploadProfilePhoto: %w", tgerr.New(420, "FLOOD_WAIT_2"))
	}

	return nil
}

func (p *picturingAPI) EditPhoto(_ context.Context, request *tg.ChannelsEditPhotoRequest) error {
	p.editRequests = append(p.editRequests, request)

	return nil
}

func TestPicturesGoToTheBotAndTheCommunity(t *testing.T) {
	t.Parallel()

	api := new(picturingAPI)
	picture := store.Picture{Name: pictureName, Data: []byte("image")}

	var waits []time.Duration

	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(_ context.Context, wait time.Duration) error {
			waits = append(waits, wait)

			return nil
		},
	)

	botSet, botErr := account.SetBotPicture(t.Context(), "tgc_aaaaaa_bot", picture)
	communitySet, communityErr := account.SetCommunityPicture(t.Context(), 88, picture)

	wantUploads := []uploadCall{
		{name: pictureName, data: "image"}, {name: pictureName, data: "image"},
	}

	if botErr != nil || communityErr != nil || !botSet || !communitySet ||
		!slices.Equal(api.uploads, wantUploads) ||
		len(api.botRequests) != 1 || len(api.editRequests) != 1 {
		t.Fatalf(
			"set = %v, %v with errors %v, %v, uploads %+v, %d bot and %d Community requests",
			botSet, communitySet, botErr, communityErr, api.uploads,
			len(api.botRequests), len(api.editRequests),
		)
	}

	botRequest := api.botRequests[0]
	bot, hasBot := botRequest.GetBot()
	file, hasFile := botRequest.GetFile()

	wantBot := &tg.InputUser{UserID: 41, AccessHash: 42}
	wantBotFile := &tg.InputFile{ID: 1, Parts: 1, Name: pictureName, MD5Checksum: ""}

	if !hasBot || !hasFile || !reflect.DeepEqual(bot, wantBot) ||
		!reflect.DeepEqual(file, wantBotFile) {
		t.Fatalf("bot request = %+v, want bot %+v and file %+v", botRequest, wantBot, wantBotFile)
	}

	editRequest := api.editRequests[0]
	photo, isUploaded := editRequest.Photo.(*tg.InputChatUploadedPhoto)

	wantChannel := &tg.InputChannel{ChannelID: 88, AccessHash: 89}
	wantEditFile := &tg.InputFile{ID: 2, Parts: 1, Name: pictureName, MD5Checksum: ""}

	var uploadedFile tg.InputFileClass

	if isUploaded {
		uploadedFile, _ = photo.GetFile()
	}

	if !isUploaded || !reflect.DeepEqual(editRequest.Channel, wantChannel) ||
		!reflect.DeepEqual(uploadedFile, wantEditFile) {
		t.Fatalf(
			"Community request = %+v, want channel %+v and file %+v",
			editRequest, wantChannel, wantEditFile,
		)
	}
}

func TestPicturesAreKeptWhenTargetsHavePhotos(t *testing.T) {
	t.Parallel()

	api := new(picturingAPI)
	api.botPhoto = new(tg.UserProfilePhoto)
	api.communityPhoto = new(tg.ChatPhoto)

	var waits []time.Duration

	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(_ context.Context, wait time.Duration) error {
			waits = append(waits, wait)

			return nil
		},
	)
	picture := store.Picture{Name: "picture.jpg", Data: []byte("image")}

	botSet, botErr := account.SetBotPicture(t.Context(), "tgc_aaaaaa_bot", picture)
	communitySet, communityErr := account.SetCommunityPicture(t.Context(), 88, picture)

	if botErr != nil || communityErr != nil || botSet || communitySet ||
		len(api.uploads) != 0 || len(api.botRequests) != 0 || len(api.editRequests) != 0 {
		t.Fatalf(
			"set = %v, %v with errors %v, %v and uploads %+v, want none",
			botSet, communitySet, botErr, communityErr, api.uploads,
		)
	}
}

func TestBotPictureWaitsOnFloodWaitAndRepeatsWithoutUploadingAgain(t *testing.T) {
	t.Parallel()

	api := new(picturingAPI)
	api.botFloods = 1

	var waits []time.Duration

	account := newTelegramAccount(
		api,
		func(context.Context, UI) (int64, error) { return 0, nil },
		func(string) {},
		func(_ context.Context, wait time.Duration) error {
			waits = append(waits, wait)

			return nil
		},
	)

	set, err := account.SetBotPicture(
		t.Context(), "tgc_aaaaaa_bot", store.Picture{Name: pictureName, Data: []byte("image")},
	)

	if err != nil || !set || len(api.botRequests) != 2 || len(api.uploads) != 1 || len(waits) != 1 {
		t.Fatalf(
			"SetBotPicture() = %v, %v after %d requests, %d uploads and %d waits, want one repeat",
			set, err, len(api.botRequests), len(api.uploads), len(waits),
		)
	}
}
