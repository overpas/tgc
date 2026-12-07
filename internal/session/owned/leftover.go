package owned

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}

	err := syscall.Kill(pid, 0)

	return err == nil || errors.Is(err, syscall.EPERM)
}

func commandLineOf(ctx context.Context, pid int) string {
	out, err := exec.CommandContext(ctx, "ps", "-ax", "-o", "pid=,args=").Output()
	if err != nil {
		return ""
	}

	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == strconv.Itoa(pid) {
			return line
		}
	}

	return ""
}

func StopLeftover(ctx context.Context, pid int, sessionID string) {
	if !processAlive(pid) || !strings.Contains(commandLineOf(ctx, pid), sessionID) {
		return
	}

	if syscall.Kill(-pid, syscall.SIGKILL) != nil {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}
