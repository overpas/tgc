package reconcile

import (
	"context"
	"slices"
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

func (l *loop) idle(found store.Session) bool {
	if found.Status != store.StatusEnded && found.Status != store.StatusPaused {
		return false
	}

	if l.live[topicKey{chatID: found.ChatID, threadID: found.ThreadID}] != nil {
		return false
	}

	conversationID, _ := found.Conversation()

	for key, queued := range l.desks.starts {
		if key == found.ID || slices.ContainsFunc(queued, func(event attached.Event) bool {
			return event.SessionID == found.ID || event.SessionID == conversationID
		}) {
			return false
		}
	}

	return true
}

func (l *loop) followDesks(ctx context.Context) {
	l.listDesks(ctx)
	l.deleteArchived(ctx)
}

func (l *loop) deleteArchived(ctx context.Context) {
	if l.options.DeskArchived == nil || l.settings.inUse.KeepForever {
		return
	}

	var idle []attached.IdleSession

	for _, found := range l.state.Sessions {
		if !l.idle(found) {
			continue
		}

		conversationID, prompted := found.Conversation()
		if !prompted {
			conversationID = ""
		}

		idle = append(idle, attached.IdleSession{
			ID: found.ID, ConversationID: conversationID, Folder: found.RunFolder(),
		})
	}

	if len(idle) == 0 {
		return
	}

	archived := l.options.DeskArchived(ctx, idle)
	now := time.Now()

	for _, found := range slices.Clone(l.state.Sessions) {
		at, ok := archived[found.ID]
		if ok && at.After(l.state.ArchivesSince) && l.idle(found) {
			l.deleteTopic(found, now)
		}
	}
}
