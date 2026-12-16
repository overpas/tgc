//go:build darwin && !standin

package background

import (
	"context"
	"fmt"
	"os/exec"
)

const (
	launchctlPath = "/bin/launchctl"
	osascriptPath = "/usr/bin/osascript"
)

func launchctl(ctx context.Context, args ...string) (result, error) {
	return call(ctx, launchctlPath, args...)
}

func Notify(ctx context.Context, message string) error {
	command := exec.CommandContext(ctx, osascriptPath, "-e", "on run argv")
	command.Args = append(
		command.Args, "-e", `display notification (item 1 of argv) with title "tgc"`,
		"-e", "end run", message,
	)

	err := command.Run()
	if err != nil {
		return fmt.Errorf("show the notification: %w", err)
	}

	return nil
}
