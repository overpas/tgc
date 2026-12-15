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

func unitPath() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find the config folder: %w", err)
	}

	return filepath.Join(config, userFolder, unitName), nil
}

func Install(ctx context.Context, home string, agent Agent) error {
	path, err := unitPath()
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

	err = userctl(ctx, reloadVerb)
	if err != nil {
		return err
	}

	return userctl(ctx, enableVerb, unitName)
}

func Read(_ string) (Agent, bool, error) {
	path, err := unitPath()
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

func Remove(ctx context.Context, _ string) error {
	path, err := unitPath()
	if err != nil {
		return err
	}

	_, statErr := os.Stat(path)
	if errors.Is(statErr, os.ErrNotExist) {
		return nil
	}

	err = userctl(ctx, disableVerb, unitName)
	if err != nil {
		return err
	}

	err = os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete the unit file: %w", err)
	}

	return userctl(ctx, reloadVerb)
}
