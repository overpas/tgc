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

type pauseNote struct {
	id      string
	receipt *bot.Receipt
}

func (l *loop) pauseSession(live *liveSession) {
	delete(l.live, live.key)

	l.closeRequests(live, tgcStoppedText)
	l.endProgress(live, bot.ProgressStopped)

	receipt := l.sendReceipt(
		live.key.chatID, live.key.threadID, pausedText+droppedText(live.dropped+len(live.queue)),
	)

	l.notes = append(l.notes, pauseNote{id: live.id, receipt: receipt})
}

func (l *loop) confirmPauses() {
	for _, note := range l.notes {
		if note.receipt != nil && note.receipt.Sent() {
			l.setStatus(note.id, store.StatusPaused)
		}
	}

	l.notes = nil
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

	for _, found := range slices.Clone(l.state.Sessions) {
		if found.Status == store.StatusPaused {
			l.probeTopic(ctx, found)
		}
	}
}

func (l *loop) probePaused(ctx context.Context) {
	paused := slices.DeleteFunc(slices.Clone(l.state.Sessions), func(found store.Session) bool {
		return found.Status != store.StatusPaused
	})
	if len(paused) == 0 {
		return
	}

	l.probeNext %= len(paused)
	l.probeTopic(ctx, paused[l.probeNext])

	l.probeNext++
}

func (l *loop) probeTopic(ctx context.Context, found store.Session) {
	err := l.options.Bot.RenameTopic(ctx, found.ChatID, found.ThreadID, found.TopicName)

	switch {
	case errors.Is(err, bot.ErrTopicGone):
		l.forget(found.ID)
	case errors.Is(err, bot.ErrChatGone):
		l.forgetChat(found.ChatID)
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

	resumed, err := owned.Resume(ctx, paused.Folder, paused.ID)
	if err != nil {
		l.send(
			paused.ChatID, paused.ThreadID,
			"Cannot continue this session: "+err.Error()+". The session stays paused.",
		)

		return
	}

	live := l.adopt(
		topicKey{chatID: paused.ChatID, threadID: paused.ThreadID}, paused.Folder, resumed, true,
	)

	l.reopen(paused.ID, resumed.ProcessID())
	l.prompt(ctx, live, text)
}
