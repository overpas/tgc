//go:build e2e

package e2e_test

import (
	"encoding/json"
	"slices"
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
	Subtype      string   `json:"subtype"`
	Mode         string   `json:"mode"`
	Model        string   `json:"model"`
	Effort       string   `json:"effort"`
}

type claudeLog string

func (l claudeLog) sessionID() string {
	for line := range strings.SplitSeq(strings.TrimSpace(string(l)), "\n") {
		var entry claudeEntry

		err := json.Unmarshal([]byte(line), &entry)
		if err == nil && slices.Contains(entry.Args, "--session-id") {
			return entry.Args[len(entry.Args)-1]
		}
	}

	return ""
}
