//go:build !standin

package provision

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

const (
	unauthorizedCode  = 401
	passwordTries     = 2
	passwordRetryWait = time.Second
	serverErrorCode   = 500
	serverTries       = 3
	serverRetryWait   = 5 * time.Second
)

type groupAPI interface {
	CreateChannel(
		ctx context.Context, request *tg.ChannelsCreateChannelRequest,
	) ([]tg.ChatClass, error)
	InviteToChannel(ctx context.Context, request *tg.ChannelsInviteToChannelRequest) error
	EditAdmin(ctx context.Context, request *tg.ChannelsEditAdminRequest) error
	DeleteChannel(ctx context.Context, channel tg.InputChannelClass) error
}

type communityAPI interface {
	CreateCommunity(
		ctx context.Context, request *tg.CommunitiesCreateRequest,
	) ([]tg.ChatClass, error)
	JoinedCommunities(ctx context.Context) ([]tg.ChatClass, error)
	TogglePeerLink(ctx context.Context, request *tg.CommunitiesTogglePeerLinkRequest) error
	FullChannel(ctx context.Context, channel tg.InputChannelClass) (*tg.MessagesChatFull, error)
}

type directAPI interface {
	HasPassword(ctx context.Context) (bool, error)
	LogOut(ctx context.Context) error
	ResolveUsername(
		ctx context.Context, request *tg.ContactsResolveUsernameRequest,
	) ([]tg.UserClass, error)
	History(ctx context.Context, request *tg.MessagesGetHistoryRequest) ([]tg.MessageClass, error)
	SendMessage(
		ctx context.Context, request *tg.MessagesSendMessageRequest,
	) ([]tg.UpdateClass, error)
}

type uploadedFile struct {
	input tg.InputFileClass
}

type photoAPI interface {
	UploadFile(ctx context.Context, name string, data []byte) (uploadedFile, error)
	UploadProfilePhoto(ctx context.Context, request *tg.PhotosUploadProfilePhotoRequest) error
	EditPhoto(ctx context.Context, request *tg.ChannelsEditPhotoRequest) error
}

type rawAPI interface {
	groupAPI
	communityAPI
	directAPI
	photoAPI
}

type telegramAccount struct {
	api         rawAPI
	login       func(ctx context.Context, ui UI) (int64, error)
	notify      func(message string)
	sleep       func(ctx context.Context, wait time.Duration) error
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
		communities: map[int64]*tg.Community{},
		bots:        map[string]*tg.User{},
	}
}

type signInStore interface {
	Get(name string) ([]byte, bool, error)
	Set(name string, value []byte) error
}

type secretStorage struct {
	store  signInStore
	signIn []byte
}

func (storage *secretStorage) LoadSession(context.Context) ([]byte, error) {
	if storage.signIn != nil {
		return slices.Clone(storage.signIn), nil
	}

	data, found, err := storage.store.Get(secret.AccountSession)
	if err != nil {
		return nil, fmt.Errorf("load the account sign-in: %w", err)
	}

	if !found {
		return nil, session.ErrNotFound
	}

	return data, nil
}

func (storage *secretStorage) StoreSession(_ context.Context, data []byte) error {
	err := storage.store.Set(secret.AccountSession, data)
	if err != nil {
		return fmt.Errorf("store the account sign-in: %w", err)
	}

	if storage.signIn != nil {
		storage.signIn = slices.Clone(data)
	}

	return nil
}

func Run(
	ctx context.Context,
	secrets *secret.Store,
	options Options,
	work func(ctx context.Context, account Account) error,
) error {
	var clientOptions telegram.Options

	clientOptions.SessionStorage = &secretStorage{store: secrets, signIn: options.KnownSignIn}

	return connect(ctx, options, clientOptions, work)
}

