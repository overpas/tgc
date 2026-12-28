//go:build standin

package provision

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/standin"
	"github.com/overpas/tgc/internal/store"
)

const (
	standinDirMode       = 0o700
	standinFileMode      = 0o600
	firstStandinID       = 1000
	standinPasswordTries = 2
	standinHashFactor    = 31
	firstPostID          = 900000
)

var (
	errStandinRefused = errors.New("CHAT_SAVE_PMC_FAILED")
	errStandinAppID   = errors.New("API_ID_INVALID")
)

type standinBot struct {
	UserName string `json:"userName"`
	Picture  string `json:"picture,omitempty"`
}

type standinGroup struct {
	ID          int64    `json:"id"`
	AccessHash  int64    `json:"accessHash"`
	Title       string   `json:"title"`
	About       string   `json:"about"`
	Forum       bool     `json:"forum"`
	Members     []string `json:"members"`
	Admins      []string `json:"admins"`
	Rights      []string `json:"rights"`
	Undeletable bool     `json:"undeletable"`
}

type standinChat struct {
	Kind     string `json:"kind"`
	ID       int64  `json:"id,omitempty"`
	UserName string `json:"userName,omitempty"`
}

type standinCommunity struct {
	ID      int64         `json:"id"`
	Title   string        `json:"title"`
	Chats   []standinChat `json:"chats"`
	Picture string        `json:"picture,omitempty"`
}

type standinPost struct {
	GroupID   int64  `json:"groupId"`
	ThreadID  int64  `json:"threadId"`
	MessageID int64  `json:"messageId"`
	Text      string `json:"text"`
}

type standinDoc struct {
	Silent      bool               `json:"silent"`
	AppID       int                `json:"appId,omitempty"`
	AppHash     string             `json:"appHash,omitempty"`
	TwoStep     bool               `json:"twoStep"`
	Phrase      string             `json:"twoStepPhrase"`
	OwnerID     int64              `json:"ownerId"`
	BotToken    string             `json:"botToken"`
	SignedIn    bool               `json:"signedIn"`
	NextID      int64              `json:"nextId"`
	Bots        []standinBot       `json:"bots"`
	Groups      []standinGroup     `json:"groups"`
	Communities []standinCommunity `json:"communities"`
	Posts       []standinPost      `json:"posts"`

	CommunityPictureRefused bool `json:"communityPictureRefused"`
}

type standinAccount struct {
	path    string
	secrets *secret.Store
	doc     standinDoc
}

func Run(
	ctx context.Context,
	secrets *secret.Store,
	options Options,
	work func(ctx context.Context, account Account) error,
) error {
	dir, err := standin.Dir()
	if err != nil {
		return err
	}

	path := filepath.Join(dir, "account.json")

	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("open the stand-in account folder: %w", err)
	}

	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(filepath.Base(path))
	if err != nil {
		return fmt.Errorf("read the stand-in account: %w", err)
	}

	account := new(standinAccount)
	account.path = path
	account.secrets = secrets

	err = json.Unmarshal(data, &account.doc)
	if err != nil {
		return fmt.Errorf("parse the stand-in account: %w", err)
	}

	if (account.doc.AppID != 0 && account.doc.AppID != options.APIID) ||
		(account.doc.AppHash != "" && account.doc.AppHash != options.APIHash) {
		return fmt.Errorf("run the account connection: %w", errStandinAppID)
	}

	if account.doc.Silent {
		return fmt.Errorf("run the account connection: %w", noAnswer(options.AnswerWait))
	}

	if options.KnownSignIn == nil {
		_, _, err = secrets.Get(secret.AccountSession)
		if err != nil {
			return fmt.Errorf("load the account sign-in: %w", err)
		}
	}

	if account.doc.NextID == 0 {
		account.doc.NextID = firstStandinID
	}

	return work(ctx, account)
}

