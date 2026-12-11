//go:build !standin

package provision

import (
	"context"
	"fmt"

	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
)

type clientAPI struct {
	client *tg.Client
}

func chatsOf(updates tg.UpdatesClass) []tg.ChatClass {
	switch value := updates.(type) {
	case *tg.Updates:
		return value.Chats
	case *tg.UpdatesCombined:
		return value.Chats
	}

	return nil
}

func (c clientAPI) CreateChannel(
	ctx context.Context, request *tg.ChannelsCreateChannelRequest,
) ([]tg.ChatClass, error) {
	updates, err := c.client.ChannelsCreateChannel(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("channels.createChannel: %w", err)
	}

	return chatsOf(updates), nil
}

func (c clientAPI) DeleteChannel(ctx context.Context, channel tg.InputChannelClass) error {
	_, err := c.client.ChannelsDeleteChannel(ctx, channel)
	if err != nil {
		return fmt.Errorf("channels.deleteChannel: %w", err)
	}

	return nil
}

func (c clientAPI) InviteToChannel(
	ctx context.Context, request *tg.ChannelsInviteToChannelRequest,
) error {
	_, err := c.client.ChannelsInviteToChannel(ctx, request)
	if err != nil {
		return fmt.Errorf("channels.inviteToChannel: %w", err)
	}

	return nil
}

func (c clientAPI) EditAdmin(ctx context.Context, request *tg.ChannelsEditAdminRequest) error {
	_, err := c.client.ChannelsEditAdmin(ctx, request)
	if err != nil {
		return fmt.Errorf("channels.editAdmin: %w", err)
	}

	return nil
}

func (c clientAPI) CreateCommunity(
	ctx context.Context, request *tg.CommunitiesCreateRequest,
) ([]tg.ChatClass, error) {
	updates, err := c.client.CommunitiesCreate(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("communities.create: %w", err)
	}

	return chatsOf(updates), nil
}

func (c clientAPI) JoinedCommunities(ctx context.Context) ([]tg.ChatClass, error) {
	result, err := c.client.CommunitiesGetJoinedCommunities(ctx)
	if err != nil {
		return nil, fmt.Errorf("communities.getJoinedCommunities: %w", err)
	}

	switch value := result.(type) {
	case *tg.MessagesChats:
		return value.Chats, nil
	case *tg.MessagesChatsSlice:
		return value.Chats, nil
	}

	return nil, nil
}

func (c clientAPI) FullChannel(
	ctx context.Context, channel tg.InputChannelClass,
) (*tg.MessagesChatFull, error) {
	full, err := c.client.ChannelsGetFullChannel(ctx, channel)
	if err != nil {
		return nil, fmt.Errorf("channels.getFullChannel: %w", err)
	}

	return full, nil
}

func (c clientAPI) TogglePeerLink(
	ctx context.Context, request *tg.CommunitiesTogglePeerLinkRequest,
) error {
	_, err := c.client.CommunitiesTogglePeerLink(ctx, request)
	if err != nil {
		return fmt.Errorf("communities.togglePeerLink: %w", err)
	}

	return nil
}

func (c clientAPI) HasPassword(ctx context.Context) (bool, error) {
	password, err := c.client.AccountGetPassword(ctx)
	if err != nil {
		return false, fmt.Errorf("account.getPassword: %w", err)
	}

	return password.HasPassword, nil
}

func (c clientAPI) LogOut(ctx context.Context) error {
	_, err := c.client.AuthLogOut(ctx)
	if err != nil {
		return fmt.Errorf("auth.logOut: %w", err)
	}

	return nil
}

func (c clientAPI) ResolveUsername(
	ctx context.Context, request *tg.ContactsResolveUsernameRequest,
) ([]tg.UserClass, error) {
	resolved, err := c.client.ContactsResolveUsername(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("contacts.resolveUsername: %w", err)
	}

	return resolved.Users, nil
}

func (c clientAPI) History(
	ctx context.Context, request *tg.MessagesGetHistoryRequest,
) ([]tg.MessageClass, error) {
	history, err := c.client.MessagesGetHistory(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("messages.getHistory: %w", err)
	}

	switch value := history.(type) {
	case *tg.MessagesMessages:
		return value.Messages, nil
	case *tg.MessagesMessagesSlice:
		return value.Messages, nil
	}

	return nil, nil
}

func (c clientAPI) SendMessage(
	ctx context.Context, request *tg.MessagesSendMessageRequest,
) ([]tg.UpdateClass, error) {
	updates, err := c.client.MessagesSendMessage(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("messages.sendMessage: %w", err)
	}

	switch value := updates.(type) {
	case *tg.Updates:
		return value.Updates, nil
	case *tg.UpdatesCombined:
		return value.Updates, nil
	}

	return nil, nil
}

func (c clientAPI) UploadProfilePhoto(
	ctx context.Context, bot *tg.InputUser, name string, data []byte,
) error {
	file, err := uploader.NewUploader(c.client).FromBytes(ctx, name, data)
	if err != nil {
		return fmt.Errorf("upload.saveFilePart: %w", err)
	}

	var request tg.PhotosUploadProfilePhotoRequest

	request.SetBot(bot)
	request.SetFile(file)

	_, err = c.client.PhotosUploadProfilePhoto(ctx, &request)
	if err != nil {
		return fmt.Errorf("photos.uploadProfilePhoto: %w", err)
	}

	return nil
}

func (c clientAPI) EditPhoto(
	ctx context.Context, channel *tg.InputChannel, name string, data []byte,
) error {
	file, err := uploader.NewUploader(c.client).FromBytes(ctx, name, data)
	if err != nil {
		return fmt.Errorf("upload.saveFilePart: %w", err)
	}

	var uploaded tg.InputChatUploadedPhoto

	uploaded.SetFile(file)

	var request tg.ChannelsEditPhotoRequest

	request.Channel = channel
	request.Photo = &uploaded

	_, err = c.client.ChannelsEditPhoto(ctx, &request)
	if err != nil {
		return fmt.Errorf("channels.editPhoto: %w", err)
	}

	return nil
}