func connect(
	ctx context.Context,
	options Options,
	clientOptions telegram.Options,
	work func(ctx context.Context, account Account) error,
) error {
	dispatcher := tg.NewUpdateDispatcher()
	loggedIn := qrlogin.OnLoginToken(dispatcher)

	clientOptions.UpdateHandler = dispatcher
	clientOptions.NoUpdates = options.NoUpdates
	clientOptions.Device.DeviceModel = "tgc"
	clientOptions.Device.SystemVersion = deviceSystem
	clientOptions.Device.AppVersion = "tgc"

	if options.AnswerWait > 0 {
		clientOptions.Middlewares = []telegram.Middleware{answerWithin(options.AnswerWait)}
		clientOptions.ExchangeTimeout = options.AnswerWait
		clientOptions.DialTimeout = options.AnswerWait
	}

	client := telegram.NewClient(options.APIID, options.APIHash, clientOptions)

	connected, stop := context.WithCancelCause(ctx)
	defer stop(nil)

	inTime := silenceAfter(options.AnswerWait, stop)

	err := client.Run(connected, func(ctx context.Context) error {
		if !inTime() {
			return context.Cause(connected)
		}

		login := func(ctx context.Context, prompts UI) (int64, error) {
			return signIn(ctx, client, options, loggedIn, prompts)
		}

		api := clientAPI{client: client.API()}

		return work(ctx, newTelegramAccount(api, login, options.Notify, pause))
	})

	inTime()

	silence := context.Cause(connected)
	if errors.Is(silence, ErrNoAnswer) {
		err = silence
	}

	if err != nil {
		return fmt.Errorf("run the account connection: %w", endedSignIn(err))
	}

	return nil
}

func silenceAfter(wait time.Duration, stop context.CancelCauseFunc) func() bool {
	if wait == 0 {
		return func() bool { return true }
	}

	timer := time.AfterFunc(wait, func() { stop(noAnswer(wait)) })

	return timer.Stop
}

func answerWithin(wait time.Duration) telegram.MiddlewareFunc {
	return func(next tg.Invoker) telegram.InvokeFunc {
		return func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
			bounded, cancel := context.WithTimeoutCause(ctx, wait, noAnswer(wait))
			defer cancel()

			err := next.Invoke(bounded, input, output)
			if err == nil {
				return nil
			}

			if ctx.Err() == nil && bounded.Err() != nil {
				return context.Cause(bounded)
			}

			return fmt.Errorf("call telegram: %w", err)
		}
	}
}

func endedSignIn(err error) error {
	if tgerr.IsCode(err, unauthorizedCode) {
		return fmt.Errorf("%w: %w", ErrSignInEnded, err)
	}

	return err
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
		return 0, errWrongPassword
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

	return bot, nil
}

func (a *telegramAccount) FindCommunity(
	ctx context.Context, title string,
) (Community, bool, error) {
	joined, err := a.joined(ctx)
	if err != nil {
		return Community{ChannelID: 0, AccessHash: 0}, false, err
	}

	for _, community := range joined {
		if community.Creator && community.Title == title {
			a.communities[community.ID] = community

			return Community{ChannelID: community.ID, AccessHash: community.AccessHash}, true, nil
		}
	}

	return Community{ChannelID: 0, AccessHash: 0}, false, nil
}

func (a *telegramAccount) CreateGroup(
	ctx context.Context, title, about string, forum bool,
) (Group, error) {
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
		return Group{}, fmt.Errorf("create the group %q: %w", title, err)
	}

	for _, chat := range chats {
		channel, ok := chat.(*tg.Channel)
		if ok {
			return Group{ChannelID: channel.ID, AccessHash: channel.AccessHash}, nil
		}
	}

	return Group{}, fmt.Errorf("%w: the answer has no group", errNotFound)
}

