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
	notLoadedCode  = 5
	userFlag       = "--user"
	enableVerb     = "enable"
	disableVerb    = "disable"
	reloadVerb     = "daemon-reload"
	startVerb      = "start"
	stopVerb       = "stop"
	showVerb       = "show"
	isEnabledVerb  = "is-enabled"
	showProps      = "LoadState,ActiveState,SubState,MainPID"
	unitPathProp   = "UnitPath"
	disabledAnswer = "disabled"
	maskedAnswer   = "masked"
	enableGuide    = "systemctl --user enable " + unitName
	unmaskGuide    = "systemctl --user unmask " + unitName
	TurnOffGuide   = "To turn tgc off, run: systemctl --user disable --now " + unitName
	startGuide     = "If you turned tgc off with systemd, turn it on with: " + enableGuide
	maskedGuide    = "systemd masks tgc. Unmask it with: " + unmaskGuide + ", then run: " + enableGuide
	disabledNotice = "The start of tgc at login is off. Turn it on with: " + enableGuide
)

var errSystemctl = errors.New("systemctl failed")

type startAtLoginOffError string

func (e startAtLoginOffError) Error() string { return string(e) }

func scoped(args []string) []string {
	return append([]string{userFlag}, args...)
}

func systemctlOK(ctx context.Context, args ...string) error {
	answer, err := systemctl(ctx, args...)
	if err != nil {
		return err
	}

	if answer.code != 0 {
		return fmt.Errorf("%w: %s: %s", errSystemctl, args[0], strings.TrimSpace(answer.output))
	}

	return nil
}

func Inspect(ctx context.Context) (State, error) {
	answer, err := systemctl(ctx, showVerb, "-p", showProps, unitName)
	if err != nil {
		return absent(), err
	}

	if answer.code != 0 {
		return absent(), fmt.Errorf(
			"%w: show: %s", errSystemctl, strings.TrimSpace(answer.output),
		)
	}

	state := systemd.ParseShow(answer.output)

	return State{Loaded: state.Loaded, Running: state.Running}, nil
}

func loginProblem(output string) error {
	switch strings.TrimSpace(output) {
	case maskedAnswer, maskedAnswer + "-runtime":
		return startAtLoginOffError(maskedGuide)
	case disabledAnswer:
		return startAtLoginOffError(disabledNotice)
	}

	return nil
}

func Load(ctx context.Context, _ string) error {
	answer, err := systemctl(ctx, isEnabledVerb, unitName)
	if err != nil {
		return err
	}

	err = loginProblem(answer.output)
	if err != nil {
		return err
	}

	answer, err = systemctl(ctx, startVerb, unitName)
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
	answer, err := systemctl(ctx, stopVerb, unitName)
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
