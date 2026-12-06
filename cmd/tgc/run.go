package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/reconcile"
	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

type notice string

func (n notice) Error() string {
	return string(n)
}

const (
	errNotSetUp notice = "tgc is not set up. Run tgc setup first."
	errRunning  notice = "tgc already runs. Stop the other tgc first."
	errToken    notice = "Telegram refuses the bot token. Check the bot in BotFather, " +
		"then run tgc setup again."
	errTaken notice = "Another program reads the updates of this bot. Stop it, then run tgc again."
)

type runConfig struct {
	dir      store.Dir
	state    store.State
	settings store.Settings
	token    string
	home     string
}

func readSecret(name string) ([]byte, bool, error) {
	data, found, err := secret.Get(name)
	if err != nil {
		return nil, false, fmt.Errorf("read the stored secrets: %w", err)
	}

	return data, found, nil
}

func prepare() (runConfig, error) {
	dir, err := store.Open()
	if err != nil {
		return runConfig{}, fmt.Errorf("open the folder of tgc: %w", err)
	}

	state, stateFound, err := dir.LoadState()
	if err != nil {
		return runConfig{}, fmt.Errorf("read the state: %w", err)
	}

	token, tokenFound, err := readSecret(secret.BotToken)
	if err != nil {
		return runConfig{}, err
	}

	_, sessionFound, err := readSecret(secret.AccountSession)
	if err != nil {
		return runConfig{}, err
	}

	if !stateFound || !tokenFound || !sessionFound || state.CommunityChannelID == 0 {
		return runConfig{}, errNotSetUp
	}

	settings, err := dir.LoadSettings()
	if err != nil {
		return runConfig{}, fmt.Errorf("read the settings: %w", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return runConfig{}, fmt.Errorf("find the home folder: %w", err)
	}

	return runConfig{
		dir: dir, state: state, settings: settings, token: string(token), home: home,
	}, nil
}

func run(ctx context.Context, term terminal) error {
	prepared, err := prepare()
	if err != nil {
		return err
	}

	lock, err := prepared.dir.Lock()
	if errors.Is(err, store.ErrLocked) {
		return errRunning
	}

	if err != nil {
		return fmt.Errorf("lock tgc: %w", err)
	}

	defer func() { _ = lock.Release() }()

	options, err := accountOptions(term)
	if err != nil {
		return err
	}

	err = provision.Run(ctx, options, func(ctx context.Context, account provision.Account) error {
		return serve(ctx, term, prepared, account)
	})
	if errors.Is(err, bot.ErrTokenRefused) {
		return errToken
	}

	if errors.Is(err, bot.ErrUpdatesTaken) {
		return errTaken
	}

	if err != nil {
		return fmt.Errorf("tgc failed: %w", err)
	}

	return nil
}

func serve(
	ctx context.Context, term terminal, prepared runConfig, account provision.Account,
) error {
	_, _ = fmt.Fprintf(
		term.stdout, "tgc runs.\nMain chat: https://t.me/%s\nPress Ctrl+C to stop.\n",
		prepared.state.BotUserName,
	)

	err := reconcile.Run(ctx, reconcile.Options{
		Bot:       bot.New(bot.APIBase(), prepared.token, prepared.state.OwnerID, term.notify),
		Account:   account,
		SaveState: prepared.dir.SaveState,
		State:     prepared.state,
		Settings:  prepared.settings,
		Home:      prepared.home,
		Out:       term.stdout,
	})
	if err != nil {
		return fmt.Errorf("run the loop: %w", err)
	}

	_, _ = fmt.Fprintln(term.stdout, "tgc stopped.")

	return nil
}
