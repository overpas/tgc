package attached

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	recordsDir   = ".claude/sessions"
	derivedName  = "derived"
	commandWait  = 2 * time.Second
	maxParentHop = 1
	psFields     = 3
)

type record struct {
	PID           int    `json:"pid"`
	SessionID     string `json:"sessionId"`
	Name          string `json:"name"`
	NameSource    string `json:"nameSource"`
	HostSessionID string `json:"hostSessionId"`
}

func (r record) title() string {
	if r.NameSource == derivedName {
		return ""
	}

	return strings.TrimSpace(r.Name)
}

func readRecord(home string, pid int) (record, bool) {
	var found record

	root, err := os.OpenRoot(filepath.Join(home, recordsDir))
	if err != nil {
		return found, false
	}

	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(strconv.Itoa(pid) + ".json")
	if err != nil {
		return found, false
	}

	err = json.Unmarshal(data, &found)

	return found, err == nil
}

func (d *Driver) findRecord(ctx context.Context, pid int) (record, int, bool) {
	var none record

	for hop := 0; hop <= maxParentHop && pid > 0; hop++ {
		found, ok := readRecord(d.home, pid)
		if ok {
			return found, pid, true
		}

		pid = d.parentOf(ctx, pid)
	}

	return none, 0, false
}

func (d *Driver) isDesk(ctx context.Context, found record, pid int) bool {
	if found.HostSessionID != "" {
		return true
	}

	return !hasOneShotFlag(d.commandLine(ctx, pid))
}

func hasOneShotFlag(commandLine string) bool {
	for field := range strings.FieldsSeq(commandLine) {
		for _, flag := range []string{"-p", "--print", "--input-format", "--output-format"} {
			if field == flag || strings.HasPrefix(field, flag+"=") {
				return true
			}
		}
	}

	return false
}

func processOf(ctx context.Context, pid int) (int, string) {
	waitCtx, cancel := context.WithTimeout(ctx, commandWait)
	defer cancel()

	out, err := exec.CommandContext(waitCtx, "ps", "-ax", "-o", "pid=,ppid=,args=").Output()
	if err != nil {
		return 0, ""
	}

	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < psFields-1 || fields[0] != strconv.Itoa(pid) {
			continue
		}

		parent, parseErr := strconv.Atoi(fields[1])
		if parseErr != nil {
			return 0, ""
		}

		return parent, strings.Join(fields[psFields-1:], " ")
	}

	return 0, ""
}

func systemCommandLine(ctx context.Context, pid int) string {
	_, args := processOf(ctx, pid)

	return args
}

func systemParent(ctx context.Context, pid int) int {
	parent, _ := processOf(ctx, pid)

	return parent
}
