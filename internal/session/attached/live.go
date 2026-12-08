package attached

import (
	"context"
	"os"
	"path/filepath"
	"strings"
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

	for _, pid := range owned.LiveRecordPIDs(d.home) {
		event, ok := d.listed(ctx, pid)
		if ok {
			found = append(found, event)
		}
	}

	return found
}

func (d *Driver) listed(ctx context.Context, pid int) (Event, bool) {
	live, ok := d.read(pid)
	if !ok || live.Kind != interactiveKind || live.SessionID == "" || live.Cwd == "" ||
		!d.running(ctx, live, pid) {
		return dropped()
	}

	folder := projectOf(live.Cwd)
	if owned.IsTemporary(folder) || !d.hasConversation(live) {
		return dropped()
	}

	desk, decided := d.isDesk(ctx, live, pid)
	if !decided || !desk {
		return dropped()
	}

	return Event{
		Kind: EventFound, Key: live.key(), SessionID: live.SessionID, Folder: folder,
		Name: live.title(), ProcessID: pid, Text: "", Step: Step{Tool: "", Detail: ""},
		Busy: live.Status == busyStatus, PlaceholderName: live.placeholderName(),
	}, true
}

func (d *Driver) running(ctx context.Context, live record, pid int) bool {
	if !owned.ProcessAlive(pid) {
		return false
	}

	if live.ProcStart == "" {
		return true
	}

	process, seen := d.lookup(ctx, pid)

	recorded := strings.Join(strings.Fields(live.ProcStart), " ")

	return !seen || process.Started == "" || process.Started == recorded
}

func (d *Driver) hasConversation(live record) bool {
	root := filepath.Join(d.home, projectsDir)
	folder := conversationFolder(live.Cwd)
	folders := []string{folder}

	if len(folder) > maxFolderLength {
		prefix := folder[:maxFolderLength] + string(folderSeparator)
		folders = nil

		entries, err := os.ReadDir(root)
		if err != nil {
			return false
		}

		for _, entry := range entries {
			if entry.IsDir() && strings.HasPrefix(entry.Name(), prefix) {
				folders = append(folders, entry.Name())
			}
		}
	}

	for _, name := range folders {
		info, err := os.Stat(filepath.Join(root, name, live.SessionID+conversationExt))
		if err == nil && info.Mode().IsRegular() {
			return true
		}
	}

	return false
}

func conversationFolder(cwd string) string {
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
