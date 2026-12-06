package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

const (
	communityTitle = "Claude Code"
	groupTitle     = "tgc"
	groupAbout     = "The group of tgc. It holds no session."
)

const errNoTwoStep notice = "The account has no two-step password. " +
	"Turn it on in the Telegram app (Settings, Privacy and Security, Two-Step Verification), " +
	"then run tgc setup again."

func setup(ctx context.Context, term terminal) error {
	options, err := accountOptions(term)
	if err != nil {
		return err
	}

	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	state, _, err := dir.LoadState()
	if err != nil {
		return fmt.Errorf("read the state: %w", err)
	}

	err = provision.Run(ctx, options, func(ctx context.Context, account provision.Account) error {
		return setupSteps(ctx, term, dir, state, account)
	})
	if errors.Is(err, provision.ErrNoTwoStep) {
		_ = secret.Delete(secret.AccountSession)

		return errNoTwoStep
	}

	if err != nil {
		return fmt.Errorf("setup failed: %w", err)
	}

	return nil
}

func setupSteps(
	ctx context.Context,
	term terminal,
	dir store.Dir,
	state store.State,
	account provision.Account,
) error {
	prompts := provision.UI{
		ShowQR:   term.showQR,
		Password: func() (string, error) { return term.readPassword(ctx) },
	}

	ownerID, err := account.SignIn(ctx, prompts)
	if err != nil {
		return fmt.Errorf("sign in: %w", err)
	}

	state.OwnerID = ownerID

	bot, err := ensureBot(ctx, dir, &state, account)
	if err != nil {
		return err
	}

	err = ensureCommunity(ctx, dir, &state, account, bot)
	if err != nil {
		return err
	}

	err = dir.EnsureSettings()
	if err != nil {
		return fmt.Errorf("write the settings: %w", err)
	}

	_, err = fmt.Fprintf(
		term.stdout,
		"Setup is complete.\nMain chat: https://t.me/%s\nStart tgc with: tgc\n",
		state.BotUserName,
	)
	if err != nil {
		return fmt.Errorf("write the result: %w", err)
	}

	return nil
}

func ensureBot(
	ctx context.Context, dir store.Dir, state *store.State, account provision.Account,
) (provision.Bot, error) {
	token, found, err := readSecret(secret.BotToken)
	if err != nil {
		return provision.Bot{}, err
	}

	if found && state.BotUserName != "" {
		return provision.Bot{UserName: state.BotUserName, Token: string(token)}, nil
	}

	bot, err := account.EnsureBot(ctx, state.BotUserName)
	if err != nil {
		return provision.Bot{}, fmt.Errorf("get the bot: %w", err)
	}

	err = secret.Set(secret.BotToken, []byte(bot.Token))
	if err != nil {
		return provision.Bot{}, fmt.Errorf("store the bot token: %w", err)
	}

	state.BotUserName = bot.UserName

	return bot, saveState(dir, *state)
}

func ensureCommunity(
	ctx context.Context,
	dir store.Dir,
	state *store.State,
	account provision.Account,
	bot provision.Bot,
) error {
	if state.CommunityChannelID == 0 {
		err := makeCommunity(ctx, dir, state, account, bot)
		if err != nil {
			return err
		}
	}

	if state.MainLinked {
		return nil
	}

	main := provision.Peer{
		Kind: provision.PeerBot, Group: provision.Group{ChannelID: 0, AccessHash: 0},
		UserName: bot.UserName,
	}

	err := account.Link(ctx, state.CommunityChannelID, main)
	if err != nil {
		return fmt.Errorf("link the Main chat into the Community: %w", err)
	}

	state.MainLinked = true

	return saveState(dir, *state)
}

func makeCommunity(
	ctx context.Context,
	dir store.Dir,
	state *store.State,
	account provision.Account,
	bot provision.Bot,
) error {
	communityID, found, err := account.FindCommunity(ctx, communityTitle)
	if err != nil {
		return fmt.Errorf("look for the Community: %w", err)
	}

	if found {
		state.CommunityChannelID = communityID

		return saveState(dir, *state)
	}

	if state.GroupChannelID == 0 {
		group, groupErr := account.CreateGroup(ctx, groupTitle, groupAbout, false)
		if groupErr != nil {
			return fmt.Errorf("make the group: %w", groupErr)
		}

		state.GroupChannelID, state.GroupAccessHash = group.ChannelID, group.AccessHash

		err = saveState(dir, *state)
		if err != nil {
			return err
		}
	}

	group := provision.Group{ChannelID: state.GroupChannelID, AccessHash: state.GroupAccessHash}

	if !state.GroupBotAdded {
		err = account.AddBot(ctx, group, bot.UserName, false)
		if err != nil {
			return fmt.Errorf("add the bot to the group: %w", err)
		}

		state.GroupBotAdded = true

		err = saveState(dir, *state)
		if err != nil {
			return err
		}
	}

	first := provision.Peer{Kind: provision.PeerGroup, Group: group, UserName: ""}

	state.CommunityChannelID, err = account.CreateCommunity(ctx, communityTitle, first)
	if err != nil {
		state.CommunityChannelID = 0

		return fmt.Errorf("make the Community: %w", err)
	}

	return saveState(dir, *state)
}

func saveState(dir store.Dir, state store.State) error {
	err := dir.SaveState(state)
	if err != nil {
		return fmt.Errorf("save the state: %w", err)
	}

	return nil
}
