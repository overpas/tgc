package attached

import (
	"context"
	"path/filepath"
	"strings"
	"sync"

	"github.com/overpas/tgc/internal/session/owned"
)

const maxParentHop = 1

type processLookup func(ctx context.Context, pid int) (owned.Process, bool)

type attachment struct {
	pid       int
	sessionID string
	desk      bool
}

func (d *Driver) attachmentOf(ctx context.Context, hookPID int) (record, attachment, bool) {
	d.mutex.Lock()
	cached, known := d.attachments[hookPID]
	d.mutex.Unlock()

	if known {
		found, ok := d.read(cached.pid)
		if ok && found.SessionID == cached.sessionID {
			return found, cached, true
		}
	}

	var none attachment

	found, pid, ok := d.findRecord(ctx, hookPID)
	if !ok {
		return found, none, false
	}

	desk, decided := isDesk(found, d.reading(ctx, pid))
	if !decided {
		return found, none, false
	}

	current := attachment{pid: pid, sessionID: found.SessionID, desk: desk}

	d.mutex.Lock()
	if len(d.attachments) >= maxAttachments {
		clear(d.attachments)
	}

	d.attachments[hookPID] = current
	d.mutex.Unlock()

	return found, current, true
}

func (d *Driver) read(pid int) (record, bool) {
	found, ok := owned.ReadLiveRecord(d.home, pid)

	return record{LiveRecord: found}, ok
}

func (d *Driver) findRecord(ctx context.Context, pid int) (record, int, bool) {
	var none record

	for hop := 0; hop <= maxParentHop && pid > 0; hop++ {
		found, ok := d.read(pid)
		if ok {
			return found, pid, true
		}

		running, seen := d.lookup(ctx, pid)
		if !seen {
			break
		}

		pid = running.Parent
	}

	return none, 0, false
}

type processRead func() (owned.Process, bool)

func (d *Driver) reading(ctx context.Context, pid int) processRead {
	var (
		once    sync.Once
		process owned.Process
		seen    bool
	)

	return func() (owned.Process, bool) {
		once.Do(func() { process, seen = d.lookup(ctx, pid) })

		return process, seen
	}
}

func isDesk(found record, read processRead) (bool, bool) {
	if found.HostSessionID != "" {
		return true, true
	}

	running, seen := read()
	if !seen {
		return false, false
	}

	return !hasOneShotFlag(running.CommandLine), true
}

func hasOneShotFlag(args string) bool {
	oneShotFlags := []string{"-p", "--print", "--input-format", "--output-format"}
	fields := strings.Fields(args)
	start := 0
	previousIsWord := false

	for index, field := range fields {
		if isProgram(field) {
			start = index + 1
			previousIsWord = true

			break
		}
	}

	for _, field := range fields[start:] {
		if field == "--" {
			return false
		}

		if !strings.HasPrefix(field, "-") {
			if previousIsWord {
				return false
			}

			previousIsWord = true

			continue
		}

		previousIsWord = false

		for _, flag := range oneShotFlags {
			if field == flag || strings.HasPrefix(field, flag+"=") {
				return true
			}
		}
	}

	return false
}

func isProgram(field string) bool {
	base := filepath.Base(field)

	return strings.HasPrefix(base, "claude") || strings.HasSuffix(base, ".js") ||
		strings.HasSuffix(base, ".mjs") || strings.HasSuffix(base, ".cjs")
}
