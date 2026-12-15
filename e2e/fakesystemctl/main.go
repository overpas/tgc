package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/overpas/tgc/e2e/internal/fakeservice"
)

const (
	usageExit     = 2
	notLoadedExit = 5
	refusedExit   = 1
	refuseName    = "FAKESYSTEMCTL_REFUSE"
	slowExitName  = "FAKESYSTEMCTL_SLOW_EXIT"
	unitPathName  = "FAKESYSTEMCTL_UNIT_PATH"
	minArgs       = 2
	planFile      = "unit.service"
	enabledFile   = "enabled"
	exitedFile    = "exited"
	stopSuffix    = ".stop"
	userFlag      = "--user"
	unitPathProp  = "UnitPath"
)

var errNoUnit = errors.New("the unit file names no program")

func main() {
	os.Exit(execute(os.Args[1:]))
}

func execute(args []string) int {
	if len(args) > 0 && args[0] == userFlag {
		args = args[1:]
	}

	if len(args) < 1 {
		_, _ = fmt.Fprintln(os.Stderr, "usage: systemctl --user <verb> <unit>")

		return usageExit
	}

	if args[0] == os.Getenv(refuseName) {
		_, _ = fmt.Fprintln(os.Stderr, "refused", args[0])

		return refusedExit
	}

	if args[0] == "daemon-reload" {
		return 0
	}

	if args[0] == "show" && slices.Contains(args, unitPathProp) {
		return showUnitPath()
	}

	return unitVerb(args)
}

func unitVerb(args []string) int {
	if args[0] == fakeservice.SupervisorVerb && len(args) > 1 {
		return supervise(args[1])
	}

	unit := args[len(args)-1]
	if len(args) < minArgs {
		return usageExit
	}

	switch args[0] {
	case "enable":
		return enable(unit, true)
	case "disable":
		return enable(unit, false)
	case "start":
		return start(unit)
	case "is-enabled":
		return isEnabled(unit)
	case "stop":
		return stop(unit)
	case "show":
		return show(unit)
	}

	_, _ = fmt.Fprintf(os.Stderr, "unknown verb %q\n", args[0])

	return usageExit
}

func home() (string, error) {
	path, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}

	return path, nil
}

func stateDir(unit string) (string, error) {
	path, err := home()
	if err != nil {
		return "", err
	}

	return filepath.Join(path, ".tgc-standin", "systemd", unit), nil
}

func unitFolder() (string, error) {
	path, err := home()
	if err != nil {
		return "", err
	}

	return filepath.Join(path, ".config", "systemd", "user"), nil
}

func unitFile(unit string) (string, error) {
	folder, err := unitFolder()
	if err != nil {
		return "", err
	}

	return filepath.Join(folder, unit), nil
}

func showUnitPath() int {
	folder, err := unitFolder()
	if err != nil {
		return refusedExit
	}

	managerFolder := os.Getenv(unitPathName)
	if managerFolder != "" {
		folder = managerFolder
	}

	_, _ = fmt.Fprintf(os.Stdout, "UnitPath=%s /etc/systemd/user\n", folder)

	return 0
}

func enable(unit string, enabled bool) int {
	file, err := unitFile(unit)
	dir, dirErr := stateDir(unit)

	if err != nil || dirErr != nil {
		return refusedExit
	}

	_, statErr := os.Stat(file)
	if statErr != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Unit file %s does not exist.\n", unit)

		return refusedExit
	}

	err = os.MkdirAll(dir, fakeservice.StateMode)
	if err != nil {
		return refusedExit
	}

	if !enabled {
		_ = os.Remove(filepath.Join(dir, enabledFile))

		return 0
	}

	err = fakeservice.WriteFile(dir, enabledFile, nil)
	if err != nil {
		return refusedExit
	}

	return 0
}

func refuse(reason error) int {
	_, _ = fmt.Fprintln(os.Stderr, "Failed to start unit:", reason)

	return refusedExit
}

func start(unit string) int {
	dir, err := stateDir(unit)
	if err != nil {
		return refuse(err)
	}

	fakeservice.RemoveFile(dir, exitedFile)

	if fakeservice.Loaded(dir) {
		return 0
	}

	file, err := unitFile(unit)
	if err != nil {
		return refuse(err)
	}

	data, err := fakeservice.ReadFile(filepath.Dir(file), filepath.Base(file))
	if err != nil {
		return refuse(err)
	}

	err = os.MkdirAll(dir, fakeservice.StateMode)
	if err == nil {
		err = fakeservice.WriteFile(dir, planFile, data)
	}

	if err != nil {
		return refuse(err)
	}

	return launchSupervisor(dir)
}

func launchSupervisor(dir string) int {
	err := fakeservice.Spawn(dir, func() bool {
		_, exitedErr := fakeservice.ReadFile(dir, exitedFile)

		return fakeservice.Loaded(dir) || exitedErr == nil
	})
	if err != nil {
		return refuse(err)
	}

	return 0
}

