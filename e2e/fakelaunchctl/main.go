package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	notLoadedExit  = 113
	bootoutExit    = 3
	refusedExit    = 1
	refuseName     = "FAKELAUNCHCTL_REFUSE"
	bootstrapExit  = 5
	stateMode      = 0o700
	fileMode       = 0o600
	startPolls     = 100
	pollWait       = 50 * time.Millisecond
	slowExitName   = "FAKELAUNCHCTL_SLOW_EXIT"
	minArgs        = 2
	bootstrapArgs  = 3
	supervisorVerb = "supervise"
	supervisorFile = "supervisor.pid"
	programFile    = "program.pid"
	planFile       = "agent.plist"
	plutilPath     = "/usr/bin/plutil"
	bootoutSuffix  = ".bootout"
)

var (
	errLoaded    = errors.New("the service is loaded")
	errStalled   = errors.New("the supervisor did not start")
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
	case supervisorVerb:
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

func readPid(dir, name string) int {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0
	}

	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(name)
	if err != nil {
		return 0
	}

	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0
	}

	return pid
}

func writePid(dir, name string, pid int) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open the state folder: %w", err)
	}

	defer func() { _ = root.Close() }()

	err = root.WriteFile(name, []byte(strconv.Itoa(pid)), fileMode)
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}

	return nil
}

func alive(pid int) bool {
	return pid > 0 && syscall.Kill(pid, 0) == nil
}

func loaded(dir string) bool {
	return alive(readPid(dir, supervisorFile))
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

	if loaded(dir) {
		return "", errLoaded
	}

	err = errors.Join(os.RemoveAll(dir), os.MkdirAll(dir, stateMode))
	if err != nil {
		return "", fmt.Errorf("make the state folder: %w", err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("open the state folder: %w", err)
	}

	defer func() { _ = root.Close() }()

	err = root.WriteFile(planFile, data, fileMode)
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
		if loaded(dir) {
			return 0
		}

		time.Sleep(pollWait)
	}

	return refuse(errStalled)
}

func bootout(target string) int {
	dir, err := stateDir(labelOf(target))
	if err != nil || !loaded(dir) {
		_, _ = fmt.Fprintln(os.Stderr, "Boot-out failed: 3: No such process")

		return bootoutExit
	}

	recordBootout(dir, labelOf(target))

	pid := readPid(dir, supervisorFile)

	err = syscall.Kill(pid, syscall.SIGTERM)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "Boot-out failed:", err)

		return bootoutExit
	}

	return 0
}

func recordBootout(dir, label string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}

	plan, err := root.ReadFile(planFile)
	_ = root.Close()

	if err != nil {
		return
	}

	agent, err := parseService(plan)
	if err != nil {
		return
	}

	program, err := os.ReadFile(agent.Program)
	if err != nil {
		return
	}

	sum := sha256.Sum256(program)

	parent, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return
	}

	defer func() { _ = parent.Close() }()

	log, err := parent.OpenFile(label+bootoutSuffix, os.O_CREATE|os.O_APPEND|os.O_WRONLY, fileMode)
	if err != nil {
		return
	}

	_, _ = fmt.Fprintln(log, hex.EncodeToString(sum[:]))
	_ = log.Close()
}

func printService(target string) int {
	dir, err := stateDir(labelOf(target))
	if err != nil || !loaded(dir) {
		_, _ = fmt.Fprintf(os.Stderr, "Could not find service %q in domain\n", labelOf(target))

		return notLoadedExit
	}

	pid := readPid(dir, programFile)
	if alive(pid) {
		_, _ = fmt.Fprintf(os.Stdout, "%s = {\n\tstate = running\n\tpid = %d\n}\n", target, pid)
	} else {
		_, _ = fmt.Fprintf(os.Stdout, "%s = {\n\tstate = not running\n}\n", target)
	}

	return 0
}

func passed(name string) bool {
	return name == "HOME" || strings.HasPrefix(name, "TGC_STANDIN_") ||
		strings.HasPrefix(name, "FAKECLAUDE_")
}

func programEnvironment(agent service) []string {
	var environment []string

	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if passed(name) {
			environment = append(environment, entry)
		}
	}

	for name, value := range agent.Environment {
		environment = append(environment, name+"="+value)
	}

	return environment
}

type launch struct {
	process *os.Process
	exited  chan bool
}

func startProgram(agent service, dir string) (launch, error) {
	logRoot, err := os.OpenRoot(filepath.Dir(agent.LogPath))
	if err != nil {
		return launch{}, fmt.Errorf("open the log folder: %w", err)
	}

	defer func() { _ = logRoot.Close() }()

	log, err := logRoot.OpenFile(
		filepath.Base(agent.LogPath), os.O_CREATE|os.O_APPEND|os.O_WRONLY, fileMode,
	)
	if err != nil {
		return launch{}, fmt.Errorf("open the log: %w", err)
	}

	defer func() { _ = log.Close() }()

	command := new(exec.Cmd)
	command.Path = agent.Program
	command.Args = []string{agent.Program}
	command.Env = programEnvironment(agent)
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
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 1
	}

	data, err := root.ReadFile(planFile)
	_ = root.Close()

	if err != nil {
		return 1
	}

	agent, err := parseService(data)
	if err != nil {
		return 1
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM)

	err = writePid(dir, supervisorFile, os.Getpid())
	if err != nil {
		return 1
	}

	defer removeState(dir)

	return superviseLoop(agent, dir, stop)
}

func superviseLoop(agent service, dir string, stop chan os.Signal) int {
	for {
		running, err := startProgram(agent, dir)
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)

			return 1
		}

		select {
		case <-stop:
			slowExit()
			terminate(running, time.Duration(agent.ExitTimeout)*time.Second)

			return 0
		case succeeded := <-running.exited:
			removeProgramFile(dir)

			if succeeded {
				<-stop

				return 0
			}

			select {
			case <-stop:
				return 0
			case <-time.After(time.Duration(agent.Throttle) * time.Second):
			}
		}
	}
}

func removeState(dir string) {
	parent, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return
	}

	defer func() { _ = parent.Close() }()

	_ = parent.RemoveAll(filepath.Base(dir))
}

func removeProgramFile(dir string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}

	defer func() { _ = root.Close() }()

	_ = root.Remove(programFile)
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

func slowExit() {
	delay, err := time.ParseDuration(os.Getenv(slowExitName))
	if err == nil {
		time.Sleep(delay)
	}
}
