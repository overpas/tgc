package provision

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"github.com/overpas/tgc/internal/store"
)

type peerKind int

const (
	peerGroup peerKind = iota
	peerBot
)

var (
	ErrNoTwoStep     = errors.New("the account has no two-step password")
	ErrSignInEnded   = errors.New("telegram ended the sign-in of tgc")
	ErrNoAnswer      = errors.New("telegram does not answer")
	errWrongPassword = errors.New("the two-step password is not correct")
	errNoBotToken    = errors.New("BotFather gave no token")
	errNotFound      = errors.New("not found in the account")
	errBotKept       = errors.New("BotFather did not delete the bot")
	errCommunityKept = errors.New("telegram still has the Community after its deletion")
)

type Group struct {
	ChannelID  int64
	AccessHash int64
}

type Community struct {
	ChannelID  int64
	AccessHash int64
}

type Peer struct {
	kind     peerKind
	group    Group
	userName string
}

func GroupPeer(group Group) Peer {
	return Peer{kind: peerGroup, group: group, userName: ""}
}

func BotPeer(userName string) Peer {
	return Peer{kind: peerBot, group: Group{ChannelID: 0, AccessHash: 0}, userName: userName}
}

type Bot struct {
	UserName string
	Token    string
}

type UI struct {
	ShowQR   func(url string) error
	Password func() (string, error)
}

type Account interface {
	SignIn(ctx context.Context, ui UI) (int64, error)
	EnsureBot(ctx context.Context, userName string) (Bot, error)
	CreateGroup(ctx context.Context, title, about string, forum bool) (Group, error)
	AddBot(ctx context.Context, group Group, botUserName string, admin bool) error
	PostToTopic(ctx context.Context, group Group, threadID int64, text string) (int64, error)
	SignOut(ctx context.Context) error
	communityRole
	picturer
	deleter
}

type communityRole interface {
	FindCommunity(ctx context.Context, title string) (Community, bool, error)
	CreateCommunity(ctx context.Context, title string, first Peer) (Community, error)
	Link(ctx context.Context, communityID int64, peer Peer) error
}

type picturer interface {
	SetBotPicture(ctx context.Context, userName string, picture store.Picture) (bool, error)
	SetCommunityPicture(ctx context.Context, communityID int64, picture store.Picture) (bool, error)
}

type deleter interface {
	DeleteBot(ctx context.Context, userName string, community Community) error
	DeleteGroup(ctx context.Context, group Group, community Community) error
	DeleteCommunity(ctx context.Context, community Community) error
}

type Options struct {
	APIID       int
	APIHash     string
	Notify      func(message string)
	NoUpdates   bool
	AnswerWait  time.Duration
	KnownSignIn []byte
}

func noAnswer(wait time.Duration) error {
	return fmt.Errorf("%w in %s", ErrNoAnswer, wait)
}

func newBotUserName() (string, error) {
	var raw [3]byte

	_, err := rand.Read(raw[:])
	if err != nil {
		return "", fmt.Errorf("make a bot user name: %w", err)
	}

	return fmt.Sprintf("tgc_%x_bot", raw), nil
}

const botChatIDBase = 1000000000000

func BotChatID(channelID int64) int64 {
	return -botChatIDBase - channelID
}

func ChannelID(botChatID int64) int64 {
	return -botChatIDBase - botChatID
}
