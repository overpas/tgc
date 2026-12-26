//go:build !standin

package deskwindow

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const (
	terminalGrace   = 2 * time.Second
	errNoSystemdRun = openError("systemd-run was not found")
)

func Open(ctx context.Context, target Target, folder string, command []string) error {
	limited, cancel := context.WithTimeout(ctx, commandLimit)
	defer cancel()

	runner, found := firstFile("/usr/bin/systemd-run", "/bin/systemd-run")
	if !found {
		return errNoSystemdRun
	}

	environment, err := withDisplay(childEnvironment(os.Environ()), shownEnvironment(limited))
	if err != nil {
		return err
	}

	if target == DesktopApp {
		run := exec.CommandContext(limited, "/usr/bin/systemd-run")
		run.Path = runner
		run.Args = append(run.Args, scopedArgs(desktopProgram(command))...)
		run.Dir = folder
		run.Env = environment

		return runToEnd(limited, run)
	}

	return openScript(folder, command, func(script string) error {
		program, programErr := terminalProgram(script, isFile)
		if programErr != nil {
			return programErr
		}

		run := exec.CommandContext(context.WithoutCancel(ctx), "/usr/bin/systemd-run")
		run.Path = runner
		run.Args = append(run.Args, scopedArgs(program)...)
		run.Env = environment

		return startWindow(run)
	})
}

func isFile(path string) bool {
	info, err := os.Stat(path)

	return err == nil && !info.IsDir()
}

func firstFile(paths ...string) (string, bool) {
	for _, path := range paths {
		if isFile(path) {
			return path, true
		}
	}

	return "", false
}

func shownEnvironment(ctx context.Context) string {
	systemctl, found := firstFile("/usr/bin/systemctl", "/bin/systemctl")
	if !found {
		return ""
	}

	run := exec.CommandContext(ctx, "/usr/bin/systemctl")
	run.Path = systemctl
	run.Args = append(run.Args, "--user", "show-environment")

	shown, err := run.Output()
	if err != nil {
		return ""
	}

	return string(shown)
}

func startWindow(run *exec.Cmd) error {
	output, err := os.CreateTemp("", "tgc-desk-output-*")
	if err != nil {
		return fmt.Errorf("make the output file of the window: %w", err)
	}

	defer func() { _ = output.Close() }()

	_ = os.Remove(output.Name())

	run.Stdout = output
	run.Stderr = output
	run.SysProcAttr = new(syscall.SysProcAttr)
	run.SysProcAttr.Setpgid = true

	err = run.Start()
	if err != nil {
		return fmt.Errorf("start the terminal: %w", err)
	}

	ended := make(chan error, 1)

	go func() { ended <- run.Wait() }()

	select {
	case err = <-ended:
		if err == nil {
			return nil
		}

		_, _ = output.Seek(0, io.SeekStart)
		written, _ := io.ReadAll(output)

		return failureOf(written, err)
	case <-time.After(terminalGrace):
		return nil
	}
}
