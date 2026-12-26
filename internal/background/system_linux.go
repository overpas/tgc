//go:build linux && !standin

package background

import (
	"context"
	"errors"
	"fmt"
	"os/exec"

	"github.com/overpas/tgc/internal/systemprogram"
)

var errNoProgram = errors.New("the program is missing")

func systemctl(ctx context.Context, args ...string) (result, error) {
	path, found := systemprogram.Find("systemctl")
	if !found {
		return result{}, fmt.Errorf("%w: systemctl", errNoProgram)
	}

	return call(ctx, path, scoped(args)...)
}

func Notify(ctx context.Context, message string) error {
	path, found := systemprogram.Find("notify-send")
	if !found {
		return fmt.Errorf("%w: notify-send", errNoProgram)
	}

	command := notification(ctx, path, message)

	err := command.Run()
	if err != nil {
		return fmt.Errorf("show the notification: %w", err)
	}

	return nil
}

func notification(ctx context.Context, path, message string) *exec.Cmd {
	command := exec.CommandContext(ctx, path)
	command.Args = append(command.Args, "--app-name", "tgc", "--", "tgc", message)

	return command
}
