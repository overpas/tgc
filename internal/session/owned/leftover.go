package owned

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	liveRecordsDir = ".claude/sessions"
)

type liveRecord struct {
	SessionID string `json:"sessionId"`
	PID       int    `json:"pid"`
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}

	err := syscall.Kill(pid, 0)

	return err == nil || errors.Is(err, syscall.EPERM)
}

func OpenElsewhere(home, sessionID string) bool {
	root, err := os.OpenRoot(filepath.Join(home, liveRecordsDir))
	if err != nil {
		return false
	}

	defer func() { _ = root.Close() }()

	names, err := fs.Glob(root.FS(), "*.json")
	if err != nil {
		return false
	}

	for _, name := range names {
		data, readErr := root.ReadFile(name)
		if readErr != nil {
			continue
		}

		var record liveRecord

		if json.Unmarshal(data, &record) != nil {
			continue
		}

		if record.SessionID == sessionID && processAlive(record.PID) {
			return true
		}
	}

	return false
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
