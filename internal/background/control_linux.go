//go:build linux

package background

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/overpas/tgc/internal/background/systemd"
)

const (
	notLoadedCode = 5
	showVerb      = "show"
	showProps     = "LoadState,ActiveState,SubState,MainPID"
	enableGuide   = "systemctl --user enable " + unitName
	TurnOffGuide  = "To turn tgc off, run: systemctl --user disable --now " + unitName
	startGuide    = "If you turned tgc off with systemd, turn it on with: " + enableGuide
)

var errSystemctl = errors.New("systemctl failed")

func Inspect(ctx context.Context) (State, error) {
	answer, err := systemctl(ctx, userFlag, showVerb, "-p", showProps, unitName)
	if err != nil {
		return absent(), err
	}

	if answer.code != 0 {
		return absent(), fmt.Errorf(
			"%w: show: %s", errSystemctl, strings.TrimSpace(answer.output),
		)
	}

	status := systemd.ParseShow(answer.output)

	return State{Loaded: status.Loaded, Running: status.Running}, nil
}

func Load(ctx context.Context, _ string) error {
	answer, err := systemctl(ctx, userFlag, "start", unitName)
	if err != nil {
		return err
	}

	if answer.code != 0 {
		return fmt.Errorf(
			"%w: start: %s. %s", errSystemctl, strings.TrimSpace(answer.output), startGuide,
		)
	}

	return nil
}

func Unload(ctx context.Context) error {
	answer, err := systemctl(ctx, userFlag, "stop", unitName)
	if err != nil {
		return err
	}

	if answer.code == notLoadedCode {
		return nil
	}

	if answer.code != 0 {
		return fmt.Errorf("%w: stop: %s", errSystemctl, strings.TrimSpace(answer.output))
	}

	return WaitUnloaded(ctx)
}
