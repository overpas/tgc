//go:build !standin

package provision

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

const (
	botName       = "Claude Code"
	replyTries    = 20
	historyLimit  = 5
	replyInterval = time.Second
)

var tokenPattern = regexp.MustCompile(`\d+:[A-Za-z0-9_-]{30,}`)

func parseToken(reply string) (string, bool) {
	token := tokenPattern.FindString(reply)

	return token, token != ""
}

func (a *telegramAccount) father(ctx context.Context) (*tg.InputPeerUser, error) {
	var request tg.ContactsResolveUsernameRequest

	request.Username = "BotFather"

	users, err := a.api.ResolveUsername(ctx, &request)
	if err != nil {
		return nil, fmt.Errorf("find BotFather: %w", err)
	}

	for _, item := range users {
		user, ok := item.(*tg.User)
		if ok && user.Bot && user.Verified {
			return &tg.InputPeerUser{UserID: user.ID, AccessHash: user.AccessHash}, nil
		}
	}

	return nil, fmt.Errorf("%w: BotFather is not a verified bot", errNotFound)
}

func (a *telegramAccount) topIncoming(
	ctx context.Context, peer tg.InputPeerClass,
) (int, string, error) {
	var request tg.MessagesGetHistoryRequest

	request.Peer = peer
	request.Limit = historyLimit

	messages, err := a.api.History(ctx, &request)
	if err != nil {
		return 0, "", fmt.Errorf("read the answers of BotFather: %w", err)
	}

	for _, item := range messages {
		message, ok := item.(*tg.Message)
		if ok && !message.Out {
			return message.ID, message.Message, nil
		}
	}

	return 0, "", nil
}

func (a *telegramAccount) ask(
	ctx context.Context, peer tg.InputPeerClass, text string,
) (string, error) {
	before, _, err := a.topIncoming(ctx, peer)
	if err != nil {
		return "", err
	}

	var send tg.MessagesSendMessageRequest

	send.Peer = peer
	send.Message = text
	send.RandomID = randomID()

	err = a.retry(ctx, func() error {
		_, callErr := a.api.SendMessage(ctx, &send)
		if callErr != nil {
			return fmt.Errorf("send the message: %w", callErr)
		}

		return nil
	})
	if err != nil {
		return "", fmt.Errorf("write to BotFather: %w", err)
	}

	for range replyTries {
		err = a.sleep(ctx, replyInterval)
		if err != nil {
			return "", err
		}

		current, reply, readErr := a.topIncoming(ctx, peer)
		if readErr != nil {
			return "", readErr
		}

		if current > before {
			return reply, nil
		}
	}

	return "", nil
}

func (a *telegramAccount) newBot(ctx context.Context, father tg.InputPeerClass) (Bot, error) {
	userName, err := newBotUserName()
	if err != nil {
		return Bot{}, err
	}

	_, err = a.ask(ctx, father, "/cancel")
	if err != nil {
		return Bot{}, err
	}

	first, err := a.ask(ctx, father, "/newbot")
	if err != nil {
		return Bot{}, err
	}

	if !strings.Contains(strings.ToLower(first), "name") {
		_, _ = a.ask(ctx, father, "/cancel")

		return Bot{}, fmt.Errorf("%w: BotFather did not ask for a name", errNoBotToken)
	}

	_, err = a.ask(ctx, father, botName)
	if err != nil {
		return Bot{}, err
	}

	reply, err := a.ask(ctx, father, userName)
	if err != nil {
		return Bot{}, err
	}

	token, found := parseToken(reply)
	if !found {
		_, _ = a.ask(ctx, father, "/cancel")

		return Bot{}, errNoBotToken
	}

	return Bot{UserName: userName, Token: token}, nil
}

func (a *telegramAccount) existingBot(
	ctx context.Context, father tg.InputPeerClass, userName string,
) (Bot, error) {
	_, err := a.ask(ctx, father, "/cancel")
	if err != nil {
		return Bot{}, err
	}

	_, err = a.ask(ctx, father, "/token")
	if err != nil {
		return Bot{}, err
	}

	reply, err := a.ask(ctx, father, "@"+userName)
	if err != nil {
		return Bot{}, err
	}

	token, found := parseToken(reply)
	if !found {
		return Bot{}, errNoBotToken
	}

	return Bot{UserName: userName, Token: token}, nil
}

func (a *telegramAccount) DeleteBot(
	ctx context.Context, userName string, community Community,
) error {
	_, err := a.botUser(ctx, userName)
	if tgerr.Is(err, "USERNAME_NOT_OCCUPIED", "USERNAME_INVALID") {
		return nil
	}

	if err != nil {
		return err
	}

	err = a.unlink(ctx, community, BotPeer(userName))
	if err != nil {
		return err
	}

	father, err := a.father(ctx)
	if err != nil {
		return err
	}

	_, err = a.ask(ctx, father, "/cancel")
	if err != nil {
		return err
	}

	first, err := a.ask(ctx, father, "/deletebot")
	if err != nil {
		return err
	}

	if !strings.Contains(strings.ToLower(first), "choose a bot") {
		_, _ = a.ask(ctx, father, "/cancel")

		return fmt.Errorf("%w: it did not ask which bot to delete", errBotKept)
	}

	second, err := a.ask(ctx, father, "@"+userName)
	if err != nil {
		return err
	}

	if !strings.Contains(second, "@"+userName) {
		_, _ = a.ask(ctx, father, "/cancel")

		return fmt.Errorf("%w: it did not name @%s", errBotKept, userName)
	}

	last, err := a.ask(ctx, father, "Yes, I am totally sure.")
	if err != nil {
		return err
	}

	lower := strings.ToLower(last)
	if !strings.Contains(lower, "gone") && !strings.Contains(lower, "done") {
		return fmt.Errorf("%w: it did not confirm the deletion", errBotKept)
	}

	return nil
}
