package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

const errUpdateStopped notice = "The update was stopped."

func finishUpdate(ctx context.Context, term terminal) error {
	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home folder: %w", err)
	}

	err = updateSecretNotice(term)
	if err != nil {
		return err
	}

	err = checkSetUp(new(secret.Store), dir)
	if err != nil {
		return err
	}

	options, err := accountOptions(ctx, term)
	if err != nil {
		return err
	}

	addOn, err := installAndStart(ctx, term, dir, home, errTerminalUpdate, options, nil)
	if err != nil {
		return err
	}

	err = awaitRun(ctx, dir, home)
	if errors.Is(err, errStillStarting) {
		return errUpdateStopped
	}

	if err != nil {
		return err
	}

	if addOn {
		return say(term, addOnReloadText)
	}

	return nil
}
