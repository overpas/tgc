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
		!d.Alive(pid, live.key()) {
		return dropped()
	}

	folder := projectOf(live.Cwd)
	if owned.IsTemporary(folder) || !d.hasConversation(live) {
		return dropped()
	}

	_, link, attachedOK := d.attachmentOf(ctx, pid)
	if !attachedOK || !link.desk {
		return dropped()
	}

	derived := ""
	if live.title() == "" {
		derived = strings.TrimSpace(live.Name)
	}

	return Event{
		Kind: EventFound, Key: live.key(), SessionID: live.SessionID, Folder: folder,
		Name: live.title(), ProcessID: pid, Text: "", Step: Step{Tool: "", Detail: ""},
		Busy: live.Status == busyStatus, Derived: derived,
	}, true
}

func (d *Driver) hasConversation(live record) bool {
	path := filepath.Join(
		d.home, projectsDir, conversationFolder(live.Cwd), live.SessionID+conversationExt,
	)
	info, err := os.Stat(path)

	return err == nil && info.Mode().IsRegular()
}

func conversationFolder(cwd string) string {
	return strings.Map(func(char rune) rune {
		if char < unicode.MaxASCII && (unicode.IsLetter(char) || unicode.IsDigit(char)) {
			return char
		}

		return folderSeparator
	}, cwd)
}
