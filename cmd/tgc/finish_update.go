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

	addOn, err := installAndStart(ctx, term, dir, home, errTerminalUpdate, options, nil)
	if err != nil {
		return err
	}

	if addOn {
		return say(term, addOnReloadText)
	}

	return nil
}
