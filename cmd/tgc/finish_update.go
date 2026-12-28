package main

import (
	"context"
	"fmt"
	"os"

	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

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

	_, err = loadSetUp(new(secret.Store), dir)
	if err != nil {
		return err
	}

	options, err := accountOptions(ctx, term)
	if err != nil {
		return err
	}

	addOn, err := installAndStart(
		ctx, term, dir, home, errTerminalUpdate, options,
		func() error { return clearRun(dir) },
	)
	if err != nil {
		return err
	}

	err = awaitRun(ctx, dir)
	if err != nil {
		return err
	}

	if addOn {
		return say(term, addOnReloadText)
	}

	return nil
}
