//go:build e2e

package e2e_test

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
