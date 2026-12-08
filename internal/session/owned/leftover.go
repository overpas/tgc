package owned

import (
	"context"
	"strings"
	"syscall"
)

func StopLeftover(ctx context.Context, pid int, sessionID string) {
	if !ProcessAlive(pid) {
		return
	}

	found, seen := ProcessOf(ctx, pid)
	if !seen || !strings.Contains(found.CommandLine, sessionID) {
		return
	}

	if syscall.Kill(-pid, syscall.SIGKILL) != nil {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}