func (a *standinAccount) SignIn(_ context.Context, prompts UI) (int64, error) {
	if a.doc.SignedIn {
		return a.doc.OwnerID, nil
	}

	err := prompts.ShowQR("tg://login?token=standin")
	if err != nil {
		return 0, err
	}

	if !a.doc.TwoStep {
		return 0, a.fail(ErrNoTwoStep)
	}

	for try := 0; ; try++ {
		password, err := prompts.Password()
		if err != nil {
			return 0, err
		}

		if password == a.doc.Phrase {
			break
		}

		if try == standinPasswordTries {
			return 0, a.fail(errWrongPassword)
		}
	}

	a.doc.SignedIn = true

	err = a.secrets.Set(secret.AccountSession, []byte("standin-session"))
	if err != nil {
		return 0, fmt.Errorf("store the sign-in: %w", err)
	}

	return a.doc.OwnerID, a.save()
}

func (a *standinAccount) EnsureBot(_ context.Context, userName string) (Bot, error) {
	if userName != "" {
		for _, bot := range a.doc.Bots {
			if bot.UserName == userName {
				return Bot{UserName: bot.UserName, Token: a.doc.BotToken}, nil
			}
		}

		return Bot{}, fmt.Errorf("%w: the bot %s", errNotFound, userName)
	}

	name, err := newBotUserName()
	if err != nil {
		return Bot{}, err
	}

	a.doc.Bots = append(a.doc.Bots, standinBot{UserName: name})

	return Bot{UserName: name, Token: a.doc.BotToken}, a.save()
}

func (a *standinAccount) FindCommunity(_ context.Context, title string) (Community, bool, error) {
	for _, community := range a.doc.Communities {
		if community.Title == title {
			return Community{
				ChannelID: community.ID, AccessHash: community.ID * standinHashFactor,
			}, true, nil
		}
	}

	return Community{ChannelID: 0, AccessHash: 0}, false, nil
}

func (a *standinAccount) CreateGroup(
	_ context.Context, title, about string, forum bool,
) (Group, error) {
	id := a.newID()
	group := standinGroup{
		ID: id, AccessHash: id * standinHashFactor, Title: title, About: about, Forum: forum,
		Members: []string{}, Admins: []string{}, Rights: []string{}, Undeletable: false,
	}
	a.doc.Groups = append(a.doc.Groups, group)

	return Group{ChannelID: group.ID, AccessHash: group.AccessHash}, a.save()
}

func (a *standinAccount) PostToTopic(
	_ context.Context, group Group, threadID int64, text string,
) (int64, error) {
	_, err := a.groupIndex(group)
	if err != nil {
		return 0, err
	}

	post := standinPost{
		GroupID: group.ChannelID, ThreadID: threadID,
		MessageID: firstPostID + int64(len(a.doc.Posts)) + 1, Text: text,
	}
	a.doc.Posts = append(a.doc.Posts, post)

	return post.MessageID, a.save()
}

func (a *standinAccount) groupIndex(group Group) (int, error) {
	index := slices.IndexFunc(a.doc.Groups, func(known standinGroup) bool {
		return known.ID == group.ChannelID && known.AccessHash == group.AccessHash
	})
	if index < 0 {
		return 0, fmt.Errorf("%w: the group %d", errNotFound, group.ChannelID)
	}

	return index, nil
}

func (a *standinAccount) communityIndex(communityID int64) (int, error) {
	index := slices.IndexFunc(a.doc.Communities, func(community standinCommunity) bool {
		return community.ID == communityID
	})
	if index < 0 {
		return 0, fmt.Errorf("%w: the Community %d", errNotFound, communityID)
	}

	return index, nil
}

func (a *standinAccount) AddBot(
	_ context.Context, group Group, botUserName string, admin bool,
) error {
	index, err := a.groupIndex(group)
	if err != nil {
		return err
	}

	a.doc.Groups[index].Members = append(a.doc.Groups[index].Members, botUserName)

	if admin {
		a.doc.Groups[index].Admins = append(a.doc.Groups[index].Admins, botUserName)
		a.doc.Groups[index].Rights = []string{"manageTopics", "deleteMessages", "pinMessages"}
	}

	return a.save()
}

func (a *standinAccount) CreateCommunity(
	_ context.Context, title string, first Peer,
) (Community, error) {
	none := Community{ChannelID: 0, AccessHash: 0}

	if first.kind == peerBot {
		return none, errStandinRefused
	}

	_, err := a.groupIndex(first.group)
	if err != nil {
		return none, err
	}

	community := standinCommunity{
		ID: a.newID(), Title: title,
		Chats: []standinChat{{Kind: "group", ID: first.group.ChannelID, UserName: ""}},
	}
	a.doc.Communities = append(a.doc.Communities, community)

	return Community{
		ChannelID: community.ID, AccessHash: community.ID * standinHashFactor,
	}, a.save()
}

