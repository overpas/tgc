package background

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	notLoadedCode  = 113
	noProcessCode  = 3
	stateKey       = "state"
	pidKey         = "pid"
	runningState   = "running"
	settingsPath   = "System Settings (General, Login Items & Extensions)"
	TurnOffGuide   = "To turn tgc off, switch it off in " + settingsPath + "."
	unloadMargin   = 5 * time.Second
	unloadPoll     = 250 * time.Millisecond
	bootstrapGuide = "If you turned tgc off in " + settingsPath + ", turn it on there."
)

var errLaunchctl = errors.New("launchctl failed")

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

func domain() string {
	return "gui/" + strconv.Itoa(os.Getuid())
}

func target() string {
	return domain() + "/" + label
}

func Inspect(ctx context.Context) (State, error) {
	answer, err := launchctl(ctx, "print", target())
	if err != nil {
		return absent(), err
	}

	if answer.code == notLoadedCode {
		return absent(), nil
	}

	if answer.code != 0 {
		return absent(), fmt.Errorf(
			"%w: print: %s", errLaunchctl, strings.TrimSpace(answer.output),
		)
	}

	return parseState(answer.output), nil
}

func parseState(output string) State {
	state := State{Loaded: true, Running: false}
	pid := 0
	seen := map[string]bool{}
	scanner := bufio.NewScanner(strings.NewReader(output))

	for scanner.Scan() {
		name, value, found := strings.Cut(strings.TrimSpace(scanner.Text()), " = ")
		if !found || seen[name] {
			continue
		}

		seen[name] = true

		switch name {
		case stateKey:
			state.Running = value == runningState
		case pidKey:
			pid, _ = strconv.Atoi(value)
		}
	}

	state.Running = state.Running || pid > 0

	return state
}

func Load(ctx context.Context, home string) error {
	answer, err := launchctl(ctx, "bootstrap", domain(), plistPath(home))
	if err != nil {
		return err
	}

	if answer.code != 0 {
		return fmt.Errorf(
			"%w: bootstrap: %s. %s", errLaunchctl, strings.TrimSpace(answer.output), bootstrapGuide,
		)
	}

	return nil
}

func Unload(ctx context.Context) error {
	answer, err := launchctl(ctx, "bootout", target())
	if err != nil {
		return err
	}

	if answer.code == notLoadedCode || answer.code == noProcessCode {
		return nil
	}

	if answer.code != 0 {
		return fmt.Errorf("%w: bootout: %s", errLaunchctl, strings.TrimSpace(answer.output))
	}

	return WaitUnloaded(ctx)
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
