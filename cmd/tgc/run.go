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
	errNotSetUp  notice = "tgc is not set up. Run tgc setup first."
	errRunning   notice = "tgc already runs. Stop the other tgc first."
	errStopFirst notice = "tgc runs. Stop tgc first, then run tgc signout."
)

type runtime struct {
	dir      store.Dir
	state    store.State
	settings store.Settings
	token    string
	home     string
}

func hasSecret(name string) (bool, []byte, error) {
	data, found, err := secret.Get(name)
	if err != nil {
		return false, nil, fmt.Errorf("read the stored secrets: %w", err)
	}

	return found, data, nil
}

func prepare() (runtime, error) {
	dir, err := store.Open()
	if err != nil {
		return runtime{}, fmt.Errorf("open the folder of tgc: %w", err)
	}

	state, stateFound, err := dir.LoadState()
	if err != nil {
		return runtime{}, fmt.Errorf("read the state: %w", err)
	}

	tokenFound, token, err := hasSecret(secret.BotToken)
	if err != nil {
		return runtime{}, err
	}

	sessionFound, _, err := hasSecret(secret.AccountSession)
	if err != nil {
		return runtime{}, err
	}

	if !stateFound || !tokenFound || !sessionFound || state.CommunityID == 0 {
		return runtime{}, errNotSetUp
	}

	settings, err := dir.LoadSettings()
	if err != nil {
		return runtime{}, fmt.Errorf("read the settings: %w", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return runtime{}, fmt.Errorf("find the home folder: %w", err)
	}

	return runtime{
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
	if err != nil {
		return fmt.Errorf("tgc failed: %w", err)
	}

	return nil
}

func serve(
	ctx context.Context, term terminal, prepared runtime, account provision.Account,
) error {
	_, _ = fmt.Fprintf(
		term.stdout, "tgc runs.\nMain chat: https://t.me/%s\nPress Ctrl+C to stop.\n",
		prepared.state.BotUserName,
	)

	err := reconcile.Run(ctx, reconcile.Options{
		Bot:      bot.New(bot.APIBase(), prepared.token, prepared.state.OwnerID),
		Account:  account,
		Dir:      prepared.dir,
		State:    prepared.state,
		Settings: prepared.settings,
		BotInfo: provision.Bot{
			UserName: prepared.state.BotUserName, ID: prepared.state.BotID, Token: "",
		},
		Home: prepared.home,
		Out:  term.stdout,
	})
	if err != nil {
		return fmt.Errorf("run the loop: %w", err)
	}

	_, _ = fmt.Fprintln(term.stdout, "tgc stopped.")

	return nil
}
