package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/overpas/tgc/e2e/internal/fakeservice"
)

const (
	usageExit     = 2
	notLoadedExit = 113
	bootoutExit   = 3
	refusedExit   = 1
	refuseName    = "FAKELAUNCHCTL_REFUSE"
	bootstrapExit = 5
	slowExitName  = "FAKELAUNCHCTL_SLOW_EXIT"
	minArgs       = 2
	bootstrapArgs = 3
	planFile      = "agent.plist"
	plutilPath    = "/usr/bin/plutil"
	bootoutSuffix = ".bootout"
)

var (
	errLoaded    = errors.New("the service is loaded")
	errNoProgram = errors.New("the plist names no program")
)

func main() {
	os.Exit(execute(os.Args[1:]))
}

func execute(args []string) int {
	if len(args) < minArgs {
		_, _ = fmt.Fprintln(os.Stderr, "usage: launchctl bootstrap|bootout|print <domain> [<plist>]")

		return usageExit
	}

	if args[0] == os.Getenv(refuseName) {
		_, _ = fmt.Fprintln(os.Stderr, "refused", args[0])

		return refusedExit
	}

	switch args[0] {
	case "bootstrap":
		if len(args) < bootstrapArgs {
			return usageExit
		}

		return bootstrap(args[bootstrapArgs-1])
	case "bootout":
		return bootout(args[1])
	case "print":
		return printService(args[1])
	case fakeservice.SupervisorVerb:
		return supervise(args[1])
	}

	_, _ = fmt.Fprintf(os.Stderr, "unknown verb %q\n", args[0])

	return usageExit
}

func stateDir(label string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}

	return filepath.Join(home, ".tgc-standin", "launchd", label), nil
}

func labelOf(target string) string {
	parts := strings.Split(target, "/")

	return parts[len(parts)-1]
}

func refuse(reason error) int {
	_, _ = fmt.Fprintln(os.Stderr, "Bootstrap failed: 5: Input/output error:", reason)

	return bootstrapExit
}

func prepare(plistPath string) (string, error) {
	plistRoot, err := os.OpenRoot(filepath.Dir(plistPath))
	if err != nil {
		return "", fmt.Errorf("open the agent folder: %w", err)
	}

	defer func() { _ = plistRoot.Close() }()

	data, err := plistRoot.ReadFile(filepath.Base(plistPath))
	if err != nil {
		return "", fmt.Errorf("read the agent file: %w", err)
	}

	agent, err := parseService(data)
	if err != nil {
		return "", fmt.Errorf("parse the agent file: %w", err)
	}

	dir, err := stateDir(agent.Label)
	if err != nil {
		return "", err
	}

	if fakeservice.Loaded(dir) {
		return "", errLoaded
	}

	err = errors.Join(os.RemoveAll(dir), os.MkdirAll(dir, fakeservice.StateMode))
	if err != nil {
		return "", fmt.Errorf("make the state folder: %w", err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("open the state folder: %w", err)
	}

	defer func() { _ = root.Close() }()

	err = root.WriteFile(planFile, data, fakeservice.FileMode)
	if err != nil {
		return "", fmt.Errorf("copy the agent file: %w", err)
	}

	return dir, nil
}

func bootstrap(plistPath string) int {
	dir, err := prepare(plistPath)
	if err != nil {
		return refuse(err)
	}

	err = fakeservice.Spawn(dir, func() bool { return fakeservice.Loaded(dir) })
	if err != nil {
		return refuse(err)
	}

	return 0
}

func bootout(target string) int {
	dir, err := stateDir(labelOf(target))
	if err != nil || !fakeservice.Loaded(dir) {
		_, _ = fmt.Fprintln(os.Stderr, "Boot-out failed: 3: No such process")

		return bootoutExit
	}

	recordBootout(dir, labelOf(target))

	err = syscall.Kill(fakeservice.ReadPid(dir, fakeservice.SupervisorFile), syscall.SIGTERM)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "Boot-out failed:", err)

		return bootoutExit
	}

	return 0
}

func recordBootout(dir, label string) {
	plan, err := fakeservice.ReadFile(dir, planFile)
	if err != nil {
		return
	}

	agent, err := parseService(plan)
	if err != nil {
		return
	}

	fakeservice.RecordStop(dir, label+bootoutSuffix, agent.Program)
}

func printService(target string) int {
	dir, err := stateDir(labelOf(target))
	if err != nil || !fakeservice.Loaded(dir) {
		_, _ = fmt.Fprintf(os.Stderr, "Could not find service %q in domain\n", labelOf(target))

		return notLoadedExit
	}

	pid := fakeservice.ReadPid(dir, fakeservice.ProgramFile)
	if fakeservice.Alive(pid) {
		_, _ = fmt.Fprintf(os.Stdout, "%s = {\n\tstate = running\n\tpid = %d\n}\n", target, pid)
	} else {
		_, _ = fmt.Fprintf(os.Stdout, "%s = {\n\tstate = not running\n}\n", target)
	}

	return 0
}

func supervise(dir string) int {
	data, err := fakeservice.ReadFile(dir, planFile)
	if err != nil {
		return 1
	}

	agent, err := parseService(data)
	if err != nil {
		return 1
	}

	return fakeservice.Supervise(dir, fakeservice.Settings{
		Program:     agent.Program,
		Environment: agent.Environment,
		LogPath:     agent.LogPath,
		RestartWait: time.Duration(agent.Throttle) * time.Second,
		StopWait:    time.Duration(agent.ExitTimeout) * time.Second,
	}, fakeservice.Policy{
		SlowExitName: slowExitName,
		OnCleanExit:  func(_ string, stopped <-chan os.Signal) { <-stopped },
		Finish:       removeState,
	})
}

func removeState(dir string) {
	parent, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return
	}

	defer func() { _ = parent.Close() }()

	_ = parent.RemoveAll(filepath.Base(dir))
}

type service struct {
	Label       string
	Program     string
	Environment map[string]string
	LogPath     string
	Throttle    int
	ExitTimeout int
}

func parseService(data []byte) (service, error) {
	command := exec.CommandContext(
		context.Background(), plutilPath, "-convert", "json", "-o", "-", "-",
	)
	command.Stdin = bytes.NewReader(data)

	output, err := command.Output()
	if err != nil {
		return service{}, fmt.Errorf("convert the plist: %w", err)
	}

	var decoded map[string]any

	err = json.Unmarshal(output, &decoded)
	if err != nil {
		return service{}, fmt.Errorf("decode the plist: %w", err)
	}

	arguments, _ := decoded["ProgramArguments"].([]any)
	if len(arguments) == 0 {
		return service{}, errNoProgram
	}

	program, _ := arguments[0].(string)
	label, _ := decoded["Label"].(string)
	logPath, _ := decoded["StandardOutPath"].(string)
	throttle, _ := decoded["ThrottleInterval"].(float64)
	exitTimeout, _ := decoded["ExitTimeOut"].(float64)
	raw, _ := decoded["EnvironmentVariables"].(map[string]any)
	environment := make(map[string]string, len(raw))

	for name, value := range raw {
		environment[name], _ = value.(string)
	}

	return service{
		Label: label, Program: program, Environment: environment, LogPath: logPath,
		Throttle: int(throttle), ExitTimeout: int(exitTimeout),
	}, nil
}