func (a *telegramAccount) AddBot(
	ctx context.Context, group Group, botUserName string, admin bool,
) error {
	user, err := a.botUser(ctx, botUserName)
	if err != nil {
		return err
	}

	channel := &tg.InputChannel{ChannelID: group.ChannelID, AccessHash: group.AccessHash}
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

func (a *telegramAccount) SetBotPicture(
	ctx context.Context, userName string, picture store.Picture,
) (bool, error) {
	user, err := a.botUser(ctx, userName)
	if err != nil {
		return false, err
	}

	_, hasPhoto := user.Photo.(*tg.UserProfilePhoto)
	if hasPhoto {
		return false, nil
	}

	file, err := a.api.UploadFile(ctx, picture.Name, picture.Data)
	if err != nil {
		return false, fmt.Errorf("upload the picture of the bot: %w", err)
	}

	var request tg.PhotosUploadProfilePhotoRequest

	request.SetBot(&tg.InputUser{UserID: user.ID, AccessHash: user.AccessHash})
	request.SetFile(file.input)

	err = a.retry(ctx, func() error {
		return a.api.UploadProfilePhoto(ctx, &request)
	})
	if err != nil {
		return false, fmt.Errorf("set the picture of the bot: %w", err)
	}

	return true, nil
}

func (a *telegramAccount) SetCommunityPicture(
	ctx context.Context, communityID int64, picture store.Picture,
) (bool, error) {
	community, err := a.community(ctx, communityID)
	if err != nil {
		return false, err
	}

	_, hasPhoto := community.Photo.(*tg.ChatPhoto)
	if hasPhoto {
		return false, nil
	}

	file, err := a.api.UploadFile(ctx, picture.Name, picture.Data)
	if err != nil {
		return false, fmt.Errorf("upload the picture of the Community: %w", err)
	}

	var uploaded tg.InputChatUploadedPhoto

	uploaded.SetFile(file.input)

	var request tg.ChannelsEditPhotoRequest

	request.Channel = &tg.InputChannel{ChannelID: community.ID, AccessHash: community.AccessHash}
	request.Photo = &uploaded

	err = a.retry(ctx, func() error {
		return a.api.EditPhoto(ctx, &request)
	})
	if err != nil {
		return false, fmt.Errorf("set the picture of the Community: %w", err)
	}

	return true, nil
}

func (a *telegramAccount) CreateCommunity(
	ctx context.Context, title string, first Peer,
) (Community, error) {
	var (
		request tg.CommunitiesCreateRequest
		none    Community
	)

	request.Title = title

	err := a.withPeer(ctx, first, func(input tg.InputPeerClass) { request.Peer = input })
	if err != nil {
		return none, err
	}

	var chats []tg.ChatClass

	for try := 1; ; try++ {
		err = a.retry(ctx, func() error {
			var callErr error

			chats, callErr = a.api.CreateCommunity(ctx, &request)
			if callErr != nil {
				return fmt.Errorf("create the Community: %w", callErr)
			}

			return nil
		})
		if !serverFailed(err) || try == serverTries {
			break
		}

		a.notify(fmt.Sprintf(
			"Telegram could not make the Community. tgc waits %v and tries again.", serverRetryWait,
		))

		err = a.sleep(ctx, serverRetryWait)
		if err != nil {
			return none, err
		}

		made, found, findErr := a.FindCommunity(ctx, title)
		if findErr != nil || found {
			return made, findErr
		}
	}

	if err != nil {
		return none, fmt.Errorf("create the Community: %w", err)
	}

	for _, chat := range chats {
		community, ok := chat.(*tg.Community)
		if ok {
			a.communities[community.ID] = community

			return Community{ChannelID: community.ID, AccessHash: community.AccessHash}, nil
		}
	}

	return none, fmt.Errorf("%w: the answer has no Community", errNotFound)
}

func (a *telegramAccount) Link(ctx context.Context, communityID int64, peer Peer) error {
	community, err := a.community(ctx, communityID)
	if err != nil {
		return err
	}

	var request tg.CommunitiesTogglePeerLinkRequest

	err = a.withPeer(ctx, peer, func(input tg.InputPeerClass) { request.Peer = input })
	if err != nil {
		return err
	}

	request.Community = &tg.InputChannel{
		ChannelID: community.ID, AccessHash: community.AccessHash,
	}

	err = a.toggleLink(ctx, &request)
	if err == nil {
		return nil
	}

	request.Visible = true

	err = a.toggleLink(ctx, &request)
	if err != nil {
		return fmt.Errorf("link the chat into the Community: %w", err)
	}

	return nil
}

func (a *telegramAccount) PostToTopic(
	ctx context.Context, group Group, threadID int64, text string,
) (int64, error) {
	var reply tg.InputReplyToMessage

	reply.ReplyToMsgID = int(threadID)
	reply.SetTopMsgID(int(threadID))

	var send tg.MessagesSendMessageRequest

	send.Peer = &tg.InputPeerChannel{ChannelID: group.ChannelID, AccessHash: group.AccessHash}
	send.Message = text
	send.RandomID = randomID()
	send.SetReplyTo(&reply)

	var updates []tg.UpdateClass

	err := a.retry(ctx, func() error {
		var callErr error

		updates, callErr = a.api.SendMessage(ctx, &send)
		if callErr != nil {
			return fmt.Errorf("send the message: %w", callErr)
		}

		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("post to the topic: %w", err)
	}

	messageID, found := postedMessageID(updates, send.RandomID)
	if !found {
		return 0, fmt.Errorf("%w: the answer has no message id", errNotFound)
	}

	return messageID, nil
}

func (a *telegramAccount) DeleteGroup(ctx context.Context, group Group, community Community) error {
	err := a.unlink(ctx, community, GroupPeer(group))
	if err != nil {
		return err
	}

	return a.deleteChannel(ctx, &tg.InputChannel{
		ChannelID: group.ChannelID, AccessHash: group.AccessHash,
	})
}

func (a *telegramAccount) DeleteCommunity(ctx context.Context, known Community) error {
	community, err := a.resolve(ctx, known)
	if errors.Is(err, errNotFound) {
		return nil
	}

	if err != nil {
		return err
	}

	unlinkErr := a.unlinkAll(ctx, community)

	err = a.deleteChannel(ctx, &tg.InputChannel{
		ChannelID: community.ID, AccessHash: community.AccessHash,
	})
	if err != nil {
		return errors.Join(err, unlinkErr)
	}

	_, err = a.fullCommunity(ctx, community)
	if chatGone(err) {
		delete(a.communities, community.ID)

		return nil
	}

	if err != nil {
		return fmt.Errorf("check the deletion of the Community: %w", err)
	}

	return errors.Join(errCommunityKept, unlinkErr)
}

func (a *telegramAccount) deleteChannel(ctx context.Context, channel *tg.InputChannel) error {
	err := a.retry(ctx, func() error {
		callErr := a.api.DeleteChannel(ctx, channel)
		if callErr != nil {
			return fmt.Errorf("delete the chat: %w", callErr)
		}

		return nil
	})
	if chatGone(err) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("delete the chat %d: %w", channel.ChannelID, err)
	}

	return nil
}

func (a *telegramAccount) toggleLink(
	ctx context.Context, request *tg.CommunitiesTogglePeerLinkRequest,
) error {
	err := a.retry(ctx, func() error { return a.api.TogglePeerLink(ctx, request) })
	if tgerr.Is(err, "PEER_LINK_NOT_MODIFIED") {
		return nil
	}

	if err != nil {
		return fmt.Errorf("toggle the link: %w", err)
	}

	return nil
}

func (a *telegramAccount) unlink(ctx context.Context, known Community, peer Peer) error {
	if known.ChannelID == 0 {
		return nil
	}

	community, err := a.resolve(ctx, known)
	if errors.Is(err, errNotFound) {
		return nil
	}

	if err != nil {
		return err
	}

	var input tg.InputPeerClass

	err = a.withPeer(ctx, peer, func(found tg.InputPeerClass) { input = found })
	if err != nil {
		return err
	}

	return a.unlinkPeer(ctx, community, input)
}

func (a *telegramAccount) unlinkAll(ctx context.Context, community *tg.Community) error {
	full, err := a.fullCommunity(ctx, community)
	if err != nil {
		return fmt.Errorf("read the chats of the Community: %w", err)
	}

	details, isCommunity := full.FullChat.(*tg.CommunityFull)
	if !isCommunity {
		return nil
	}

	failures := make([]error, 0, len(details.LinkedPeers))

	for _, linked := range details.LinkedPeers {
		var input tg.InputPeerClass

		found := inputPeerOf(linked.Peer, full.Chats, full.Users, func(peer tg.InputPeerClass) {
			input = peer
		})
		if !found {
			failures = append(failures, fmt.Errorf("%w: a chat of the Community", errNotFound))

			continue
		}

		failures = append(failures, a.unlinkPeer(ctx, community, input))
	}

	return errors.Join(failures...)
}

func (a *telegramAccount) fullCommunity(
	ctx context.Context, community *tg.Community,
) (*tg.MessagesChatFull, error) {
	var full *tg.MessagesChatFull

	err := a.retry(ctx, func() error {
		var callErr error

		full, callErr = a.api.FullChannel(ctx, &tg.InputChannel{
			ChannelID: community.ID, AccessHash: community.AccessHash,
		})
		if callErr != nil {
			return fmt.Errorf("get the full chat: %w", callErr)
		}

		return nil
	})

	return full, err
}

func (a *telegramAccount) unlinkPeer(
	ctx context.Context, community *tg.Community, peer tg.InputPeerClass,
) error {
	var request tg.CommunitiesTogglePeerLinkRequest

	request.Deleted = true
	request.Community = &tg.InputChannel{ChannelID: community.ID, AccessHash: community.AccessHash}
	request.Peer = peer

	err := a.toggleLink(ctx, &request)
	if chatGone(err) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("remove the chat from the Community: %w", err)
	}

	return nil
}

