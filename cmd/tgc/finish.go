package main

import (
	"context"
	"fmt"
	"os"

	"github.com/overpas/tgc/internal/store"
)

const keychainText = "macOS can now ask for your login password up to two times, " +
	"once for each keychain item, so that the new tgc can read them. " +
	"Click \"Always Allow\" each time."

func finishUpdate(ctx context.Context, term terminal) error {
	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home folder: %w", err)
	}

	err = say(term, keychainText)
	if err != nil {
		return err
	}

	_, _, err = loadSetUp(dir)
	if err != nil {
		return err
	}

	options, err := accountOptions(term)
	if err != nil {
		return err
	}

	lock, wasLoaded, err := stopAndLock(ctx, term, dir, home, errTerminalUpdate)
	if err != nil {
		return err
	}

	err = installHooks(home)

	addOn := false
	if err == nil {
		addOn = installAddOn(ctx, term, dir)
	}

	_ = lock.Release()

	if err != nil {
		return restoreBackground(ctx, term, home, wasLoaded, err)
	}

	err = startAtLogin(ctx, home, options)
	if err != nil {
		return err
	}

	if addOn {
		return say(term, addOnReloadText)
	}

	return nil
}
