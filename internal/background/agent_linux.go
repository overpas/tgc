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
	"strings"
	"time"

	"github.com/overpas/tgc/internal/background/systemd"
	"github.com/overpas/tgc/internal/background/xdg"
)

const (
	unitName     = "tgc.service"
	unitDirMode  = 0o755
	stopWaitSecs = int(exitWait / time.Second)
)

var errUnitFolder = errors.New("the user manager of systemd does not read the unit folder")

type unitSite struct {
	folder     string
	managed    bool
	managerErr error
}

func preferredFolder() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find the config folder: %w", err)
	}

	return filepath.Join(config, systemd.UserFolderName), nil
}

func chooseSite(answer result, answerErr error, home, preferred string) unitSite {
	if answerErr != nil {
		return unitSite{folder: preferred, managed: false, managerErr: answerErr}
	}

	if answer.code != 0 {
		return unitSite{
			folder:  preferred,
			managed: false,
			managerErr: fmt.Errorf(
				"%w: show: %s", errSystemctl, strings.TrimSpace(answer.output),
			),
		}
	}

	folder, found := systemd.UserFolder(answer.output, home, preferred)
	if !found {
		return unitSite{folder: preferred, managed: false, managerErr: nil}
	}

	return unitSite{folder: folder, managed: true, managerErr: nil}
}

func findSite(ctx context.Context, home string) (unitSite, error) {
	preferred, err := preferredFolder()
	if err != nil {
		return unitSite{}, err
	}

	answer, answerErr := systemctl(ctx, showVerb, "-p", unitPathProp)

	return chooseSite(answer, answerErr, home, preferred), nil
}

func installPath(ctx context.Context, home string) (string, error) {
	site, err := findSite(ctx, home)
	if err != nil {
		return "", err
	}

	if site.managerErr != nil {
		return "", site.managerErr
	}

	if !site.managed {
		return "", fmt.Errorf(
			"%w: it does not look for units in %s. Run tgc setup again in a session "+
				"that has the XDG_CONFIG_HOME of the manager", errUnitFolder, site.folder,
		)
	}

	return filepath.Join(site.folder, unitName), nil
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
	site, err := findSite(ctx, home)
	if err != nil {
		return Agent{}, false, err
	}

	return readUnit(filepath.Join(site.folder, unitName))
}

func readUnit(path string) (Agent, bool, error) {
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
	site, err := findSite(ctx, home)
	if err != nil {
		return err
	}

	path := filepath.Join(site.folder, unitName)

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