func inputPeerOf(
	peer tg.PeerClass, chats []tg.ChatClass, users []tg.UserClass, use func(tg.InputPeerClass),
) bool {
	switch linked := peer.(type) {
	case *tg.PeerChannel:
		for _, chat := range chats {
			switch known := chat.(type) {
			case *tg.Channel:
				if known.ID == linked.ChannelID {
					use(&tg.InputPeerChannel{ChannelID: known.ID, AccessHash: known.AccessHash})

					return true
				}
			case *tg.ChannelForbidden:
				if known.ID == linked.ChannelID {
					use(&tg.InputPeerChannel{ChannelID: known.ID, AccessHash: known.AccessHash})

					return true
				}
			}
		}
	case *tg.PeerUser:
		for _, user := range users {
			known, isUser := user.(*tg.User)
			if isUser && known.ID == linked.UserID {
				use(&tg.InputPeerUser{UserID: known.ID, AccessHash: known.AccessHash})

				return true
			}
		}
	}

	return false
}

func serverFailed(err error) bool {
	rpcErr, isRPC := tgerr.As(err)

	return isRPC && rpcErr.Code >= serverErrorCode
}

func chatGone(err error) bool {
	return tgerr.Is(err, "CHANNEL_INVALID", "CHANNEL_PRIVATE", "PEER_ID_INVALID")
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

	return nil, fmt.Errorf("%w: the bot %s", errNotFound, userName)
}

