package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/overpas/tgc/internal/background"
	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

const (
	errTerminalStart notice = "tgc runs in a terminal. Stop it with Ctrl+C first, " +
		"then run tgc start again."
)

func start(ctx context.Context, term terminal) error {
	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	_, _, err = loadSetUp(new(secret.Store), dir)
	if err != nil {
		return err
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home folder: %w", err)
	}

	state, mode, err := inspectMode(ctx, dir)
	if err != nil {
		return err
	}

	if mode == modeTerminal {
		return errTerminalStart
	}

	_, err = checkAgent(ctx, home)
	if err != nil {
		return err
	}

	err = unloadRun(ctx, term, state)
	if err != nil {
		if ctx.Err() != nil {
			return errors.Join(err, notice(stoppedStartText))
		}

		return err
	}

	err = clearRunStart(dir)
	if err != nil {
		return err
	}

	err = loadRun(ctx, home)
	if err != nil {
		return err
	}

	return say(term, "tgc runs in the background. Log: "+background.LogPath(home))
}

func clearRunStart(dir store.Dir) error {
	record, err := dir.LoadRun()
	if err != nil {
		return fmt.Errorf("read the last run: %w", err)
	}

	if record.StartedAt.IsZero() {
		return nil
	}

	record.StartedAt = time.Time{}

	err = dir.SaveRun(record)
	if err != nil {
		return fmt.Errorf("clear the last start time: %w", err)
	}

	return nil
}

func checkAgent(ctx context.Context, home string) (background.Agent, error) {
	agent, text, err := agentProblem(ctx, home)
	if err != nil {
		return agent, err
	}

	if text != "" {
		return agent, notice(text)
	}

	return agent, nil
}
