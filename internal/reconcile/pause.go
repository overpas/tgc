package reconcile

import (
	"context"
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
	staysPausedText = " The session stays paused."
	staysEndedText  = " The session stays ended."
)

type pendingPause struct {
	id      string
	receipt *bot.Receipt
}

type pauseTracker struct {
	unconfirmed []pendingPause
	probing     map[string]bool
	probeNext   int
}

func newPauseTracker() pauseTracker {
	return pauseTracker{unconfirmed: nil, probing: map[string]bool{}, probeNext: 0}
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
	if l.probes.posted || l.pauses.probing[found.ID] {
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

func (l *loop) continueSession(ctx context.Context, paused store.Session, text string) {
	resumed := l.openContinued(ctx, paused, paused.ID, paused.Prompted, staysPausedText)
	if resumed.session == nil {
		return
	}

	live := l.adopt(
		topicKey{chatID: paused.ChatID, threadID: paused.ThreadID}, resumed.session,
		paused.Prompted,
	)

	l.markRunning(paused.ID, resumed.session.ProcessID())
	l.prompt(live, text)
}

func (l *loop) openContinued(
	ctx context.Context, found store.Session, conversationID string, prompted bool, stays string,
) continued {
	topic := topicKey{chatID: found.ChatID, threadID: found.ThreadID}

	_, statErr := os.Stat(found.Folder)
	if statErr != nil {
		l.send(topic, "Cannot continue this session. "+folderGoneText(found.Folder)+stays)

		return continued{session: nil, err: nil}
	}

	if owned.OpenElsewhere(l.options.Home, conversationID) {
		l.send(topic, deskText)

		return continued{session: nil, err: nil}
	}

	start := l.options.ContinueSession
	if start == nil {
		start = continueOwned
	}

	resumed := start(ctx, found.Folder, conversationID, prompted)
	if resumed.err != nil {
		l.send(topic, "Cannot continue this session: "+resumed.err.Error()+"."+stays)
	}

	return resumed
}
