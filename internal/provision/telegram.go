//go:build !standin

package provision

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/overpas/tgc/internal/secret"
)

const (
	unauthorizedCode  = 401
	passwordTries     = 2
	passwordRetryWait = time.Second
)

type groupAPI interface {
	CreateChannel(
		ctx context.Context, request *tg.ChannelsCreateChannelRequest,
	) ([]tg.ChatClass, error)
	InviteToChannel(ctx context.Context, request *tg.ChannelsInviteToChannelRequest) error
	EditAdmin(ctx context.Context, request *tg.ChannelsEditAdminRequest) error
}

type communityAPI interface {
	CreateCommunity(
		ctx context.Context, request *tg.CommunitiesCreateRequest,
	) ([]tg.ChatClass, error)
	JoinedCommunities(ctx context.Context) ([]tg.ChatClass, error)
	TogglePeerLink(ctx context.Context, request *tg.CommunitiesTogglePeerLinkRequest) error
}

type directAPI interface {
	HasPassword(ctx context.Context) (bool, error)
	LogOut(ctx context.Context) error
	ResolveUsername(
		ctx context.Context, request *tg.ContactsResolveUsernameRequest,
	) ([]tg.UserClass, error)
	History(ctx context.Context, request *tg.MessagesGetHistoryRequest) ([]tg.MessageClass, error)
	SendMessage(ctx context.Context, request *tg.MessagesSendMessageRequest) error
}

type rawAPI interface {
	groupAPI
	communityAPI
	directAPI
}

type telegramAccount struct {
	api         rawAPI
	login       func(ctx context.Context, ui UI) (int64, error)
	notify      func(message string)
	sleep       func(ctx context.Context, wait time.Duration) error
	groups      map[int64]*tg.Channel
	communities map[int64]*tg.Community
	bots        map[string]*tg.User
}

func newTelegramAccount(
	api rawAPI,
	login func(ctx context.Context, ui UI) (int64, error),
	notify func(message string),
	sleep func(ctx context.Context, wait time.Duration) error,
) *telegramAccount {
	return &telegramAccount{
		api:         api,
		login:       login,
		notify:      notify,
		sleep:       sleep,
		groups:      map[int64]*tg.Channel{},
		communities: map[int64]*tg.Community{},
		bots:        map[string]*tg.User{},
	}
}

type keychainStorage struct{}

func (keychainStorage) LoadSession(context.Context) ([]byte, error) {
	data, found, err := secret.Get(secret.AccountSession)
	if err != nil {
		return nil, fmt.Errorf("load the account sign-in: %w", err)
	}

	if !found {
		return nil, session.ErrNotFound
	}

	return data, nil
}

func (keychainStorage) StoreSession(_ context.Context, data []byte) error {
	err := secret.Set(secret.AccountSession, data)
	if err != nil {
		return fmt.Errorf("store the account sign-in: %w", err)
	}

	return nil
}

func Run(
	ctx context.Context, options Options, work func(ctx context.Context, account Account) error,
) error {
	dispatcher := tg.NewUpdateDispatcher()
	loggedIn := qrlogin.OnLoginToken(dispatcher)

	var clientOptions telegram.Options

	clientOptions.UpdateHandler = dispatcher
	clientOptions.SessionStorage = keychainStorage{}
	clientOptions.Device.DeviceModel = "tgc"
	clientOptions.Device.SystemVersion = "macOS"
	clientOptions.Device.AppVersion = "tgc"

	client := telegram.NewClient(options.APIID, options.APIHash, clientOptions)

	err := client.Run(ctx, func(ctx context.Context) error {
		login := func(ctx context.Context, prompts UI) (int64, error) {
			return signIn(ctx, client, options, loggedIn, prompts)
		}

		api := clientAPI{client: client.API()}

		return work(ctx, newTelegramAccount(api, login, options.Notify, pause))
	})
	if err != nil {
		return fmt.Errorf("run the account connection: %w", err)
	}

	return nil
}

func signIn(
	ctx context.Context,
	client *telegram.Client,
	options Options,
	loggedIn qrlogin.LoggedIn,
	prompts UI,
) (int64, error) {
	status, err := client.Auth().Status(ctx)
	if err != nil {
		return 0, fmt.Errorf("check the sign-in: %w", err)
	}

	if status.Authorized {
		return status.User.ID, nil
	}

	var qrOptions qrlogin.Options

	qrOptions.Migrate = client.MigrateTo
	qrOptions.Password = func(context.Context) (string, error) { return prompts.Password() }

	flow := qrlogin.NewQR(client.API(), options.APIID, options.APIHash, qrOptions)

	_, err = flow.Auth(ctx, loggedIn, func(_ context.Context, token qrlogin.Token) error {
		return prompts.ShowQR(token.URL())
	})

	for try := 0; try < passwordTries && errors.Is(err, auth.ErrPasswordInvalid); try++ {
		err = pause(ctx, passwordRetryWait)
		if err != nil {
			return 0, err
		}

		password, passwordErr := prompts.Password()
		if passwordErr != nil {
			return 0, passwordErr
		}

		_, err = client.Auth().Password(ctx, password)
	}

	if errors.Is(err, auth.ErrPasswordInvalid) {
		return 0, ErrWrongPassword
	}

	if err != nil {
		return 0, fmt.Errorf("sign in with the QR code: %w", err)
	}

	self, err := client.Self(ctx)
	if err != nil {
		return 0, fmt.Errorf("read the signed-in account: %w", err)
	}

	return self.ID, nil
}

