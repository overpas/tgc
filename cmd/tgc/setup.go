package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"

	"github.com/overpas/tgc/internal/background"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/speech"
	"github.com/overpas/tgc/internal/store"
)

const (
	communityTitle  = "Claude Code"
	setupGroupTitle = "tgc · setup"
	setupGroupLabel = "the setup group of tgc"
	setupGroupAbout = "A service group for setup. tgc deletes it when setup ends."
	addOnOffText    = "Prompts from Telegram are off."
	addOnReloadText = "Sessions that are open now take messages from Telegram after " +
		"/reload-plugins at the desk or a new start of the session."
)

//go:embed picture.png
var defaultPicture []byte

const errTerminalSetup notice = "tgc runs in a terminal. Stop it with Ctrl+C first, " +
	"then run tgc setup again."

const errNoTwoStep notice = "The account has no two-step password. " +
	"Turn it on in the Telegram app (Settings, Privacy and Security, Two-Step Verification), " +
	"then run tgc setup again."

const errNoSecretStore notice = "tgc needs the secret store of a desktop, such as GNOME Keyring " +
	"or KWallet, to keep the sign-in and the bot token. Start one, then run tgc setup again."

func setup(ctx context.Context, term terminal) error {
	secrets := new(secret.Store)

	err := secrets.Check()
	if errors.Is(err, secret.ErrNoStore) {
		return errNoSecretStore
	}

	if err != nil {
		return fmt.Errorf("check the secret store: %w", err)
	}

	options, err := accountOptions(ctx, term)
	if err != nil {
		return err
	}

	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home folder: %w", err)
	}

	err = background.CheckFolder(ctx, home)
	if err != nil {
		return fmt.Errorf("check the start at login: %w", err)
	}

	addOn, err := installAndStart(
		ctx, term, dir, home, errTerminalSetup, options,
		func() error { return signInAndProvision(ctx, term, secrets, dir, options) },
	)
	if err != nil {
		return err
	}

	err = finishSetup(term, dir, addOn)
	if err != nil {
		return err
	}

	return offerVoice(ctx, term, speech.New(dir.VoicePath()))
}

func installAndStart(
	ctx context.Context, term terminal, dir store.Dir, home string, refusal notice,
	options provision.Options, before func() error,
) (bool, error) {
	lock, wasLoaded, err := stopAndLock(ctx, term, dir, home, refusal)
	if err != nil {
		return false, err
	}

	if before != nil {
		err = before()
	}

	if err == nil {
		err = installHooks(home)
	}

	addOn := false
	if err == nil {
		addOn = installAddOn(ctx, term, dir)
	}

	_ = lock.Release()

	if err != nil {
		return false, restoreBackground(ctx, term, home, wasLoaded, err)
	}

	err = startAtLogin(ctx, dir, home, options)
	if err != nil {
		return false, err
	}

	return addOn, nil
}

func installHooks(home string) error {
	program, err := executablePath()
	if err != nil {
		return err
	}

	err = attached.Install(home, program)
	if err != nil {
		return fmt.Errorf("add the hooks of tgc: %w", err)
	}

	return nil
}

func installAddOn(ctx context.Context, term terminal, dir store.Dir) bool {
	err := attached.InstallAddOn(ctx, attached.FindClaude(), dir.AddOnPath(), dir.PromptSocketPath())
	if err != nil {
		_, _ = fmt.Fprintf(term.stderr, "%s Reason: %v.\n", addOnOffText, err)

		return false
	}

	return true
}

func signInAndProvision(
	ctx context.Context,
	term terminal,
	secrets *secret.Store,
	dir store.Dir,
	options provision.Options,
) error {
	state, _, err := dir.LoadState()
	if err != nil {
		return fmt.Errorf("read the state: %w", err)
	}

	err = provision.Run(
		ctx, secrets, options,
		func(ctx context.Context, account provision.Account) error {
			return setupSteps(ctx, term, secrets, dir, state, account)
		},
	)
	if errors.Is(err, provision.ErrNoTwoStep) {
		_ = secrets.Delete(secret.AccountSession)

		return errNoTwoStep
	}

	if err != nil {
		return fmt.Errorf("setup failed: %w", err)
	}

	return nil
}

func finishSetup(term terminal, dir store.Dir, addOn bool) error {
	state, _, err := dir.LoadState()
	if err != nil {
		return fmt.Errorf("read the state: %w", err)
	}

	_, err = fmt.Fprintf(
		term.stdout,
		"Setup is complete. tgc runs in the background and starts at each login.\n"+
			"Main chat: https://t.me/%s\n"+
			"See if it runs with: tgc status\n"+
			"Stop it with: tgc stop\n"+
			"Start it again with: tgc start\n",
		state.BotUserName,
	)
	if err != nil {
		return fmt.Errorf("write the result: %w", err)
	}

	if addOn {
		_, err = fmt.Fprintln(term.stdout, addOnReloadText)
		if err != nil {
			return fmt.Errorf("write the result: %w", err)
		}
	}

	return nil
}

