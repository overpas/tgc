package owned

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	processWait = 2 * time.Second
	psFields    = 3
)

func ProcessOf(ctx context.Context, pid int) (int, string, bool) {
	waitCtx, cancel := context.WithTimeout(ctx, processWait)
	defer cancel()

	out, err := exec.CommandContext(waitCtx, "ps", "-ax", "-o", "pid=,ppid=,args=").Output()
	if err != nil {
		return 0, "", false
	}

	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < psFields-1 || fields[0] != strconv.Itoa(pid) {
			continue
		}

		parent, parseErr := strconv.Atoi(fields[1])
		if parseErr != nil {
			return 0, "", false
		}

		return parent, strings.Join(fields[psFields-1:], " "), true
	}

	return 0, "", false
}

func StopLeftover(ctx context.Context, pid int, sessionID string) {
	if !ProcessAlive(pid) {
		return
	}

	_, args, found := ProcessOf(ctx, pid)
	if !found || !strings.Contains(args, sessionID) {
		return
	}

	if syscall.Kill(-pid, syscall.SIGKILL) != nil {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}