func pause(ctx context.Context, wait time.Duration) error {
	select {
	case <-time.After(wait):
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait: %w", ctx.Err())
	}
}

func randomID() int64 {
	var raw [8]byte

	_, _ = rand.Read(raw[:])

	return int64(binary.LittleEndian.Uint64(raw[:]) >> 1)
}

func (a *telegramAccount) SignIn(ctx context.Context, prompts UI) (int64, error) {
	ownerID, err := a.login(ctx, prompts)
	if err != nil {
		return 0, err
	}

	hasPassword, err := a.api.HasPassword(ctx)
	if err != nil {
		return 0, fmt.Errorf("check the two-step password: %w", err)
	}

	if !hasPassword {
		_ = a.SignOut(ctx)

		return 0, ErrNoTwoStep
	}

	return ownerID, nil
}

func (a *telegramAccount) SignOut(ctx context.Context) error {
	err := a.api.LogOut(ctx)
	if err != nil && !tgerr.IsCode(err, unauthorizedCode) {
		return fmt.Errorf("sign out: %w", err)
	}

	return nil
}

func (a *telegramAccount) EnsureBot(ctx context.Context, userName string) (Bot, error) {
	father, err := a.father(ctx)
	if err != nil {
		return Bot{}, err
	}

	var bot Bot
	if userName == "" {
		bot, err = a.newBot(ctx, father)
	} else {
		bot, err = a.existingBot(ctx, father, userName)
	}

	if err != nil {
		return Bot{}, err
	}

	user, err := a.botUser(ctx, bot.UserName)
	if err != nil {
		return Bot{}, err
	}

	bot.ID = user.ID

	return bot, nil
}

func (a *telegramAccount) FindCommunity(
	ctx context.Context, title string,
) (int64, bool, error) {
	joined, err := a.joined(ctx)
	if err != nil {
		return 0, false, err
	}

	for _, community := range joined {
		if community.Creator && community.Title == title {
			a.communities[community.ID] = community

			return community.ID, true, nil
		}
	}

	return 0, false, nil
}

