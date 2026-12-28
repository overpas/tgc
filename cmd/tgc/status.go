package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/overpas/tgc/internal/background"
	"github.com/overpas/tgc/internal/release"
	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

const (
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

	_, _, err = loadSetUp(new(secret.Store), dir)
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

	_, text, err := agentProblem(ctx, home)
	if err != nil {
		return err
	}

	if text != "" {
		lines = append(lines, text)
	}

	text, err = availableUpdate(dir)
	if err != nil {
		return err
	}

	if text != "" {
		lines = append(lines, text)
	}

	if !deskOn(home) {
		lines = append(lines, deskOffText)
	} else if !approvalsOn(home) {
		lines = append(lines, approvalsOffText)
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

func headline(ctx context.Context, dir store.Dir) (string, error) {
	mode, err := currentMode(ctx, dir)
	if err != nil {
		return "", err
	}

	if mode == modeBackground {
		return backgroundHeadline(dir)
	}

	record, err := dir.LoadRun()
	if err != nil {
		return "", fmt.Errorf("read the run file: %w", err)
	}

	switch {
	case mode == modeTerminal:
		return "tgc runs in a terminal.", nil
	case record.Problem != "":
		return "tgc is stopped. Last problem: " + record.Problem, nil
	}

	return "tgc is stopped.", nil
}

func backgroundHeadline(dir store.Dir) (string, error) {
	recorded, err := dir.Locked()
	if err != nil {
		return "", fmt.Errorf("check the lock of tgc: %w", err)
	}

	if !recorded {
		return "tgc runs in the background.", nil
	}

	record, err := dir.LoadRun()
	if err != nil {
		return "", fmt.Errorf("read the run file: %w", err)
	}

	return "tgc runs in the background" + since(record.StartedAt) + ".", nil
}

func availableUpdate(dir store.Dir) (string, error) {
	saved, err := dir.LoadReleaseCheck()
	if err != nil {
		return "", fmt.Errorf("read the last version that was found: %w", err)
	}

	newer, _ := release.Newer(saved.Latest, version)
	if !newer {
		return "", nil
	}

	return availableText(saved.Latest) + " Run tgc update.", nil
}
