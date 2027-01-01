package attached

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	archiveMarkFile       = "archived.json"
	desktopRecordsPattern = "*/*/local_*.json"
)

type StoppedSession struct {
	Key            string
	ConversationID string
	Folder         string
}

func (s StoppedSession) safe() bool {
	for _, id := range []string{s.Key, s.ConversationID} {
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

func validAt(archived bool, changedAt, now time.Time) archiveChange {
	var none archiveChange

	if changedAt.IsZero() || changedAt.After(now) {
		return none
	}

	return archiveChange{archived: archived, at: changedAt}
}

type archiveMark struct {
	Archived bool      `json:"archived"`
	At       time.Time `json:"at"`
}

type desktopRecord struct {
	Key            string `json:"sessionId"`
	ConversationID string `json:"cliSessionId"`
	Archived       bool   `json:"isArchived"`
	ChangedMillis  int64  `json:"archiveSetAtMs"`
}

func (r desktopRecord) change(now time.Time) archiveChange {
	var changed time.Time

	if r.ChangedMillis > 0 {
		changed = time.UnixMilli(r.ChangedMillis)
	}

	return validAt(r.Archived, changed, now)
}

type desktopEntry struct {
	modified time.Time
	record   desktopRecord
}

type archiveCache struct {
	mutex   sync.Mutex
	desktop map[string]desktopEntry
}

func newArchiveCache() *archiveCache {
	return &archiveCache{mutex: sync.Mutex{}, desktop: map[string]desktopEntry{}}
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
				Key: "", ConversationID: "", Archived: false, ChangedMillis: 0,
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

func (d *Driver) runsAtDesk(ctx context.Context, session StoppedSession) bool {
	_, runs := d.runningSessionID(ctx, func(found record) bool {
		return found.key() == session.Key ||
			session.ConversationID != "" && found.SessionID == session.ConversationID
	})

	return runs
}

func (d *Driver) Archived(ctx context.Context, sessions []StoppedSession) map[string]time.Time {
	d.turns.keep(sessions)

	records := d.archives.desktopRecords(d.home)
	now := time.Now()
	found := map[string]time.Time{}

	for _, session := range sessions {
		if !session.safe() {
			continue
		}

		change := newestArchiveChange(
			d.markedChange(session, now), desktopChange(records, session, now),
		)
		if change.archived && !d.runsAtDesk(ctx, session) && !d.usedOrUnreadable(session, change.at) {
			found[session.Key] = change.at
		}
	}

	return found
}

func (d *Driver) markedChange(session StoppedSession, now time.Time) archiveChange {
	var none archiveChange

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

		return validAt(mark.Archived, mark.At, now)
	}

	return none
}

func desktopChange(records []desktopRecord, session StoppedSession, now time.Time) archiveChange {
	matches := []func(desktopRecord) bool{
		func(found desktopRecord) bool { return found.Key == session.Key },
		func(found desktopRecord) bool {
			return session.ConversationID != "" && found.ConversationID == session.ConversationID
		},
	}

	var newest archiveChange

	for _, match := range matches {
		matched := false

		for _, record := range records {
			if !match(record) {
				continue
			}

			matched = true

			if change := record.change(now); change.at.After(newest.at) {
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
