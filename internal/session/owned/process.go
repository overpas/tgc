package owned

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	processWait = 2 * time.Second
	argsField   = 2
)

func ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}

	err := syscall.Kill(pid, 0)

	return err == nil || errors.Is(err, syscall.EPERM)
}

type Process struct {
	Parent      int
	CommandLine string
}

func ProcessOf(ctx context.Context, pid int) (Process, bool) {
	var none Process

	waitCtx, cancel := context.WithTimeout(ctx, processWait)
	defer cancel()

	out, err := exec.CommandContext(waitCtx, "ps", "-ax", "-o", "pid=,ppid=,args=").Output()
	if err != nil {
		return none, false
	}

	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < argsField || fields[0] != strconv.Itoa(pid) {
			continue
		}

		parentPID, parseErr := strconv.Atoi(fields[1])
		if parseErr != nil {
			return none, false
		}

		return Process{Parent: parentPID, CommandLine: strings.Join(fields[argsField:], " ")}, true
	}

	return none, false
}

func ProcessStart(ctx context.Context, pid int) (string, bool) {
	waitCtx, cancel := context.WithTimeout(ctx, processWait)
	defer cancel()

	out, err := exec.CommandContext(waitCtx, "ps", "-ax", "-o", "pid=,lstart=").Output()
	if err != nil {
		return "", false
	}

	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && fields[0] == strconv.Itoa(pid) {
			return strings.Join(fields[1:], " "), true
		}
	}

	return "", false
}
