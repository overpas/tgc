package reconcile

import (
	"errors"

	"github.com/overpas/tgc/internal/bot"
)

type probeTracker struct {
	posted bool
}

func newProbeTracker() probeTracker {
	return probeTracker{posted: false}
}

func (l *loop) applyProbeResult(id string, chatID int64, err error) {
	switch {
	case errors.Is(err, bot.ErrTopicGone):
		l.forget(id)
	case errors.Is(err, bot.ErrChatGone):
		l.dropChat(chatID)
	case errors.Is(err, bot.ErrProbePosted) && !l.probes.posted:
		l.probes.posted = true

		l.reportf("The probe of a topic posted a message: %v", err)
	}
}
