package provision

import (
	"context"
	"fmt"

	"github.com/overpas/tgc/internal/store"
)

type GroupMaker interface {
	CreateGroup(ctx context.Context, title, about string, forum bool) (Group, error)
	AddBot(ctx context.Context, group Group, botUserName string, admin bool) error
}

type GroupSpec struct {
	Title    string
	About    string
	Forum    bool
	BotAdmin bool
}

func GroupOf(group store.Group) Group {
	return Group{ChannelID: group.ChannelID, AccessHash: group.AccessHash}
}

func CommunityOf(state store.State) Community {
	return Community{ChannelID: state.CommunityChannelID, AccessHash: state.CommunityAccessHash}
}

func EnsureGroup(
	ctx context.Context,
	maker GroupMaker,
	group store.Group,
	spec GroupSpec,
	botUserName string,
	save func(store.Group) error,
) (store.Group, error) {
	if group.ChannelID == 0 {
		created, err := maker.CreateGroup(ctx, spec.Title, spec.About, spec.Forum)
		if err != nil {
			return group, fmt.Errorf("make the group: %w", err)
		}

		group = store.Group{
			ChannelID: created.ChannelID, AccessHash: created.AccessHash, BotAdded: false,
		}

		err = save(group)
		if err != nil {
			return group, err
		}
	}

	if group.BotAdded {
		return group, nil
	}

	err := maker.AddBot(ctx, GroupOf(group), botUserName, spec.BotAdmin)
	if err != nil {
		return group, fmt.Errorf("add the bot to the group: %w", err)
	}

	group.BotAdded = true

	return group, save(group)
}
