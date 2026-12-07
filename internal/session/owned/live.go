package owned

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

const (
	liveRecordsDir = ".claude/sessions"
)

type liveRecord struct {
	SessionID string `json:"sessionId"`
	PID       int    `json:"pid"`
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

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}

	err := syscall.Kill(pid, 0)

	return err == nil || errors.Is(err, syscall.EPERM)
}