func setupSteps(
	ctx context.Context,
	term terminal,
	secrets *secret.Store,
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

	err = ensureBot(ctx, secrets, dir, &state, account)
	if err != nil {
		return err
	}

	err = ensureCommunity(ctx, dir, &state, account)
	if err != nil {
		return err
	}

	deleteSetupGroup(ctx, term, dir, &state, account)

	setPictures(ctx, term, dir, state, account)

	err = dir.EnsureSettings()
	if err != nil {
		return fmt.Errorf("write the settings: %w", err)
	}

	return nil
}

func setPictures(
	ctx context.Context,
	term terminal,
	dir store.Dir,
	state store.State,
	account provision.Account,
) {
	picture, found, err := dir.LoadPicture()
	if err != nil {
		reportPicture(term, "bot and the Community", err)

		return
	}

	if !found {
		picture = store.Picture{Name: "picture.png", Data: defaultPicture}
	}

	set, err := account.SetBotPicture(ctx, state.BotUserName, picture)

	switch {
	case err != nil:
		reportPicture(term, "bot", err)
	case set:
		_, _ = fmt.Fprintln(term.stdout, "The bot has the picture now.")
	}

	set, err = account.SetCommunityPicture(ctx, state.CommunityChannelID, picture)

	switch {
	case err != nil:
		reportPicture(term, "Community", err)
	case set:
		_, _ = fmt.Fprintln(term.stdout, "The Community has the picture now.")
	}
}

func reportPicture(term terminal, target string, err error) {
	_, _ = fmt.Fprintf(term.stderr, "tgc could not put the picture on the %s: %v.\n", target, err)
}

func ensureBot(
	ctx context.Context,
	secrets *secret.Store,
	dir store.Dir,
	state *store.State,
	account provision.Account,
) error {
	found, err := hasSecret(secrets, secret.BotToken)
	if err != nil {
		return err
	}

	if found && state.BotUserName != "" {
		return nil
	}

	bot, err := account.EnsureBot(ctx, state.BotUserName)
	if err != nil {
		return fmt.Errorf("get the bot: %w", err)
	}

	err = secrets.Set(secret.BotToken, []byte(bot.Token))
	if err != nil {
		return fmt.Errorf("store the bot token: %w", err)
	}

	state.BotUserName = bot.UserName

	return saveState(dir, *state)
}

func ensureCommunity(
	ctx context.Context,
	dir store.Dir,
	state *store.State,
	account provision.Account,
) error {
	if state.CommunityChannelID == 0 {
		err := makeCommunity(ctx, dir, state, account)
		if err != nil {
			return err
		}
	}

	if state.MainLinked {
		return nil
	}

	err := account.Link(ctx, state.CommunityChannelID, provision.BotPeer(state.BotUserName))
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
) error {
	community, found, err := account.FindCommunity(ctx, communityTitle)
	if err != nil {
		return fmt.Errorf("look for the Community: %w", err)
	}

	if found {
		state.CommunityChannelID, state.CommunityAccessHash = community.ChannelID, community.AccessHash

		return saveState(dir, *state)
	}

	state.Group, err = provision.EnsureGroup(
		ctx, account, state.Group,
		provision.GroupSpec{
			Title: setupGroupTitle, About: setupGroupAbout, Forum: false, BotAdmin: false,
		},
		state.BotUserName,
		func(progress store.Group) error {
			state.Group = progress

			return saveState(dir, *state)
		},
	)
	if err != nil {
		return fmt.Errorf("prepare the group: %w", err)
	}

	community, err = account.CreateCommunity(
		ctx, communityTitle, provision.GroupPeer(provision.GroupOf(state.Group)),
	)
	if err != nil {
		return fmt.Errorf("make the Community: %w", err)
	}

	state.CommunityChannelID, state.CommunityAccessHash = community.ChannelID, community.AccessHash

	return saveState(dir, *state)
}

func deleteSetupGroup(
	ctx context.Context,
	term terminal,
	dir store.Dir,
	state *store.State,
	account provision.Account,
) {
	if state.Group.ChannelID == 0 {
		return
	}

	err := account.DeleteGroup(ctx, provision.GroupOf(state.Group), provision.CommunityOf(*state))
	if err != nil {
		_, _ = fmt.Fprintf(
			term.stderr,
			"tgc could not delete %s: %v. It stays in the Community; the next tgc setup deletes it.\n",
			setupGroupLabel, err,
		)

		return
	}

	state.Group = store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false}

	err = saveState(dir, *state)
	if err != nil {
		_, _ = fmt.Fprintf(
			term.stderr,
			"tgc deleted %s but could not save its state: %v. The next tgc setup finishes it.\n",
			setupGroupLabel, err,
		)
	}
}

func saveState(dir store.Dir, state store.State) error {
	err := dir.SaveState(state)
	if err != nil {
		return fmt.Errorf("save the state: %w", err)
	}

	return nil
}
