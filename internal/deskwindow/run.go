//go:build !standin

package deskwindow

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const (
	commandLimit = 20 * time.Second
	outputDelay  = time.Second
	errTooSlow   = openError("it took too long")
)

func runToEnd(ctx context.Context, command *exec.Cmd) error {
	command.SysProcAttr = new(syscall.SysProcAttr)
	command.SysProcAttr.Setpgid = true
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	command.WaitDelay = outputDelay

	if command.Env == nil {
		command.Env = childEnvironment(os.Environ())
	}

	output, err := command.CombinedOutput()

	switch {
	case err == nil, errors.Is(err, exec.ErrWaitDelay):
		return nil
	case ctx.Err() != nil:
		return errTooSlow
	}

	return failureOf(output, err)
}