func (a *standinAccount) SetBotPicture(
	_ context.Context, userName string, picture store.Picture,
) (bool, error) {
	index := slices.IndexFunc(a.doc.Bots, func(known standinBot) bool {
		return known.UserName == userName
	})
	if index < 0 {
		return false, fmt.Errorf("%w: the bot %s", errNotFound, userName)
	}

	if a.doc.Bots[index].Picture != "" {
		return false, nil
	}

	a.doc.Bots[index].Picture = pictureDigest(picture)

	return true, a.save()
}

func (a *standinAccount) SetCommunityPicture(
	_ context.Context, communityID int64, picture store.Picture,
) (bool, error) {
	if a.doc.CommunityPictureRefused {
		return false, errStandinRefused
	}

	index, err := a.communityIndex(communityID)
	if err != nil {
		return false, err
	}

	if a.doc.Communities[index].Picture != "" {
		return false, nil
	}

	a.doc.Communities[index].Picture = pictureDigest(picture)

	return true, a.save()
}

func pictureDigest(picture store.Picture) string {
	sum := sha256.Sum256(picture.Data)

	return hex.EncodeToString(sum[:])
}

func (a *standinAccount) Link(_ context.Context, communityID int64, peer Peer) error {
	index, err := a.communityIndex(communityID)
	if err != nil {
		return err
	}

	chat := standinChat{Kind: "bot", ID: 0, UserName: peer.userName}

	if peer.kind == peerGroup {
		_, err = a.groupIndex(peer.group)
		if err != nil {
			return err
		}

		chat = standinChat{Kind: "group", ID: peer.group.ChannelID, UserName: ""}
	}

	a.doc.Communities[index].Chats = append(a.doc.Communities[index].Chats, chat)

	return a.save()
}

func (a *standinAccount) DeleteBot(_ context.Context, userName string, _ Community) error {
	a.doc.Bots = slices.DeleteFunc(a.doc.Bots, func(known standinBot) bool {
		return known.UserName == userName
	})

	for index := range a.doc.Communities {
		a.doc.Communities[index].Chats = slices.DeleteFunc(
			a.doc.Communities[index].Chats, func(chat standinChat) bool {
				return chat.Kind == "bot" && chat.UserName == userName
			},
		)
	}

	return a.save()
}

func (a *standinAccount) DeleteGroup(_ context.Context, group Group, _ Community) error {
	index := slices.IndexFunc(a.doc.Groups, func(known standinGroup) bool {
		return known.ID == group.ChannelID
	})
	if index < 0 {
		return nil
	}

	if a.doc.Groups[index].Undeletable {
		return a.fail(errStandinRefused)
	}

	a.doc.Groups = slices.Delete(a.doc.Groups, index, index+1)

	for position := range a.doc.Communities {
		a.doc.Communities[position].Chats = slices.DeleteFunc(
			a.doc.Communities[position].Chats, func(chat standinChat) bool {
				return chat.Kind == "group" && chat.ID == group.ChannelID
			},
		)
	}

	return a.save()
}

func (a *standinAccount) DeleteCommunity(_ context.Context, community Community) error {
	a.doc.Communities = slices.DeleteFunc(a.doc.Communities, func(known standinCommunity) bool {
		return known.ID == community.ChannelID
	})

	return a.save()
}

func (a *standinAccount) SignOut(_ context.Context) error {
	a.doc.SignedIn = false

	return a.save()
}

func (a *standinAccount) save() error {
	data, err := json.MarshalIndent(a.doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the stand-in account: %w", err)
	}

	err = os.MkdirAll(filepath.Dir(a.path), standinDirMode)
	if err != nil {
		return fmt.Errorf("make the stand-in folder: %w", err)
	}

	err = os.WriteFile(a.path, data, standinFileMode)
	if err != nil {
		return fmt.Errorf("write the stand-in account: %w", err)
	}

	return nil
}

func (a *standinAccount) newID() int64 {
	id := a.doc.NextID
	a.doc.NextID++

	return id
}

func (a *standinAccount) fail(cause error) error {
	err := a.save()
	if err != nil {
		return err
	}

	return cause
}
