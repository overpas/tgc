//go:build linux && !standin

package background

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

const (
	systemctlPath  = "/usr/bin/systemctl"
	systemctlAlt   = "/bin/systemctl"
	notifySendPath = "/usr/bin/notify-send"
	notifySendAlt  = "/bin/notify-send"
)

var errNoProgram = errors.New("the program is missing")

func exists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}

func systemctl(ctx context.Context, args ...string) (result, error) {
	switch {
	case exists(systemctlPath):
		return call(ctx, systemctlPath, scoped(args)...)
	case exists(systemctlAlt):
		return call(ctx, systemctlAlt, scoped(args)...)
	}

	return result{}, fmt.Errorf("%w: %s", errNoProgram, systemctlPath)
}

func Notify(ctx context.Context, message string) error {
	var command *exec.Cmd

	switch {
	case exists(notifySendPath):
		command = exec.CommandContext(ctx, notifySendPath)
	case exists(notifySendAlt):
		command = exec.CommandContext(ctx, notifySendAlt)
	default:
		return fmt.Errorf("%w: %s", errNoProgram, notifySendPath)
	}

	command.Args = append(command.Args, "--app-name", "tgc", "--", "tgc", message)

	err := command.Run()
	if err != nil {
		return fmt.Errorf("show the notification: %w", err)
	}

	return nil
}
