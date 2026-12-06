//go:build standin

package provision

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/overpas/tgc/internal/standin"
	"os"
	"path/filepath"
	"slices"

	"github.com/overpas/tgc/internal/secret"
)

const (
	standinDirMode       = 0o700
	standinFileMode      = 0o600
	firstStandinID       = 1000
	standinPasswordTries = 2
)

var errStandinRefused = errors.New("CHAT_SAVE_PMC_FAILED")

type standinBot struct {
	UserName string `json:"userName"`
	ID       int64  `json:"id"`
}

type standinGroup struct {
	ID      int64    `json:"id"`
	Title   string   `json:"title"`
	About   string   `json:"about"`
	Forum   bool     `json:"forum"`
	Members []string `json:"members"`
	Admins  []string `json:"admins"`
	Rights  []string `json:"rights"`
}

type standinChat struct {
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
}

type standinCommunity struct {
	ID    int64         `json:"id"`
	Title string        `json:"title"`
	Chats []standinChat `json:"chats"`
}

type standinDoc struct {
	TwoStep     bool               `json:"twoStep"`
	Phrase      string             `json:"twoStepPhrase"`
	OwnerID     int64              `json:"ownerId"`
	BotToken    string             `json:"botToken"`
	SignedIn    bool               `json:"signedIn"`
	QRShown     int                `json:"qrShown"`
	NextID      int64              `json:"nextId"`
	Bots        []standinBot       `json:"bots"`
	Groups      []standinGroup     `json:"groups"`
	Communities []standinCommunity `json:"communities"`
}

type standinAccount struct {
	path string
	doc  standinDoc
}

func Run(
	ctx context.Context, _ Options, work func(ctx context.Context, account Account) error,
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

	err = json.Unmarshal(data, &account.doc)
	if err != nil {
		return fmt.Errorf("parse the stand-in account: %w", err)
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

	a.doc.QRShown++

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

	err = secret.Set(secret.AccountSession, []byte("standin-session"))
	if err != nil {
		return 0, fmt.Errorf("store the sign-in: %w", err)
	}

	return a.doc.OwnerID, a.save()
}

func (a *standinAccount) EnsureBot(_ context.Context, userName string) (Bot, error) {
	if userName != "" {
		for _, bot := range a.doc.Bots {
			if bot.UserName == userName {
				return Bot{UserName: bot.UserName, ID: bot.ID, Token: a.doc.BotToken}, nil
			}
		}

		return Bot{}, fmt.Errorf("%w: the bot %s", errNotFound, userName)
	}

	name, err := newBotUserName()
	if err != nil {
		return Bot{}, err
	}

	bot := standinBot{UserName: name, ID: a.newID()}
	a.doc.Bots = append(a.doc.Bots, bot)

	return Bot{UserName: bot.UserName, ID: bot.ID, Token: a.doc.BotToken}, a.save()
}

func (a *standinAccount) FindCommunity(_ context.Context, title string) (int64, bool, error) {
	for _, community := range a.doc.Communities {
		if community.Title == title {
			return community.ID, true, nil
		}
	}

	return 0, false, nil
}

func (a *standinAccount) CreateGroup(
	_ context.Context, title, about string, forum bool,
) (int64, error) {
	group := standinGroup{
		ID: a.newID(), Title: title, About: about, Forum: forum,
		Members: []string{}, Admins: []string{}, Rights: []string{},
	}
	a.doc.Groups = append(a.doc.Groups, group)

	return group.ID, a.save()
}

func (a *standinAccount) AddBot(
	_ context.Context, groupID int64, botUserName string, admin bool,
) error {
	index := slices.IndexFunc(a.doc.Groups, func(group standinGroup) bool {
		return group.ID == groupID
	})
	if index < 0 {
		return fmt.Errorf("%w: the group %d", errNotFound, groupID)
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
) (int64, error) {
	if first.Kind == PeerBot {
		return 0, errStandinRefused
	}

	community := standinCommunity{
		ID: a.newID(), Title: title,
		Chats: []standinChat{{Kind: "group", ID: first.ID}},
	}
	a.doc.Communities = append(a.doc.Communities, community)

	return community.ID, a.save()
}

func (a *standinAccount) Link(_ context.Context, communityID int64, peer Peer) error {
	index := slices.IndexFunc(a.doc.Communities, func(community standinCommunity) bool {
		return community.ID == communityID
	})
	if index < 0 {
		return fmt.Errorf("%w: the Community %d", errNotFound, communityID)
	}

	kind := "group"
	if peer.Kind == PeerBot {
		kind = "bot"
	}

	a.doc.Communities[index].Chats = append(
		a.doc.Communities[index].Chats, standinChat{Kind: kind, ID: peer.ID},
	)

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
