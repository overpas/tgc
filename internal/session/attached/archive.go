package attached

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/overpas/tgc/internal/wire"
)

const (
	archiveMarkFile       = "archived.json"
	desktopRecordsPattern = "*/*/local_*.json"
	toolResultPart        = "tool_result"
)

type IdleSession struct {
	ID             string
	ConversationID string
	Folder         string
}

func (s IdleSession) safe() bool {
	for _, id := range []string{s.ID, s.ConversationID} {
		if strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
			return false
		}
	}

	return true
}

type archiveChange struct {
	archived bool
	at       time.Time
}

func (c archiveChange) datedBy(now time.Time) archiveChange {
	if c.at.After(now) {
		return archiveChange{archived: false, at: time.Time{}}
	}

	return c
}

type archiveMark struct {
	Archived bool      `json:"archived"`
	At       time.Time `json:"at"`
}

type desktopRecord struct {
	SessionID      string `json:"sessionId"`
	ConversationID string `json:"cliSessionId"`
	Archived       bool   `json:"isArchived"`
	ChangedMillis  int64  `json:"archiveSetAtMs"`
}

func (r desktopRecord) change() archiveChange {
	if r.ChangedMillis <= 0 {
		return archiveChange{archived: false, at: time.Time{}}
	}

	return archiveChange{archived: r.Archived, at: time.UnixMilli(r.ChangedMillis)}
}

type desktopEntry struct {
	modified time.Time
	record   desktopRecord
}

type turnsEntry struct {
	modified time.Time
	since    time.Time
	answered bool
}

type archiveCache struct {
	mutex   sync.Mutex
	desktop map[string]desktopEntry
	turns   map[string]turnsEntry
}

func newArchiveCache() *archiveCache {
	return &archiveCache{
		mutex: sync.Mutex{}, desktop: map[string]desktopEntry{}, turns: map[string]turnsEntry{},
	}
}

func (c *archiveCache) desktopRecords(home string) []desktopRecord {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	previous := c.desktop
	c.desktop = map[string]desktopEntry{}

	root, err := os.OpenRoot(filepath.Join(home, desktopSessionsDir))
	if err != nil {
		return nil
	}

	defer func() { _ = root.Close() }()

	names, err := fs.Glob(root.FS(), desktopRecordsPattern)
	if err != nil {
		return nil
	}

	records := make([]desktopRecord, 0, len(names))

	for _, name := range names {
		info, err := root.Stat(name)
		if err != nil {
			continue
		}

		entry, known := previous[name]
		if !known || !entry.modified.Equal(info.ModTime()) {
			entry = desktopEntry{modified: info.ModTime(), record: desktopRecord{
				SessionID: "", ConversationID: "", Archived: false, ChangedMillis: 0,
			}}

			data, err := root.ReadFile(name)
			if err != nil || json.Unmarshal(data, &entry.record) != nil {
				continue
			}
		}

		c.desktop[name] = entry
		records = append(records, entry.record)
	}

	return records
}

func (c *archiveCache) answered(folder, name string, since time.Time) bool {
	file := filepath.Join(folder, name)

	info, err := os.Stat(file)
	if err != nil || !info.ModTime().After(since) {
		return false
	}

	c.mutex.Lock()
	defer c.mutex.Unlock()

	entry, known := c.turns[file]
	if known && entry.modified.Equal(info.ModTime()) && entry.since.Equal(since) {
		return entry.answered
	}

	tail, ok := tailOf(folder, name)
	if !ok {
		return true
	}

	entry = turnsEntry{
		modified: info.ModTime(), since: since,
		answered: answeredTurn(tail, since, info.Size() > conversationTail),
	}
	c.turns[file] = entry

	return entry.answered
}

func answeredTurn(tail []byte, since time.Time, cut bool) bool {
	var dated, prompted bool

	for line := range bytes.Lines(tail) {
		found, err := wire.Parse(line)
		if err != nil {
			continue
		}

		written, err := time.Parse(time.RFC3339Nano, found.Key("timestamp").Text())
		if err != nil {
			continue
		}

		if cut && !dated && written.After(since) {
			return true
		}

		dated = true

		if found.Key("isSidechain").Bool() {
			continue
		}

		switch found.Key("type").Text() {
		case recordUser:
			prompted = prompted || written.After(since) && isPromptContent(found.Path("message", "content"))
		case recordAssistant:
			if prompted && found.Path("message", keyModel).Text() != syntheticModel {
				return true
			}
		}
	}

	return false
}

func isPromptContent(content wire.Node) bool {
	parts, listed := content.Raw().([]any)
	if !listed {
		return content.Text() != ""
	}

	for _, part := range parts {
		fields, _ := part.(map[string]any)
		if fields["type"] != toolResultPart {
			return true
		}
	}

	return false
}

func (d *Driver) runsAtDesk(ctx context.Context, session IdleSession) bool {
	_, runs := d.runningSessionID(ctx, func(found record) bool {
		return found.key() == session.ID ||
			session.ConversationID != "" && found.SessionID == session.ConversationID
	})

	return runs
}

func (d *Driver) usedSince(session IdleSession, since time.Time) bool {
	if session.ConversationID == "" {
		return false
	}

	folder, found := d.conversationFile(session.Folder, session.ConversationID)

	return found && d.archives.answered(folder, session.ConversationID+conversationExt, since)
}

func (d *Driver) Archived(ctx context.Context, sessions []IdleSession) map[string]time.Time {
	records := d.archives.desktopRecords(d.home)
	now := time.Now()
	found := map[string]time.Time{}

	for _, session := range sessions {
		if !session.safe() {
			continue
		}

		change := newestArchiveChange(
			d.markedChange(session).datedBy(now), desktopChange(records, session, now),
		)
		if change.archived && !change.at.IsZero() &&
			!d.runsAtDesk(ctx, session) && !d.usedSince(session, change.at) {
			found[session.ID] = change.at
		}
	}

	return found
}

func (d *Driver) markedChange(session IdleSession) archiveChange {
	none := archiveChange{archived: false, at: time.Time{}}
	if session.ConversationID == "" {
		return none
	}

	root, err := os.OpenRoot(filepath.Join(d.home, projectsDir))
	if err != nil {
		return none
	}

	defer func() { _ = root.Close() }()

	for _, folder := range conversationFolders(root.Name(), session.Folder) {
		data, err := root.ReadFile(path.Join(folder, session.ConversationID, archiveMarkFile))
		if err != nil {
			continue
		}

		var mark archiveMark

		err = json.Unmarshal(data, &mark)
		if err != nil {
			return none
		}

		return archiveChange{archived: mark.Archived, at: mark.At}
	}

	return none
}

func desktopChange(records []desktopRecord, session IdleSession, now time.Time) archiveChange {
	matches := []func(desktopRecord) bool{
		func(found desktopRecord) bool { return found.SessionID == session.ID },
		func(found desktopRecord) bool {
			return session.ConversationID != "" && found.ConversationID == session.ConversationID
		},
	}
	newest := archiveChange{archived: false, at: time.Time{}}

	for _, match := range matches {
		matched := false

		for _, record := range records {
			if !match(record) {
				continue
			}

			matched = true

			if change := record.change().datedBy(now); change.at.After(newest.at) {
				newest = change
			}
		}

		if matched {
			break
		}
	}

	return newest
}

func newestArchiveChange(marked, desktop archiveChange) archiveChange {
	switch {
	case desktop.at.IsZero():
		return marked
	case marked.at.IsZero(), marked.archived && desktop.archived:
		return desktop
	case marked.at.After(desktop.at):
		return marked
	}

	return desktop
}
