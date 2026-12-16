package main

import (
	"context"
	"fmt"
	"os"

	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

const errStopFirst notice = "tgc runs. Stop tgc first, then run tgc signout."

const signOutAgainText = "Run tgc signout again."

func signout(ctx context.Context, term terminal) error {
	secrets := new(secret.Store)

	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home folder: %w", err)
	}

	lock, wasLoaded, err := stopAndLock(ctx, term, dir, home, errStopFirst)
	if err != nil {
		return err
	}

	keepStopped, err := signoutSteps(ctx, term, secrets, home)

	_ = lock.Release()

	if err == nil {
		return nil
	}

	return settleBackground(ctx, term, home, wasLoaded, keepStopped, err, signOutAgainText)
}

func signoutSteps(
	ctx context.Context, term terminal, secrets *secret.Store, home string,
) (bool, error) {
	signedIn, token, err := storedSecrets(secrets)
	if err != nil {
		return false, err
	}

	var options provision.Options

	if signedIn {
		options, err = accountOptions(ctx, term)
		if err != nil {
			return false, err
		}
	}

	if !signedIn && !token {
		err = removeStartAtLogin(ctx, home)
		if err != nil {
			return false, err
		}

		return false, say(term, "There is nothing to sign out.")
	}

	if signedIn {
		keepStopped, endErr := endSignIn(ctx, secrets, options)
		if endErr != nil {
			return keepStopped, endErr
		}
	}

	err = deleteSecrets(secrets)
	if err != nil {
		return true, err
	}

	err = removeStartAtLogin(ctx, home)
	if err != nil {
		return true, err
	}

	return true, say(term, signedOutText)
}

func endSignIn(
	ctx context.Context, secrets *secret.Store, options provision.Options,
) (bool, error) {
	options.NoUpdates = true

	signedOut := false

	err := provision.Run(
		ctx, secrets, options,
		func(ctx context.Context, account provision.Account) error {
			var signOutErr error

			signedOut, signOutErr = signOutAccount(ctx, account)

			return signOutErr
		},
	)
	if err != nil {
		return signedOut, fmt.Errorf("sign out of Telegram: %w", err)
	}

	return true, nil
}

func signOutAccount(ctx context.Context, account provision.Account) (bool, error) {
	err := account.SignOut(ctx)
	if err != nil {
		return false, fmt.Errorf("end the sign-in: %w", err)
	}

	return true, nil
}

func say(term terminal, message string) error {
	_, err := fmt.Fprintln(term.stdout, message)
	if err != nil {
		return fmt.Errorf("write the result: %w", err)
	}

	return nil
}
