package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/overpas/tgc/internal/background"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/store"
)

const (
	deskOffText = "Desk sessions are off. Run tgc setup to turn them on."
	clockLayout = "15:04"
	dateLayout  = "2006-01-02 15:04"
)

func since(started time.Time) string {
	if started.IsZero() {
		return ""
	}

	layout := clockLayout
	if started.Format(time.DateOnly) != time.Now().Format(time.DateOnly) {
		layout = dateLayout
	}

	return " since " + started.Format(layout)
}

func status(ctx context.Context, term terminal) error {
	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	_, _, err = loadSetUp(dir)
	if errors.Is(err, errNotSetUp) {
		return say(term, string(errNotSetUp))
	}

	if err != nil {
		return err
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home folder: %w", err)
	}

	first, err := headline(ctx, dir)
	if err != nil {
		return err
	}

	lines := []string{first}

	text, err := agentProblem(home)
	if err != nil {
		return err
	}

	if text != "" {
		lines = append(lines, text)
	}

	if !deskOn(home) {
		lines = append(lines, deskOffText)
	}

	lines = append(lines, "Log: "+background.LogPath(home))

	for _, line := range lines {
		err = say(term, line)
		if err != nil {
			return err
		}
	}

	return nil
}

func deskOn(home string) bool {
	installed, err := attached.Installed(home)

	return err == nil && installed
}

func headline(ctx context.Context, dir store.Dir) (string, error) {
	record, err := dir.LoadRun()
	if err != nil {
		return "", fmt.Errorf("read the run file: %w", err)
	}

	mode, err := currentMode(ctx, dir)
	if err != nil {
		return "", err
	}

	switch {
	case mode == modeBackground:
		return "tgc runs in the background" + since(record.StartedAt) + ".", nil
	case mode == modeTerminal:
		return "tgc runs in a terminal.", nil
	case record.Problem != "":
		return "tgc is stopped. Last problem: " + record.Problem, nil
	}

	return "tgc is stopped.", nil
}
