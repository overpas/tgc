package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/overpas/tgc/internal/background"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/store"
)

const (
	noAgentText             = "tgc does not start at login yet. Run tgc setup first."
	errRunsAgain     notice = "tgc runs in the background again."
	stoppedText             = "tgc is stopped."
	stoppedStartText        = stoppedText + " Run tgc start to start it again."
	waitingText             = "Waiting for tgc in the background to stop."
	restoreWaitText         = "Waiting for tgc in the background to stop, so that it can start again."
)

const (
	errStillStarting notice = "tgc still waits to start in the background. " +
		"Answer the question about the stored secrets, then run tgc status."
	notStartedText  = "tgc did not start. Look at the log: "
	outcomePoll     = 200 * time.Millisecond
	notRunningLimit = 3 * time.Second
)

func stopAndLock(
	ctx context.Context, term terminal, dir store.Dir, home string, refusal notice,
) (*store.Lock, bool, error) {
	state, mode, err := inspectMode(ctx, dir)
	if err != nil {
		return nil, false, err
	}

	if mode == modeTerminal {
		return nil, false, refusal
	}

	err = unloadRun(ctx, term, state)
	if err != nil && ctx.Err() != nil {
		return nil, false, restoreBackground(ctx, term, home, state.Loaded, err)
	}

	if err != nil {
		return nil, false, err
	}

	lock, err := dir.Lock()
	if errors.Is(err, store.ErrLocked) {
		return nil, false, restoreBackground(ctx, term, home, state.Loaded, refusal)
	}

	if err != nil {
		return nil, false, restoreBackground(
			ctx, term, home, state.Loaded, fmt.Errorf("lock tgc: %w", err),
		)
	}

	return lock, state.Loaded, nil
}

type runMode int

const (
	modeStopped runMode = iota
	modeBackground
	modeTerminal
)

func inspectMode(ctx context.Context, dir store.Dir) (background.State, runMode, error) {
	state, err := background.Inspect(ctx)
	if err != nil {
		return state, modeStopped, fmt.Errorf("check the background run: %w", err)
	}

	mode, err := modeOf(state, dir)

	return state, mode, err
}

func currentMode(ctx context.Context, dir store.Dir) (runMode, error) {
	_, mode, err := inspectMode(ctx, dir)

	return mode, err
}

func modeOf(state background.State, dir store.Dir) (runMode, error) {
	if state.Running {
		return modeBackground, nil
	}

	terminalRuns, err := inTerminal(dir)
	if err != nil {
		return modeStopped, err
	}

	if terminalRuns {
		return modeTerminal, nil
	}

	return modeStopped, nil
}

func refuseTerminal(ctx context.Context, dir store.Dir, refusal notice) error {
	mode, err := currentMode(ctx, dir)
	if err != nil {
		return err
	}

	if mode == modeTerminal {
		return refusal
	}

	return nil
}

func inTerminal(dir store.Dir) (bool, error) {
	locked, err := dir.Locked()
	if err != nil {
		return false, fmt.Errorf("check the lock of tgc: %w", err)
	}

	return locked, nil
}

func executablePath() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find the tgc file: %w", err)
	}

	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("find the tgc file: %w", err)
	}

	return path, nil
}

func startAtLogin(
	ctx context.Context, dir store.Dir, home string, options provision.Options,
) error {
	program, err := executablePath()
	if err != nil {
		return err
	}

	agent := background.Agent{Program: program, Environment: agentEnvironment(options)}

	err = background.Install(ctx, home, agent)
	if err != nil {
		return fmt.Errorf("make tgc start at login: %w", err)
	}

	return loadRun(ctx, dir, home)
}

func removeStartAtLogin(ctx context.Context, home string) error {
	err := background.Remove(ctx, home)
	if err != nil {
		return fmt.Errorf("remove the start at login: %w", err)
	}

	return nil
}

func agentProblem(ctx context.Context, home string) (background.Agent, string, error) {
	agent, found, err := background.Read(ctx, home)
	if err != nil {
		return agent, "", fmt.Errorf("read the start at login: %w", err)
	}

	if !found {
		return agent, noAgentText, nil
	}

	if !fileExists(agent.Program) {
		return agent, "The tgc file " + agent.Program + " is gone. Run tgc setup again.", nil
	}

	return agent, "", nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)

	return err == nil || !errors.Is(err, os.ErrNotExist)
}

func unloadRun(ctx context.Context, term terminal, state background.State) error {
	if state.Running {
		_ = say(term, waitingText)
	}

	err := background.Unload(ctx)
	if err != nil {
		return fmt.Errorf("stop tgc in the background: %w", err)
	}

	return nil
}

func loadRun(ctx context.Context, dir store.Dir, home string) error {
	err := dir.SaveRun(store.Run{StartedAt: time.Time{}, Problem: "", SecretsUnread: false})
	if err != nil {
		return errors.Join(fmt.Errorf("write the run file: %w", err), notice(stoppedStartText))
	}

	err = background.Load(ctx, home)
	if err != nil {
		return fmt.Errorf("start tgc in the background: %w", err)
	}

	return nil
}

func awaitRun(ctx context.Context, dir store.Dir, home string) error {
	lastRunning := time.Now()

	for {
		state, inspectErr := background.Inspect(ctx)
		if inspectErr == nil && state.Running {
			lastRunning = time.Now()
		}

		record, err := dir.LoadRun()
		if err != nil {
			return fmt.Errorf("read the run file: %w", err)
		}

		if record.SecretsUnread {
			return notice(stoppedFor(record.Problem))
		}

		if !record.StartedAt.IsZero() || record.Problem != "" {
			return nil
		}

		if time.Since(lastRunning) >= notRunningLimit {
			return notice(notStartedText + background.LogPath(home))
		}

		select {
		case <-time.After(outcomePoll):
		case <-ctx.Done():
			return errStillStarting
		}
	}
}

func settleBackground(
	ctx context.Context, term terminal, home string,
	wasLoaded, keepStopped bool, cause error, retry string,
) error {
	if keepStopped {
		if retry == "" {
			return errors.Join(cause, notice(stoppedText))
		}

		return errors.Join(cause, notice(stoppedText+" "+retry))
	}

	return restoreBackground(ctx, term, home, wasLoaded, cause)
}

func restoreBackground(
	ctx context.Context, term terminal, home string, wasLoaded bool, cause error,
) error {
	if !wasLoaded {
		return cause
	}

	detached := context.WithoutCancel(ctx)

	if ctx.Err() != nil {
		_ = say(term, restoreWaitText)

		_ = background.WaitUnloaded(detached)
	}

	err := background.Load(detached, home)
	if err != nil {
		return errors.Join(
			cause, fmt.Errorf("%s %w", stoppedStartText, err),
		)
	}

	return errors.Join(cause, errRunsAgain)
}
