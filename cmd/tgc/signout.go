package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

const errStopFirst notice = "tgc runs. Stop tgc first, then run tgc signout."

func signout(ctx context.Context, term terminal) error {
	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	lock, err := dir.Lock()
	if errors.Is(err, store.ErrLocked) {
		return errStopFirst
	}

	if err != nil {
		return fmt.Errorf("lock tgc: %w", err)
	}

	defer func() { _ = lock.Release() }()

	_, sessionFound, err := readSecret(secret.AccountSession)
	if err != nil {
		return err
	}

	_, tokenFound, err := readSecret(secret.BotToken)
	if err != nil {
		return err
	}

	if !sessionFound && !tokenFound {
		return say(term, "There is nothing to sign out.")
	}

	if sessionFound {
		err = endSignIn(ctx, term)
		if err != nil {
			return err
		}
	}

	for _, name := range []string{secret.AccountSession, secret.BotToken} {
		err = secret.Delete(name)
		if err != nil {
			return fmt.Errorf("delete the stored secrets: %w", err)
		}
	}

	return say(term, "Signed out. The sign-in and the bot token are deleted from this Mac. "+
		"The bot, the Community and the groups stay.")
}

func endSignIn(ctx context.Context, term terminal) error {
	options, err := accountOptions(term)
	if err != nil {
		return err
	}

	options.NoUpdates = true

	err = provision.Run(ctx, options, func(ctx context.Context, account provision.Account) error {
		return account.SignOut(ctx)
	})
	if err != nil {
		return fmt.Errorf("sign out of Telegram: %w", err)
	}

	return nil
}

func say(term terminal, message string) error {
	_, err := fmt.Fprintln(term.stdout, message)
	if err != nil {
		return fmt.Errorf("write the result: %w", err)
	}

	return nil
}
