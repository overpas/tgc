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

type probe struct {
	id     string
	chatID int64
	err    error
}

func (l *loop) pauseSession(live *liveSession) {
	delete(l.live, live.key)

	l.closeRequests(live, tgcStoppedText)
	l.endProgress(live, bot.ProgressStopped)

	receipt := l.sendReceipt(
		live.key.chatID, live.key.threadID, pausedText+droppedText(live.dropped+len(live.queue)),
	)

	l.unconfirmed = append(l.unconfirmed, pendingPause{id: live.id, receipt: receipt})
}

func (l *loop) confirmPauses() {
	for _, pending := range l.unconfirmed {
		if pending.receipt != nil && pending.receipt.Sent() {
			l.setStatus(pending.id, store.StatusPaused)
		}
	}

	l.unconfirmed = nil
}

func (l *loop) recoverSessions(ctx context.Context) {
	for index := range l.state.Sessions {
		found := &l.state.Sessions[index]
		if found.Status != store.StatusOpen {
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

		l.send(found.ChatID, found.ThreadID, pausedText)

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

	l.probeNext %= len(paused)
	l.probeTopic(paused[l.probeNext])

	l.probeNext++
}

func (l *loop) probeTopic(found store.Session) {
	if l.probing[found.ID] {
		return
	}

	l.probing[found.ID] = true

	sessionID, chatID := found.ID, found.ChatID

	err := l.sends.ProbeTopic(found.ChatID, found.ThreadID, func(err error) {
		select {
		case l.probes <- probe{id: sessionID, chatID: chatID, err: err}:
		case <-l.quit:
		}
	})
	if err != nil {
		delete(l.probing, sessionID)
	}
}

func (l *loop) finishProbe(done probe) {
	delete(l.probing, done.id)

	switch {
	case errors.Is(done.err, bot.ErrTopicGone):
		l.forget(done.id)
	case errors.Is(done.err, bot.ErrChatGone):
		l.dropChat(done.chatID)
	}
}

func (l *loop) continueSession(ctx context.Context, paused store.Session, text string) {
	_, statErr := os.Stat(paused.Folder)
	if statErr != nil {
		l.send(
			paused.ChatID, paused.ThreadID,
			"Cannot continue this session. "+folderGoneText(paused.Folder)+
				" The session stays paused.",
		)

		return
	}

	if owned.OpenElsewhere(l.options.Home, paused.ID) {
		l.send(paused.ChatID, paused.ThreadID, deskText)

		return
	}

	var resumed *owned.Session

	var err error

	if paused.Prompted {
		resumed, err = owned.Resume(ctx, paused.Folder, paused.ID)
	} else {
		resumed, err = owned.Start(ctx, paused.Folder, paused.ID)
	}

	if err != nil {
		l.send(
			paused.ChatID, paused.ThreadID,
			"Cannot continue this session: "+err.Error()+". The session stays paused.",
		)

		return
	}

	live := l.adopt(
		topicKey{chatID: paused.ChatID, threadID: paused.ThreadID}, paused.Folder, resumed,
		paused.Prompted,
	)

	l.markRunning(paused.ID, resumed.ProcessID())
	l.prompt(ctx, live, text)
}
