package background

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"
)

const (
	unloadMargin = 5 * time.Second
	unloadPoll   = 250 * time.Millisecond
)

type State struct {
	Loaded  bool
	Running bool
}

type result struct {
	output string
	code   int
}

func call(ctx context.Context, path string, args ...string) (result, error) {
	command := exec.CommandContext(ctx, path)
	command.Args = append(command.Args, args...)

	output, err := command.CombinedOutput()

	exit, isExit := errors.AsType[*exec.ExitError](err)
	if isExit {
		return result{output: string(output), code: exit.ExitCode()}, nil
	}

	if err != nil {
		return result{}, fmt.Errorf("run %s: %w", filepath.Base(path), err)
	}

	return result{output: string(output), code: 0}, nil
}

func absent() State {
	return State{Loaded: false, Running: false}
}

func WaitUnloaded(ctx context.Context) error {
	deadline := time.Now().Add(exitWait + unloadMargin)

	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return fmt.Errorf("wait for tgc to leave launchd: %w", context.Cause(ctx))
		}

		state, err := Inspect(ctx)

		stillLoaded := err == nil && state.Loaded
		if !stillLoaded && ctx.Err() == nil {
			return nil
		}

		select {
		case <-time.After(unloadPoll):
		case <-ctx.Done():
		}
	}

	return nil
}
