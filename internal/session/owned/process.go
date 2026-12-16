package owned

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	processWait = 2 * time.Second
	startField  = 2
	argsField   = 7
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
	Started     time.Time
	CommandLine string
}

func ProcessOf(ctx context.Context, pid int) (Process, bool) {
	var none Process

	waitCtx, cancel := context.WithTimeout(ctx, processWait)
	defer cancel()

	command := exec.CommandContext(waitCtx, "ps", allProcesses, "-o", "pid=,ppid=,lstart=,args=")

	command.Env = append(os.Environ(), "TZ=UTC", "LC_ALL=C")

	out, err := command.Output()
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

		started, _ := time.Parse(time.ANSIC, strings.Join(fields[startField:argsField], " "))

		return Process{
			Parent:      parentPID,
			Started:     started,
			CommandLine: strings.Join(fields[argsField:], " "),
		}, true
	}

	return none, false
}
