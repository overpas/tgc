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
)

const (
	unitName     = "tgc.service"
	unitDirMode  = 0o755
	enableVerb   = "enable"
	disableVerb  = "disable"
	reloadVerb   = "daemon-reload"
	userFlag     = "--user"
	stopWaitSecs = int(exitWait / time.Second)
)

func unitPath(home string) string {
	return systemd.UnitPath(home, os.Getenv("XDG_CONFIG_HOME"), unitName)
}

func Install(ctx context.Context, home string, agent Agent) error {
	err := os.MkdirAll(filepath.Dir(unitPath(home)), unitDirMode)
	if err != nil {
		return fmt.Errorf("make the folder of the unit file: %w", err)
	}

	logPath := LogPath(home)

	err = os.MkdirAll(filepath.Dir(logPath), privateDirMode)
	if err != nil {
		return fmt.Errorf("make the folder of the log: %w", err)
	}

	log, err := openIn(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY)
	if err != nil {
		return fmt.Errorf("make the log: %w", err)
	}

	err = log.Close()
	if err != nil {
		return fmt.Errorf("make the log: %w", err)
	}

	environment := maps.Clone(agent.Environment)
	if environment == nil {
		environment = map[string]string{}
	}

	environment[markerName] = "1"

	text := systemd.Render(systemd.Service{
		Program:     agent.Program,
		Environment: environment,
		LogPath:     logPath,
		RestartWait: throttleWait,
		StopWait:    stopWaitSecs,
	})

	err = os.WriteFile(unitPath(home), text, privateMode)
	if err != nil {
		return fmt.Errorf("write the unit file: %w", err)
	}

	err = os.Chmod(unitPath(home), privateMode)
	if err != nil {
		return fmt.Errorf("protect the unit file: %w", err)
	}

	err = manage(ctx, reloadVerb)
	if err != nil {
		return err
	}

	return manage(ctx, enableVerb, unitName)
}

func Read(home string) (Agent, bool, error) {
	file, err := openIn(unitPath(home), os.O_RDONLY)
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

	service, err := systemd.Parse(data)
	if err != nil {
		return Agent{}, false, fmt.Errorf("read the unit file: %w", err)
	}

	delete(service.Environment, markerName)

	return Agent{Program: service.Program, Environment: service.Environment}, true, nil
}

func Remove(ctx context.Context, home string) error {
	_, statErr := os.Stat(unitPath(home))
	if errors.Is(statErr, os.ErrNotExist) {
		return nil
	}

	err := manage(ctx, disableVerb, unitName)
	if err != nil {
		return err
	}

	err = os.Remove(unitPath(home))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete the unit file: %w", err)
	}

	return manage(ctx, reloadVerb)
}

func manage(ctx context.Context, args ...string) error {
	answer, err := systemctl(ctx, append([]string{userFlag}, args...)...)
	if err != nil {
		return err
	}

	if answer.code != 0 {
		return fmt.Errorf("%w: %s: %s", errSystemctl, args[0], strings.TrimSpace(answer.output))
	}

	return nil
}
