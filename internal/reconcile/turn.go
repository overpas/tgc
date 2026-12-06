package reconcile

import (
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

type turn struct {
	started     time.Time
	steps       []bot.Step
	pendingText string
	note        string
	progress    *bot.Progress
}

func newTurn() *turn {
	return &turn{started: time.Now(), steps: nil, pendingText: "", note: "", progress: nil}
}

func (t *turn) addText(text string) {
	t.pendingText = text
}

func (t *turn) addStep(step owned.Step) {
	if t.pendingText != "" {
		t.note = t.pendingText
		t.pendingText = ""
	}

	t.steps = append(t.steps, bot.Step{Tool: step.Tool, Detail: step.Detail})
}

func (t *turn) markup(state bot.ProgressState) string {
	return bot.ProgressMarkup(state, t.steps, t.note, time.Since(t.started))
}
