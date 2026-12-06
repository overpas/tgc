package provision

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
)

type PeerKind int

const (
	PeerGroup PeerKind = iota
	PeerBot
)

var (
	ErrNoTwoStep     = errors.New("the account has no two-step password")
	ErrWrongPassword = errors.New("the two-step password is not correct")
	ErrNoBotToken    = errors.New("BotFather gave no token")
	ErrNotFound      = errors.New("not found in the account")
)

type Peer struct {
	Kind     PeerKind
	ID       int64
	UserName string
}

type Bot struct {
	UserName string
	ID       int64
	Token    string
}

type UI struct {
	ShowQR   func(url string) error
	Password func() (string, error)
}

type Account interface {
	SignIn(ctx context.Context, ui UI) (int64, error)
	EnsureBot(ctx context.Context, userName string) (Bot, error)
	FindCommunity(ctx context.Context, title string) (int64, bool, error)
	CreateGroup(ctx context.Context, title, about string, forum bool) (int64, error)
	AddBot(ctx context.Context, groupID int64, bot Bot, admin bool) error
	CreateCommunity(ctx context.Context, title string, first Peer) (int64, error)
	Link(ctx context.Context, communityID int64, peer Peer) error
	SignOut(ctx context.Context) error
}

type Options struct {
	APIID   int
	APIHash string
	Notify  func(message string)
}

func NewBotUserName() (string, error) {
	var raw [3]byte

	_, err := rand.Read(raw[:])
	if err != nil {
		return "", fmt.Errorf("make a bot user name: %w", err)
	}

	return fmt.Sprintf("tgc_%x_bot", raw), nil
}

const chatIDBase = 1000000000000

func ChatID(groupID int64) int64 {
	return -chatIDBase - groupID
}

func GroupID(chatID int64) int64 {
	return -chatIDBase - chatID
}
