package owned

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

const (
	liveRecordsDir = ".claude/sessions"
)

type LiveRecord struct {
	SessionID     string `json:"sessionId"`
	PID           int    `json:"pid"`
	Name          string `json:"name"`
	NameSource    string `json:"nameSource"`
	HostSessionID string `json:"hostSessionId"`
}

func ReadLiveRecord(home string, pid int) (LiveRecord, bool) {
	var found LiveRecord

	root, err := os.OpenRoot(filepath.Join(home, liveRecordsDir))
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

		var record LiveRecord

		if json.Unmarshal(data, &record) != nil {
			continue
		}

		if record.SessionID == sessionID && ProcessAlive(record.PID) {
			return true
		}
	}

	return false
}

func ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}

	err := syscall.Kill(pid, 0)

	return err == nil || errors.Is(err, syscall.EPERM)
}
