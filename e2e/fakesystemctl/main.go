package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	usageExit      = 2
	notLoadedExit  = 5
	inactiveExit   = 3
	refusedExit    = 1
	refuseName     = "FAKESYSTEMCTL_REFUSE"
	slowExitName   = "FAKESYSTEMCTL_SLOW_EXIT"
	stateMode      = 0o700
	fileMode       = 0o600
	startPolls     = 100
	pollWait       = 50 * time.Millisecond
	minArgs        = 2
	supervisorVerb = "supervise"
	supervisorFile = "supervisor.pid"
	programFile    = "program.pid"
	planFile       = "unit.service"
	enabledFile    = "enabled"
	exitedFile     = "exited"
	notLoadedPrint = 113
	stopSuffix     = ".stop"
	userFlag       = "--user"
)

var (
	errStalled = errors.New("the supervisor did not start")
	errNoUnit  = errors.New("the unit file names no program")
)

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

	return unitVerb(args)
}

func unitVerb(args []string) int {
	if args[0] == supervisorVerb && len(args) > 1 {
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
	case "stop", "bootout":
		return stop(unit)
	case "print":
		return printUnit(unit)
	case "show":
		return show(unit)
	case "is-active":
		return isActive(unit)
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

func unitFile(unit string) (string, error) {
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		path, err := home()
		if err != nil {
			return "", err
		}

		config = filepath.Join(path, ".config")
	}

	return filepath.Join(config, "systemd", "user", unit), nil
}

func readFile(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", filepath.Base(dir), err)
	}

	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}

	return data, nil
}

func readPid(dir, name string) int {
	data, err := readFile(dir, name)
	if err != nil {
		return 0
	}

	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0
	}

	return pid
}

func writeFile(dir, name string, data []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open the state folder: %w", err)
	}

	defer func() { _ = root.Close() }()

	err = root.WriteFile(name, data, fileMode)
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}

	return nil
}

func writePid(dir, name string, pid int) error {
	return writeFile(dir, name, []byte(strconv.Itoa(pid)))
}

func alive(pid int) bool {
	return pid > 0 && syscall.Kill(pid, 0) == nil
}

func loaded(dir string) bool {
	return alive(readPid(dir, supervisorFile))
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

	err = os.MkdirAll(dir, stateMode)
	if err != nil {
		return refusedExit
	}

	if !enabled {
		_ = os.Remove(filepath.Join(dir, enabledFile))

		return 0
	}

	err = writeFile(dir, enabledFile, nil)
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

	removeFile(dir, exitedFile)

	if loaded(dir) {
		return 0
	}

	file, err := unitFile(unit)
	if err != nil {
		return refuse(err)
	}

	data, err := readFile(filepath.Dir(file), filepath.Base(file))
	if err != nil {
		return refuse(err)
	}

	err = os.MkdirAll(dir, stateMode)
	if err == nil {
		err = writeFile(dir, planFile, data)
	}

	if err != nil {
		return refuse(err)
	}

	return launchSupervisor(dir)
}

func launchSupervisor(dir string) int {
	self, err := os.Executable()
	if err != nil {
		return refuse(err)
	}

	command := new(exec.Cmd)
	command.Path = self
	command.Args = []string{self, supervisorVerb, dir}
	command.SysProcAttr = new(syscall.SysProcAttr)
	command.SysProcAttr.Setsid = true

	err = command.Start()
	if err != nil {
		return refuse(err)
	}

	_ = command.Process.Release()

	for range startPolls {
		_, exitedErr := readFile(dir, exitedFile)
		if loaded(dir) || exitedErr == nil {
			return 0
		}

		time.Sleep(pollWait)
	}

	return refuse(errStalled)
}

