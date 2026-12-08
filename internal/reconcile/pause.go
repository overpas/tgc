package reconcile

import (
	"context"
	"errors"
	"os"
	"slices"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	pausedText = "tgc stopped. Write here to continue this session."
	deskText   = "This session is open at the desk. Close it there first, " +
		"then write here again."
	tgcStoppedText  = "Not answered: tgc stopped."
	crashedProgress = "Stopped: tgc ended unexpectedly."
)

type pendingPause struct {
	id      string
	receipt *bot.Receipt
}

type pauseTracker struct {
	unconfirmed []pendingPause
	probing     map[string]bool
	probeNext   int
	probePosted bool
}

func newPauseTracker() pauseTracker {
	return pauseTracker{unconfirmed: nil, probing: map[string]bool{}, probeNext: 0, probePosted: false}
}

func (l *loop) pauseSession(live *liveSession) {
	delete(l.live, live.key)

	l.closeRequests(live, tgcStoppedText)
	l.endProgress(live, bot.ProgressStopped)

	receipt := l.sendReceipt(live.key, pausedText+droppedText(live.dropped+len(live.queue)))

	l.pauses.unconfirmed = append(l.pauses.unconfirmed, pendingPause{id: live.id, receipt: receipt})
}

func (l *loop) confirmPauses() {
	for _, pending := range l.pauses.unconfirmed {
		if pending.receipt != nil && pending.receipt.Sent() {
			l.setStatus(pending.id, store.StatusPaused)
		}
	}

	l.pauses.unconfirmed = nil
}

func (l *loop) recoverSessions(ctx context.Context) {
	for index := range l.state.Sessions {
		found := &l.state.Sessions[index]
		if found.Status != store.StatusOpen || found.Desk {
			continue
		}

		if found.ProcessID != 0 {
			owned.StopLeftover(ctx, found.ProcessID, found.ID)
		}

		if found.ProgressMessageID != 0 {
			err := l.sends.EditMessage(found.ChatID, found.ProgressMessageID, crashedProgress)
			if err != nil {
				l.reportf("Cannot edit the progress message: %v", err)
			}
		}

		l.send(topicKey{chatID: found.ChatID, threadID: found.ThreadID}, pausedText)

		applyStatus(found, store.StatusPaused, 0)
	}

	l.saveState()
}

func (l *loop) probeAllPaused() {
	for _, found := range slices.Clone(l.state.Sessions) {
		if found.Status == store.StatusPaused {
			l.probeTopic(found)
		}
	}
}

func (l *loop) probeNextPaused() {
	paused := slices.DeleteFunc(slices.Clone(l.state.Sessions), func(found store.Session) bool {
		return found.Status != store.StatusPaused
	})
	if len(paused) == 0 {
		return
	}

	l.pauses.probeNext %= len(paused)
	l.probeTopic(paused[l.pauses.probeNext])

	l.pauses.probeNext++
}

func (l *loop) probeTopic(found store.Session) {
	if l.pauses.probePosted || l.pauses.probing[found.ID] {
		return
	}

	l.pauses.probing[found.ID] = true

	sessionID, chatID := found.ID, found.ChatID

	err := l.sends.ProbeTopic(found.ChatID, found.ThreadID, func(err error) {
		l.post(func() { l.finishProbe(sessionID, chatID, err) })
	})
	if err != nil {
		delete(l.pauses.probing, sessionID)
	}
}

func (l *loop) finishProbe(id string, chatID int64, err error) {
	delete(l.pauses.probing, id)

	l.applyProbeResult(id, chatID, err)
}

func (l *loop) applyProbeResult(id string, chatID int64, err error) {
	switch {
	case errors.Is(err, bot.ErrTopicGone):
		l.forget(id)
	case errors.Is(err, bot.ErrChatGone):
		l.dropChat(chatID)
	case errors.Is(err, bot.ErrProbePosted) && !l.pauses.probePosted:
		l.pauses.probePosted = true

		l.reportf("The probe of a paused topic posted a message: %v", err)
	}
}

func (l *loop) continueSession(ctx context.Context, paused store.Session, text string) {
	_, statErr := os.Stat(paused.Folder)
	if statErr != nil {
		l.send(
			topicKey{chatID: paused.ChatID, threadID: paused.ThreadID},
			"Cannot continue this session. "+folderGoneText(paused.Folder)+
				" The session stays paused.",
		)

		return
	}

	if owned.OpenElsewhere(l.options.Home, paused.ID) {
		l.send(topicKey{chatID: paused.ChatID, threadID: paused.ThreadID}, deskText)

		return
	}

	resumed, err := owned.Continue(ctx, paused.Folder, paused.ID, paused.Prompted)
	if err != nil {
		l.send(
			topicKey{chatID: paused.ChatID, threadID: paused.ThreadID},
			"Cannot continue this session: "+err.Error()+". The session stays paused.",
		)

		return
	}

	live := l.adopt(
		topicKey{chatID: paused.ChatID, threadID: paused.ThreadID}, resumed,
		paused.Prompted,
	)

	l.markRunning(paused.ID, resumed.ProcessID())
	l.prompt(ctx, live, text)
}
