package attached

import (
	"bytes"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/overpas/tgc/internal/wire"
)

const (
	conversationTail = 512 * 1024
	syntheticModel   = "<synthetic>"
	recordAssistant  = "assistant"
	recordUser       = "user"
	recordMode       = "permission-mode"
	toolResultPart   = "tool_result"
)

type turnsEntry struct {
	file     string
	modified time.Time
	since    time.Time
	used     bool
}

type turnsCache struct {
	mutex   sync.Mutex
	entries map[string]turnsEntry
}

func newTurnsCache() *turnsCache {
	return &turnsCache{mutex: sync.Mutex{}, entries: map[string]turnsEntry{}}
}

func (c *turnsCache) keep(sessions []StoppedSession) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	maps.DeleteFunc(c.entries, func(key string, _ turnsEntry) bool {
		return !slices.ContainsFunc(sessions, func(session StoppedSession) bool {
			return session.Key == key
		})
	})
}

func (c *turnsCache) usedOrUnreadable(key, folder, name string, since time.Time) bool {
	file := filepath.Join(folder, name)

	info, err := os.Stat(file)
	if err != nil || !info.ModTime().After(since) {
		return false
	}

	c.mutex.Lock()
	defer c.mutex.Unlock()

	entry, known := c.entries[key]
	if known && entry.file == file && entry.modified.Equal(info.ModTime()) &&
		entry.since.Equal(since) {
		return entry.used
	}

	tail, cut, ok := tailOf(folder, name)
	if !ok {
		return true
	}

	entry = turnsEntry{
		file: file, modified: info.ModTime(), since: since,
		used: answeredTurn(tail, since, cut),
	}
	c.entries[key] = entry

	return entry.used
}

func (d *Driver) usedOrUnreadable(session StoppedSession, since time.Time) bool {
	if session.ConversationID == "" {
		return false
	}

	folder, found := d.conversationFile(session.Folder, session.ConversationID)

	return found && d.turns.usedOrUnreadable(
		session.Key, folder, session.ConversationID+conversationExt, since,
	)
}

func tailOf(folder, name string) ([]byte, bool, bool) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, false, false
	}

	defer func() { _ = root.Close() }()

	file, err := root.Open(name)
	if err != nil {
		return nil, false, false
	}

	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return nil, false, false
	}

	start := max(info.Size()-conversationTail, 0)

	data, err := io.ReadAll(io.NewSectionReader(file, start, info.Size()-start))
	if err != nil {
		return nil, false, false
	}

	if start > 0 {
		_, data, _ = bytes.Cut(data, []byte("\n"))
	}

	return data, start > 0, true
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
			prompted = prompted || written.After(since) && isPrompted(found)
		case recordAssistant:
			if prompted && found.Path("message", keyModel).Text() != syntheticModel {
				return true
			}
		}
	}

	return false
}

func isPrompted(line wire.Node) bool {
	if line.Key("isMeta").Bool() || line.Key("isCompactSummary").Bool() {
		return false
	}

	content := line.Path("message", "content")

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
