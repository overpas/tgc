package reconcile

import (
	"time"

	"github.com/overpas/tgc/internal/bot"
)

type turn struct {
	number      int
	rows        [][]bot.Button
	started     time.Time
	steps       []bot.Step
	pendingText string
	note        string
	progress    *bot.Progress
	origin      speechOrigin
}

func newTurn(number int, rows [][]bot.Button) *turn {
	return &turn{
		number: number, rows: rows, started: time.Now(), steps: nil, pendingText: "", note: "",
		progress: nil, origin: typed(),
	}
}

func (t *turn) addText(text string) {
	t.pendingText = text
}

func (t *turn) addStep(tool, detail string) {
	if t.pendingText != "" {
		t.note = t.pendingText
		t.pendingText = ""
	}

	t.steps = append(t.steps, bot.Step{Tool: tool, Detail: detail})
}

func (t *turn) markup(state bot.ProgressState) string {
	return bot.ProgressMarkup(state, t.steps, t.note, time.Since(t.started))
}