func (a *telegramAccount) joined(ctx context.Context) ([]*tg.Community, error) {
	var chats []tg.ChatClass

	err := a.retry(ctx, func() error {
		var callErr error

		chats, callErr = a.api.JoinedCommunities(ctx)
		if callErr != nil {
			return fmt.Errorf("get the joined Communities: %w", callErr)
		}

		return nil
	})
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

func (a *telegramAccount) withPeer(
	ctx context.Context, peer Peer, use func(input tg.InputPeerClass),
) error {
	if peer.kind == peerGroup {
		use(&tg.InputPeerChannel{
			ChannelID: peer.group.ChannelID, AccessHash: peer.group.AccessHash,
		})

		return nil
	}

	user, err := a.botUser(ctx, peer.userName)
	if err != nil {
		return err
	}

	use(&tg.InputPeerUser{UserID: user.ID, AccessHash: user.AccessHash})

	return nil
}

func (a *telegramAccount) resolve(ctx context.Context, known Community) (*tg.Community, error) {
	if known.AccessHash == 0 {
		return a.community(ctx, known.ChannelID)
	}

	community := new(tg.Community)
	community.ID = known.ChannelID
	community.AccessHash = known.AccessHash

	return community, nil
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
		return nil, fmt.Errorf("%w: the Community %d", errNotFound, communityID)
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

func postedMessageID(updates []tg.UpdateClass, random int64) (int64, bool) {
	for _, update := range updates {
		mapped, isMapping := update.(*tg.UpdateMessageID)
		if isMapping && mapped.RandomID == random {
			return int64(mapped.ID), true
		}
	}

	return 0, false
}
