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

	"github.com/overpas/tgc/internal/systemprogram"
)

const (
	terminalGrace   = 2 * time.Second
	errNoSystemdRun = openError("systemd-run was not found")
)

func Open(ctx context.Context, target Target, folder string, command []string) error {
	limited, cancel := context.WithTimeout(ctx, commandLimit)
	defer cancel()

	runner, found := systemprogram.Find("systemd-run")
	if !found {
		return errNoSystemdRun
	}

	lifetime := context.WithoutCancel(ctx)
	if target == DesktopApp {
		lifetime = limited
	}

	run := newCommand(lifetime, runner)

	var err error

	run.Env, err = withDisplay(run.Env, shownEnvironment(limited))
	if err != nil {
		return err
	}

	if target == DesktopApp {
		run.Args = append(run.Args, scopedArgs(desktopProgram(command))...)
		run.Dir = folder

		return runToEnd(limited, run)
	}

	return openScript(folder, command, func(script string) error {
		program, programErr := terminalProgram(script, systemprogram.IsFile)
		if programErr != nil {
			return programErr
		}

		run.Args = append(run.Args, scopedArgs(program)...)

		return startWindow(run)
	})
}

func shownEnvironment(ctx context.Context) string {
	systemctl, found := systemprogram.Find("systemctl")
	if !found {
		return ""
	}

	run := newCommand(ctx, systemctl)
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