func stop(unit string) int {
	dir, err := stateDir(unit)
	if err == nil {
		fakeservice.RemoveFile(dir, exitedFile)
	}

	if err != nil || !fakeservice.Loaded(dir) {
		_, _ = fmt.Fprintf(os.Stderr, "Failed to stop %s: Unit %s not loaded.\n", unit, unit)

		return notLoadedExit
	}

	recordStop(dir, unit)

	err = syscall.Kill(fakeservice.ReadPid(dir, fakeservice.SupervisorFile), syscall.SIGTERM)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "Failed to stop:", err)

		return refusedExit
	}

	return 0
}

func show(unit string) int {
	dir, err := stateDir(unit)
	if err != nil {
		return refusedExit
	}

	file, err := unitFile(unit)
	if err != nil {
		return refusedExit
	}

	_, statErr := os.Stat(file)
	if statErr != nil {
		_, _ = fmt.Fprint(
			os.Stdout, "LoadState=not-found\nActiveState=inactive\nSubState=dead\nMainPID=0\n",
		)

		return 0
	}

	pid := fakeservice.ReadPid(dir, fakeservice.ProgramFile)

	switch {
	case !fakeservice.Loaded(dir):
		_, _ = fmt.Fprint(os.Stdout, "LoadState=loaded\nActiveState=inactive\nSubState=dead\nMainPID=0\n")
	case fakeservice.Alive(pid):
		_, _ = fmt.Fprintf(
			os.Stdout, "LoadState=loaded\nActiveState=active\nSubState=running\nMainPID=%d\n", pid,
		)
	default:
		_, _ = fmt.Fprint(
			os.Stdout, "LoadState=loaded\nActiveState=activating\nSubState=auto-restart\nMainPID=0\n",
		)
	}

	return 0
}

func isEnabled(unit string) int {
	dir, err := stateDir(unit)
	if err != nil {
		return refusedExit
	}

	_, readErr := fakeservice.ReadFile(dir, enabledFile)
	if readErr != nil {
		_, _ = fmt.Fprintln(os.Stdout, "disabled")

		return refusedExit
	}

	_, _ = fmt.Fprintln(os.Stdout, "enabled")

	return 0
}

type unitSettings struct {
	Program     string
	Environment map[string]string
	LogPath     string
	RestartWait int
	StopWait    int
}

func unquote(text string, dollar bool) string {
	inner := strings.TrimSuffix(strings.TrimPrefix(text, `"`), `"`)

	var out strings.Builder

	for index := 0; index < len(inner); index++ {
		char := inner[index]
		next := byte(0)

		if index+1 < len(inner) {
			next = inner[index+1]
		}

		switch {
		case char == '\\' && next == 'n':
			out.WriteByte('\n')

			index++
		case char == '\\' && next == 'r':
			out.WriteByte('\r')

			index++
		case char == '\\' && next == 't':
			out.WriteByte('\t')

			index++
		case char == '\\' && next != 0:
			out.WriteByte(next)

			index++
		case char == '%' && next == '%', char == '$' && next == '$' && dollar:
			out.WriteByte(char)

			index++
		default:
			out.WriteByte(char)
		}
	}

	return out.String()
}

func parseUnit(data []byte) (unitSettings, error) {
	settings := unitSettings{
		Program: "", Environment: map[string]string{}, LogPath: "", RestartWait: 0, StopWait: 0,
	}

	for line := range strings.SplitSeq(string(data), "\n") {
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}

		switch key {
		case "ExecStart":
			settings.Program = unquote(value, true)
		case "Environment":
			name, text, _ := strings.Cut(unquote(value, false), "=")
			settings.Environment[name] = text
		case "RestartSec":
			settings.RestartWait, _ = strconv.Atoi(value)
		case "TimeoutStopSec":
			settings.StopWait, _ = strconv.Atoi(value)
		case "StandardOutput":
			settings.LogPath = strings.ReplaceAll(strings.TrimPrefix(value, "append:"), "%%", "%")
		}
	}

	if settings.Program == "" {
		return unitSettings{}, errNoUnit
	}

	return settings, nil
}

func supervise(dir string) int {
	data, err := fakeservice.ReadFile(dir, planFile)
	if err != nil {
		return 1
	}

	settings, err := parseUnit(data)
	if err != nil {
		return 1
	}

	return fakeservice.Supervise(dir, fakeservice.Settings{
		Program:     settings.Program,
		Environment: settings.Environment,
		LogPath:     settings.LogPath,
		RestartWait: time.Duration(settings.RestartWait) * time.Second,
		StopWait:    time.Duration(settings.StopWait) * time.Second,
	}, fakeservice.Policy{
		SlowExitName: slowExitName,
		OnCleanExit: func(dir string, _ <-chan os.Signal) {
			_ = fakeservice.WriteFile(dir, exitedFile, nil)
		},
		Finish: func(dir string) {
			fakeservice.RemoveFile(dir, fakeservice.ProgramFile)
			fakeservice.RemoveFile(dir, fakeservice.SupervisorFile)
		},
	})
}

func recordStop(dir, unit string) {
	data, err := fakeservice.ReadFile(dir, planFile)
	if err != nil {
		return
	}

	settings, err := parseUnit(data)
	if err != nil {
		return
	}

	fakeservice.RecordStop(dir, unit+stopSuffix, settings.Program)
}