func stop(unit string) int {
	dir, err := stateDir(unit)
	if err == nil {
		removeFile(dir, exitedFile)
	}

	if err != nil || !loaded(dir) {
		_, _ = fmt.Fprintf(os.Stderr, "Failed to stop %s: Unit %s not loaded.\n", unit, unit)

		return notLoadedExit
	}

	recordStop(dir, unit)

	err = syscall.Kill(readPid(dir, supervisorFile), syscall.SIGTERM)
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

	pid := readPid(dir, programFile)

	switch {
	case !loaded(dir):
		_, _ = fmt.Fprint(os.Stdout, "LoadState=loaded\nActiveState=inactive\nSubState=dead\nMainPID=0\n")
	case alive(pid):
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

func printUnit(unit string) int {
	dir, err := stateDir(unit)
	if err != nil {
		return refusedExit
	}

	pid := readPid(dir, programFile)
	_, exitedErr := readFile(dir, exitedFile)

	switch {
	case loaded(dir) && alive(pid):
		_, _ = fmt.Fprintf(os.Stdout, "%s = {\n\tstate = running\n\tpid = %d\n}\n", unit, pid)
	case loaded(dir) || exitedErr == nil:
		_, _ = fmt.Fprintf(os.Stdout, "%s = {\n\tstate = not running\n}\n", unit)
	default:
		_, _ = fmt.Fprintf(os.Stderr, "Could not find service %q in domain\n", unit)

		return notLoadedPrint
	}

	return 0
}

func isActive(unit string) int {
	dir, err := stateDir(unit)
	if err != nil || !loaded(dir) {
		_, _ = fmt.Fprintln(os.Stdout, "inactive")

		return inactiveExit
	}

	_, _ = fmt.Fprintln(os.Stdout, "active")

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

func passed(name string) bool {
	return name == "HOME" || strings.HasPrefix(name, "TGC_STANDIN_") ||
		strings.HasPrefix(name, "FAKECLAUDE_")
}

func programEnvironment(settings unitSettings) []string {
	var environment []string

	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if passed(name) {
			environment = append(environment, entry)
		}
	}

	for name, value := range settings.Environment {
		environment = append(environment, name+"="+value)
	}

	return environment
}

type launch struct {
	process *os.Process
	exited  chan bool
}

func startProgram(settings unitSettings, dir string) (launch, error) {
	logRoot, err := os.OpenRoot(filepath.Dir(settings.LogPath))
	if err != nil {
		return launch{}, fmt.Errorf("open the log folder: %w", err)
	}

	defer func() { _ = logRoot.Close() }()

	log, err := logRoot.OpenFile(
		filepath.Base(settings.LogPath), os.O_CREATE|os.O_APPEND|os.O_WRONLY, fileMode,
	)
	if err != nil {
		return launch{}, fmt.Errorf("open the log: %w", err)
	}

	defer func() { _ = log.Close() }()

	command := new(exec.Cmd)
	command.Path = settings.Program
	command.Args = []string{settings.Program}
	command.Env = programEnvironment(settings)
	command.Stdout = log
	command.Stderr = log

	err = command.Start()
	if err != nil {
		return launch{}, fmt.Errorf("start the program: %w", err)
	}

	err = writePid(dir, programFile, command.Process.Pid)
	if err != nil {
		return launch{}, err
	}

	exited := make(chan bool, 1)

	go func() { exited <- command.Wait() == nil }()

	return launch{process: command.Process, exited: exited}, nil
}

func supervise(dir string) int {
	data, err := readFile(dir, planFile)
	if err != nil {
		return 1
	}

	settings, err := parseUnit(data)
	if err != nil {
		return 1
	}

	stopped := make(chan os.Signal, 1)
	signal.Notify(stopped, syscall.SIGTERM)

	err = writePid(dir, supervisorFile, os.Getpid())
	if err != nil {
		return 1
	}

	defer removePids(dir)

	return superviseLoop(settings, dir, stopped)
}

func superviseLoop(settings unitSettings, dir string, stopped chan os.Signal) int {
	for {
		running, err := startProgram(settings, dir)
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)

			return 1
		}

		select {
		case <-stopped:
			slowExit()
			terminate(running, time.Duration(settings.StopWait)*time.Second)

			return 0
		case succeeded := <-running.exited:
			removeProgramFile(dir)

			if succeeded {
				_ = writeFile(dir, exitedFile, nil)

				return 0
			}

			select {
			case <-stopped:
				return 0
			case <-time.After(time.Duration(settings.RestartWait) * time.Second):
			}
		}
	}
}

func removePids(dir string) {
	removeProgramFile(dir)

	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}

	defer func() { _ = root.Close() }()

	_ = root.Remove(supervisorFile)
}

func removeProgramFile(dir string) {
	removeFile(dir, programFile)
}

func removeFile(dir, name string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}

	defer func() { _ = root.Close() }()

	_ = root.Remove(name)
}

func terminate(running launch, grace time.Duration) {
	_ = running.process.Signal(syscall.SIGTERM)

	select {
	case <-running.exited:
	case <-time.After(grace):
		_ = running.process.Kill()
		<-running.exited
	}
}

func slowExit() {
	delay, err := time.ParseDuration(os.Getenv(slowExitName))
	if err == nil {
		time.Sleep(delay)
	}
}

func recordStop(dir, unit string) {
	data, err := readFile(dir, planFile)
	if err != nil {
		return
	}

	settings, err := parseUnit(data)
	if err != nil {
		return
	}

	program, err := os.ReadFile(settings.Program)
	if err != nil {
		return
	}

	sum := sha256.Sum256(program)

	parent, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return
	}

	defer func() { _ = parent.Close() }()

	log, err := parent.OpenFile(unit+stopSuffix, os.O_CREATE|os.O_APPEND|os.O_WRONLY, fileMode)
	if err != nil {
		return
	}

	_, _ = fmt.Fprintln(log, hex.EncodeToString(sum[:]))
	_ = log.Close()
}