func (a *telegramAccount) CreateGroup(
	ctx context.Context, title, about string, forum bool,
) (int64, error) {
	var request tg.ChannelsCreateChannelRequest

	request.Megagroup = true
	request.Forum = forum
	request.Title = title
	request.About = about

	var chats []tg.ChatClass

	err := a.retry(ctx, func() error {
		var callErr error

		chats, callErr = a.api.CreateChannel(ctx, &request)
		if callErr != nil {
			return fmt.Errorf("create the channel: %w", callErr)
		}

		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("create the group %q: %w", title, err)
	}

	for _, chat := range chats {
		channel, ok := chat.(*tg.Channel)
		if ok {
			a.groups[channel.ID] = channel

			return channel.ID, nil
		}
	}

	return 0, fmt.Errorf("%w: the answer has no group", ErrNotFound)
}

func (a *telegramAccount) AddBot(
	ctx context.Context, groupID int64, bot Bot, admin bool,
) error {
	group, found := a.groups[groupID]
	if !found {
		return fmt.Errorf("%w: the group %d", ErrNotFound, groupID)
	}

	user, err := a.botUser(ctx, bot.UserName)
	if err != nil {
		return err
	}

	channel := &tg.InputChannel{ChannelID: group.ID, AccessHash: group.AccessHash}
	input := &tg.InputUser{UserID: user.ID, AccessHash: user.AccessHash}

	var invite tg.ChannelsInviteToChannelRequest

	invite.Channel = channel
	invite.Users = []tg.InputUserClass{input}

	err = a.retry(ctx, func() error {
		callErr := a.api.InviteToChannel(ctx, &invite)
		if callErr != nil {
			return fmt.Errorf("invite: %w", callErr)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("add the bot to the group: %w", err)
	}

	if !admin {
		return nil
	}

	return a.promote(ctx, channel, input)
}

func (a *telegramAccount) CreateCommunity(
	ctx context.Context, title string, first Peer,
) (int64, error) {
	var request tg.CommunitiesCreateRequest

	request.Title = title

	err := a.withPeer(first, func(input tg.InputPeerClass) { request.Peer = input })
	if err != nil {
		return 0, err
	}

	var chats []tg.ChatClass

	err = a.retry(ctx, func() error {
		var callErr error

		chats, callErr = a.api.CreateCommunity(ctx, &request)
		if callErr != nil {
			return fmt.Errorf("create the Community: %w", callErr)
		}

		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("create the Community: %w", err)
	}

	for _, chat := range chats {
		community, ok := chat.(*tg.Community)
		if ok {
			a.communities[community.ID] = community

			return community.ID, nil
		}
	}

	return 0, fmt.Errorf("%w: the answer has no Community", ErrNotFound)
}

func (a *telegramAccount) Link(ctx context.Context, communityID int64, peer Peer) error {
	community, err := a.community(ctx, communityID)
	if err != nil {
		return err
	}

	var request tg.CommunitiesTogglePeerLinkRequest

	err = a.withPeer(peer, func(input tg.InputPeerClass) { request.Peer = input })
	if err != nil {
		return err
	}

	request.Community = &tg.InputChannel{
		ChannelID: community.ID, AccessHash: community.AccessHash,
	}

	err = a.retry(ctx, func() error {
		callErr := a.api.TogglePeerLink(ctx, &request)
		if callErr != nil {
			return fmt.Errorf("toggle the link: %w", callErr)
		}

		return nil
	})
	if err == nil {
		return nil
	}

	request.Visible = true

	err = a.retry(ctx, func() error {
		callErr := a.api.TogglePeerLink(ctx, &request)
		if callErr != nil {
			return fmt.Errorf("toggle the link: %w", callErr)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("link the chat into the Community: %w", err)
	}

	return nil
}

func (a *telegramAccount) botUser(ctx context.Context, userName string) (*tg.User, error) {
	if user, cached := a.bots[userName]; cached {
		return user, nil
	}

	var request tg.ContactsResolveUsernameRequest

	request.Username = userName

	users, err := a.api.ResolveUsername(ctx, &request)
	if err != nil {
		return nil, fmt.Errorf("find the bot: %w", err)
	}

	for _, item := range users {
		user, ok := item.(*tg.User)
		if ok && user.Bot {
			a.bots[userName] = user

			return user, nil
		}
	}

	return nil, fmt.Errorf("%w: the bot %s", ErrNotFound, userName)
}

func (a *telegramAccount) joined(ctx context.Context) ([]*tg.Community, error) {
	chats, err := a.api.JoinedCommunities(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the Communities of the account: %w", err)
	}

	communities := make([]*tg.Community, 0, len(chats))

	for _, chat := range chats {
		community, ok := chat.(*tg.Community)
		if ok {
			communities = append(communities, community)
		}
	}

	return communities, nil
}

func (a *telegramAccount) withPeer(peer Peer, use func(input tg.InputPeerClass)) error {
	if peer.Kind == PeerGroup {
		group, found := a.groups[peer.ID]
		if !found {
			return fmt.Errorf("%w: the group %d", ErrNotFound, peer.ID)
		}

		use(&tg.InputPeerChannel{ChannelID: group.ID, AccessHash: group.AccessHash})

		return nil
	}

	for _, user := range a.bots {
		if user.ID == peer.ID {
			use(&tg.InputPeerUser{UserID: user.ID, AccessHash: user.AccessHash})

			return nil
		}
	}

	return fmt.Errorf("%w: the bot %d", ErrNotFound, peer.ID)
}

func (a *telegramAccount) community(ctx context.Context, communityID int64) (*tg.Community, error) {
	if community, cached := a.communities[communityID]; cached {
		return community, nil
	}

	joined, err := a.joined(ctx)
	if err != nil {
		return nil, err
	}

	for _, community := range joined {
		a.communities[community.ID] = community
	}

	community, found := a.communities[communityID]
	if !found {
		return nil, fmt.Errorf("%w: the Community %d", ErrNotFound, communityID)
	}

	return community, nil
}

func (a *telegramAccount) promote(
	ctx context.Context, channel *tg.InputChannel, input *tg.InputUser,
) error {
	var rights tg.ChatAdminRights

	rights.ChangeInfo = true
	rights.DeleteMessages = true
	rights.PinMessages = true
	rights.InviteUsers = true
	rights.ManageTopics = true
	rights.Other = true

	var promote tg.ChannelsEditAdminRequest

	promote.Channel = channel
	promote.UserID = input
	promote.AdminRights = rights
	promote.Rank = "bridge"

	err := a.retry(ctx, func() error {
		callErr := a.api.EditAdmin(ctx, &promote)
		if callErr != nil {
			return fmt.Errorf("edit the admin: %w", callErr)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("make the bot an admin of the group: %w", err)
	}

	return nil
}
