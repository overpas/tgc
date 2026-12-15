//go:build linux

package background

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/overpas/tgc/internal/background/systemd"
	"github.com/overpas/tgc/internal/background/xdg"
)

const (
	unitName     = "tgc.service"
	unitDirMode  = 0o755
	userFolder   = "systemd/user"
	stopWaitSecs = int(exitWait / time.Second)
)

var errUnitFolder = errors.New("the user manager of systemd does not read the unit folder")

func preferredFolder() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find the config folder: %w", err)
	}

	return filepath.Join(config, userFolder), nil
}

func managerFolder(ctx context.Context, home, preferred string) (string, bool) {
	answer, err := systemctl(ctx, showVerb, "-p", unitPathProp)
	if err != nil || answer.code != 0 {
		return "", false
	}

	return systemd.UserFolder(answer.output, home, preferred)
}

func unitPath(ctx context.Context, home string) (string, error) {
	preferred, err := preferredFolder()
	if err != nil {
		return "", err
	}

	folder, found := managerFolder(ctx, home, preferred)
	if !found {
		folder = preferred
	}

	return filepath.Join(folder, unitName), nil
}

func installPath(ctx context.Context, home string) (string, error) {
	preferred, err := preferredFolder()
	if err != nil {
		return "", err
	}

	folder, found := managerFolder(ctx, home, preferred)
	if !found {
		return "", fmt.Errorf(
			"%w: it does not look for units in %s. Run tgc setup again in a session "+
				"that has the XDG_CONFIG_HOME of the manager", errUnitFolder, preferred,
		)
	}

	return filepath.Join(folder, unitName), nil
}

func Install(ctx context.Context, home string, agent Agent) error {
	path, err := installPath(ctx, home)
	if err != nil {
		return err
	}

	err = os.MkdirAll(filepath.Dir(path), unitDirMode)
	if err != nil {
		return fmt.Errorf("make the folder of the unit file: %w", err)
	}

	err = prepareLog(home)
	if err != nil {
		return err
	}

	environment := markedEnvironment(agent)
	maps.Copy(environment, xdg.Variables(os.Getenv(xdg.ConfigName), os.Getenv(xdg.StateName)))

	text := systemd.Render(systemd.Service{
		Command:     systemd.Command{Program: agent.Program, Environment: environment},
		LogPath:     LogPath(home),
		RestartWait: throttleWait,
		StopWait:    stopWaitSecs,
	})

	err = os.WriteFile(path, text, privateMode)
	if err != nil {
		return fmt.Errorf("write the unit file: %w", err)
	}

	err = os.Chmod(path, privateMode)
	if err != nil {
		return fmt.Errorf("protect the unit file: %w", err)
	}

	err = systemctlOK(ctx, reloadVerb)
	if err != nil {
		return err
	}

	return systemctlOK(ctx, enableVerb, unitName)
}

func Read(ctx context.Context, home string) (Agent, bool, error) {
	path, err := unitPath(ctx, home)
	if err != nil {
		return Agent{}, false, err
	}

	file, err := openIn(path, os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return emptyAgent(), false, nil
	}

	if err != nil {
		return Agent{}, false, fmt.Errorf("read the unit file: %w", err)
	}

	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(file)
	if err != nil {
		return Agent{}, false, fmt.Errorf("read the unit file: %w", err)
	}

	command, err := systemd.Parse(data)
	if err != nil {
		return Agent{}, false, fmt.Errorf("read the unit file: %w", err)
	}

	delete(command.Environment, markerName)

	return Agent{Program: command.Program, Environment: command.Environment}, true, nil
}

func Remove(ctx context.Context, home string) error {
	path, err := unitPath(ctx, home)
	if err != nil {
		return err
	}

	_, statErr := os.Stat(path)
	if errors.Is(statErr, os.ErrNotExist) {
		return nil
	}

	err = systemctlOK(ctx, disableVerb, unitName)
	if err != nil {
		return err
	}

	err = os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete the unit file: %w", err)
	}

	return systemctlOK(ctx, reloadVerb)
}
