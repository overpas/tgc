//go:build !standin

package provision

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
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

	groupID, groupErr := account.CreateGroup(t.Context(), "tgc", "about", false)
	communityID, communityErr := account.CreateCommunity(
		t.Context(), "Claude Code", Peer{Kind: PeerGroup, ID: groupID, UserName: ""},
	)

	if groupErr != nil || groupID != 77 || api.groupCalls != 2 {
		t.Fatalf("CreateGroup() = %d, %v after %d calls", groupID, groupErr, api.groupCalls)
	}

	if communityErr != nil || communityID != 88 || api.communityCalls != 3 {
		t.Fatalf(
			"CreateCommunity() = %d, %v after %d calls", communityID, communityErr, api.communityCalls,
		)
	}

	if len(waits) != 3 || waits[0] != 7*time.Second {
		t.Fatalf("waits = %v, want three waits of 7s", waits)
	}

	if len(messages) != 3 || !strings.Contains(messages[0], "6s") {
		t.Fatalf("messages = %v, want a message with the wait for each wait", messages)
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
