package owned

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	Cwd           string `json:"cwd"`
	Kind          string `json:"kind"`
	Status        string `json:"status"`
	ProcStart     string `json:"procStart"`
}

func ReadLiveRecord(home string, pid int) (LiveRecord, bool) {
	return readLiveRecordFile(home, strconv.Itoa(pid)+".json")
}

func readLiveRecordFile(home, name string) (LiveRecord, bool) {
	var found LiveRecord

	root, err := os.OpenRoot(filepath.Join(home, liveRecordsDir))
	if err != nil {
		return found, false
	}

	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(name)
	if err != nil {
		return found, false
	}

	err = json.Unmarshal(data, &found)

	return found, err == nil
}

func liveRecordFiles(home string) []string {
	root, err := os.OpenRoot(filepath.Join(home, liveRecordsDir))
	if err != nil {
		return nil
	}

	defer func() { _ = root.Close() }()

	names, err := fs.Glob(root.FS(), "*.json")
	if err != nil {
		return nil
	}

	return names
}

func LiveRecordPIDs(home string) []int {
	names := liveRecordFiles(home)
	pids := make([]int, 0, len(names))

	for _, name := range names {
		pid, parseErr := strconv.Atoi(strings.TrimSuffix(name, ".json"))
		if parseErr == nil && pid > 0 {
			pids = append(pids, pid)
		}
	}

	return pids
}

func HasConversation(home, sessionID string) bool {
	files, err := filepath.Glob(
		filepath.Join(home, ".claude", "projects", "*", sessionID+".jsonl"),
	)

	return err == nil && len(files) > 0
}

func OpenElsewhere(home, sessionID string) bool {
	for _, name := range liveRecordFiles(home) {
		record, ok := readLiveRecordFile(home, name)
		if ok && record.SessionID == sessionID && ProcessAlive(record.PID) {
			return true
		}
	}

	return false
}
