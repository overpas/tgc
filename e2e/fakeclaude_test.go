//go:build e2e

package e2e_test

import (
	"encoding/json"
	"strings"
)

type claudeEntry struct {
	Event        string   `json:"event"`
	Type         string   `json:"type"`
	Text         string   `json:"text"`
	Args         []string `json:"args"`
	Cwd          string   `json:"cwd"`
	Behavior     string   `json:"behavior"`
	Message      string   `json:"message"`
	UpdatedInput string   `json:"updatedInput"`
}

type claudeLog []byte

func (l claudeLog) Entries() []claudeEntry {
	lines := strings.Split(strings.TrimSpace(string(l)), "\n")
	entries := make([]claudeEntry, 0, len(lines))

	for _, line := range lines {
		var entry claudeEntry

		err := json.Unmarshal([]byte(line), &entry)
		if err == nil {
			entries = append(entries, entry)
		}
	}

	return entries
}

func (l claudeLog) Kinds() []string {
	entries := l.Entries()
	kinds := make([]string, 0, len(entries))

	for _, entry := range entries {
		kind := entry.Event
		if entry.Type != "" {
			kind += ":" + entry.Type
		}

		if entry.Text != "" {
			kind += ":" + entry.Text
		}

		kinds = append(kinds, kind)
	}

	return kinds
}
