package fakeservice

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
	SupervisorVerb = "supervise"
	SupervisorFile = "supervisor.pid"
	ProgramFile    = "program.pid"
	StateMode      = 0o700
	FileMode       = 0o600
	startPolls     = 100
	pollWait       = 50 * time.Millisecond
	failedExit     = 1
)

var errStalled = errors.New("the supervisor did not start")

type Settings struct {
	Program     string
	Environment map[string]string
	LogPath     string
	RestartWait time.Duration
	StopWait    time.Duration
}

type Policy struct {
	SlowExitName string
	OnCleanExit  func(dir string, stopped <-chan os.Signal)
	Finish       func(dir string)
}

type launch struct {
	process *os.Process
	exited  chan bool
}

func ReadFile(dir, name string) ([]byte, error) {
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

func WriteFile(dir, name string, data []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open the state folder: %w", err)
	}

	defer func() { _ = root.Close() }()

	err = root.WriteFile(name, data, FileMode)
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}

	return nil
}

func RemoveFile(dir, name string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}

	defer func() { _ = root.Close() }()

	_ = root.Remove(name)
}

func ReadPid(dir, name string) int {
	data, err := ReadFile(dir, name)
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
	return WriteFile(dir, name, []byte(strconv.Itoa(pid)))
}

func Alive(pid int) bool {
	return pid > 0 && syscall.Kill(pid, 0) == nil
}

func Loaded(dir string) bool {
	return Alive(ReadPid(dir, SupervisorFile))
}

func Spawn(dir string, ready func() bool) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find the fake: %w", err)
	}

	command := new(exec.Cmd)
	command.Path = self
	command.Args = []string{self, SupervisorVerb, dir}
	command.SysProcAttr = new(syscall.SysProcAttr)
	command.SysProcAttr.Setsid = true

	err = command.Start()
	if err != nil {
		return fmt.Errorf("start the supervisor: %w", err)
	}

	_ = command.Process.Release()

	for range startPolls {
		if ready() {
			return nil
		}

		time.Sleep(pollWait)
	}

	return errStalled
}

func RecordStop(dir, name, program string) {
	data, err := ReadFile(filepath.Dir(program), filepath.Base(program))
	if err != nil {
		return
	}

	sum := sha256.Sum256(data)

	parent, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return
	}

	defer func() { _ = parent.Close() }()

	log, err := parent.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, FileMode)
	if err != nil {
		return
	}

	_, _ = fmt.Fprintln(log, hex.EncodeToString(sum[:]))
	_ = log.Close()
}

func Supervise(dir string, settings Settings, policy Policy) int {
	stopped := make(chan os.Signal, 1)
	signal.Notify(stopped, syscall.SIGTERM)

	err := writePid(dir, SupervisorFile, os.Getpid())
	if err != nil {
		return failedExit
	}

	defer policy.Finish(dir)

	for {
		running, startErr := startProgram(settings, dir)
		if startErr != nil {
			_, _ = fmt.Fprintln(os.Stderr, startErr)

			return failedExit
		}

		select {
		case <-stopped:
			slowExit(policy.SlowExitName)
			terminate(running, settings.StopWait)

			return 0
		case succeeded := <-running.exited:
			RemoveFile(dir, ProgramFile)

			if succeeded {
				policy.OnCleanExit(dir, stopped)

				return 0
			}

			select {
			case <-stopped:
				return 0
			case <-time.After(settings.RestartWait):
			}
		}
	}
}

func passed(name string) bool {
	return name == "HOME" || strings.HasPrefix(name, "TGC_STANDIN_") ||
		strings.HasPrefix(name, "FAKECLAUDE_")
}

func programEnvironment(settings Settings) []string {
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

func startProgram(settings Settings, dir string) (launch, error) {
	logRoot, err := os.OpenRoot(filepath.Dir(settings.LogPath))
	if err != nil {
		return launch{}, fmt.Errorf("open the log folder: %w", err)
	}

	defer func() { _ = logRoot.Close() }()

	log, err := logRoot.OpenFile(
		filepath.Base(settings.LogPath), os.O_CREATE|os.O_APPEND|os.O_WRONLY, FileMode,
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

	err = writePid(dir, ProgramFile, command.Process.Pid)
	if err != nil {
		return launch{}, err
	}

	exited := make(chan bool, 1)

	go func() { exited <- command.Wait() == nil }()

	return launch{process: command.Process, exited: exited}, nil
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

func slowExit(name string) {
	delay, err := time.ParseDuration(os.Getenv(name))
	if err == nil {
		time.Sleep(delay)
	}
}
