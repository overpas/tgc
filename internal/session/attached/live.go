package attached

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/overpas/tgc/internal/session/owned"
)

const (
	interactiveKind = "interactive"
	busyStatus      = "busy"
	projectsDir     = ".claude/projects"
	conversationExt = ".jsonl"
	folderSeparator = '-'
	maxFolderLength = 200
	maxBasicPlane   = 0xFFFF
)

func (d *Driver) Sessions(ctx context.Context) []Event {
	var found []Event

	pids := owned.LiveRecordPIDs(d.home)
	live := d.liveKeys(pids)
	d.keepLabels(live)
	d.keepLanes(live)

	for _, pid := range pids {
		event, ok := d.listed(ctx, pid)
		if ok {
			found = append(found, event)
		}
	}

	return found
}

func (d *Driver) liveKeys(pids []int) map[string]string {
	sessionIDs := map[string]string{}

	for _, pid := range pids {
		if found, ok := d.read(pid); ok && owned.ProcessAlive(pid) {
			sessionIDs[found.key()] = found.SessionID
		}
	}

	return sessionIDs
}

func (d *Driver) listed(ctx context.Context, pid int) (Event, bool) {
	live, ok := d.read(pid)
	if !ok || live.Kind != interactiveKind || live.SessionID == "" || live.Cwd == "" {
		return dropped()
	}

	read := d.reading(ctx, pid)

	if !running(live, pid, read) {
		return dropped()
	}

	folder := projectOf(live.Cwd)
	if owned.IsTemporary(folder) || !d.hasConversation(live) {
		return dropped()
	}

	desk, decided := isDesk(live, read)
	if !decided || !desk {
		return dropped()
	}

	d.seedLabels(live.key(), live.Cwd, live.SessionID)

	return Event{
		Kind: EventListed, Key: live.key(), SessionID: live.SessionID, Folder: folder,
		WorkFolder: live.Cwd, Name: live.title(), ProcessID: pid, Text: "",
		Step: Step{Tool: "", Detail: ""},
		Busy: live.Status == busyStatus, PlaceholderName: live.placeholderName(),
		RequestID: "", InputKey: "",
		Notice: Notice{Line: "", Detail: ""}, Questions: nil, Dialog: nil,
		SettingLabels: d.labelsOf(live.key()),
	}, true
}

func (d *Driver) runningProcess(
	ctx context.Context, match func(record) bool,
) (int, string, bool) {
	for _, pid := range owned.LiveRecordPIDs(d.home) {
		found, ok := d.read(pid)
		if ok && found.SessionID != "" && match(found) && running(found, pid, d.reading(ctx, pid)) {
			return pid, found.SessionID, true
		}
	}

	return 0, "", false
}

func (d *Driver) liveProcess(ctx context.Context, key string) (int, string, bool) {
	return d.runningProcess(ctx, func(found record) bool { return found.key() == key })
}

func (d *Driver) sessionRunning(ctx context.Context, sessionID string) bool {
	_, _, ok := d.runningProcess(ctx, func(found record) bool { return found.SessionID == sessionID })

	return ok
}

func running(live record, pid int, read processRead) bool {
	if !owned.ProcessAlive(pid) {
		return false
	}

	if live.ProcStart == "" {
		return true
	}

	process, seen := read()

	recorded, err := time.Parse(time.ANSIC, strings.Join(strings.Fields(live.ProcStart), " "))

	return !seen || err != nil || process.Started.IsZero() || process.Started.Equal(recorded)
}

func (d *Driver) hasConversation(live record) bool {
	return d.conversationIn(live.Cwd, live.SessionID)
}

func (d *Driver) checkedFolder(cwd, sessionID string) string {
	if d.conversationIn(cwd, sessionID) {
		return cwd
	}

	return ""
}

func (d *Driver) conversationIn(cwd, sessionID string) bool {
	_, found := d.conversationFile(cwd, sessionID)

	return found
}

func (d *Driver) conversationFile(cwd, sessionID string) (string, bool) {
	root := filepath.Join(d.home, projectsDir)

	for _, name := range conversationFolders(root, cwd) {
		folder := filepath.Join(root, name)

		info, err := os.Stat(filepath.Join(folder, sessionID+conversationExt))
		if err == nil && info.Mode().IsRegular() {
			return folder, true
		}
	}

	return "", false
}

func conversationFolders(root, cwd string) []string {
	folder := folderName(cwd)
	if len(folder) <= maxFolderLength {
		return []string{folder}
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}

	prefix := folder[:maxFolderLength] + string(folderSeparator)

	var folders []string

	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), prefix) {
			folders = append(folders, entry.Name())
		}
	}

	return folders
}

func folderName(cwd string) string {
	var name strings.Builder

	for _, char := range cwd {
		switch {
		case char < unicode.MaxASCII && (unicode.IsLetter(char) || unicode.IsDigit(char)):
			name.WriteRune(char)
		case char > maxBasicPlane:
			name.WriteRune(folderSeparator)
			name.WriteRune(folderSeparator)
		default:
			name.WriteRune(folderSeparator)
		}
	}

	return name.String()
}
