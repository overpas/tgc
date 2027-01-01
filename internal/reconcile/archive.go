package reconcile

import (
	"context"
	"time"

	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/store"
)

func (l *loop) markArchivesSince() {
	if !l.state.ArchivesSince.IsZero() {
		return
	}

	l.state.ArchivesSince = time.Now()

	l.saveState()
}

func (l *loop) doesNotRun(found store.Session) bool {
	if found.Status != store.StatusEnded && found.Status != store.StatusPaused {
		return false
	}

	return l.live[topicKey{chatID: found.ChatID, threadID: found.ThreadID}] == nil &&
		!l.deskStartInProgress(found)
}

func (l *loop) listDesksAndDeleteArchived(ctx context.Context) {
	l.listDesks(ctx)
	l.deleteArchived(ctx)
}

func (l *loop) deleteArchived(ctx context.Context) {
	if l.options.DeskArchived == nil || l.settings.inUse.KeepForever {
		return
	}

	var (
		asked   []store.Session
		stopped []attached.StoppedSession
	)

	for _, found := range l.state.Sessions {
		if !l.doesNotRun(found) {
			continue
		}

		conversationID, prompted := found.Conversation()
		if !prompted {
			conversationID = ""
		}

		asked = append(asked, found)
		stopped = append(stopped, attached.StoppedSession{
			Key: found.ID, ConversationID: conversationID, Folder: found.RunFolder(),
		})
	}

	if len(stopped) == 0 {
		return
	}

	archived := l.options.DeskArchived(ctx, stopped)
	now := time.Now()

	for _, found := range asked {
		at, ok := archived[found.ID]
		if ok && at.After(l.state.ArchivesSince) {
			l.deleteTopic(found, now)
		}
	}
}
