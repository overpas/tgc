package reconcile

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/overpas/tgc/internal/deskwindow"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	commandDesk             = "desk"
	openingAtDeskText       = "Opening this session at the desk."
	opensAtTurnEndText      = "This session opens at the desk when the turn ends."
	alreadyAtDeskText       = "This session is already open at the desk."
	noPromptText            = "This session has no conversation yet. Write a message here first."
	cannotOpenText          = "Cannot open the session at the desk"
	unknownConversationText = cannotOpenText + ". tgc does not know its conversation."
	openingText             = "This session is opening at the desk. Try again in a moment."
	openingWait             = time.Minute
)

type deskOpening struct {
	topic          topicKey
	folder         string
	conversationID string
	cancel         context.CancelFunc
	until          time.Time
}

type openingTracker struct {
	topics  map[topicKey]*deskOpening
	running map[*deskOpening]bool
	openers sync.WaitGroup
	wait    time.Duration
}

func newOpeningTracker() openingTracker {
	return openingTracker{
		topics: map[topicKey]*deskOpening{}, running: map[*deskOpening]bool{},
		openers: sync.WaitGroup{}, wait: openingWait,
	}
}

func (t *openingTracker) holds(topic topicKey) bool {
	opening := t.topics[topic]

	return opening != nil && time.Now().Before(opening.until)
}

func (t *openingTracker) cancelAll() {
	for opening := range t.running {
		opening.cancel()
	}
}

func openDeskWindow(
	ctx context.Context, desktopApp bool, folder, conversationID string,
) error {
	command, err := owned.WindowCommand(conversationID, desktopApp)
	if err != nil {
		return fmt.Errorf("%w", err)
	}

	target := deskwindow.Terminal
	if desktopApp {
		target = deskwindow.DesktopApp
	}

	err = deskwindow.Open(ctx, target, folder, command)
	if err != nil {
		return fmt.Errorf("%w", err)
	}

	return nil
}

func conversationOf(found store.Session) (string, bool) {
	if found.Desk {
		return found.ConversationID, true
	}

	return found.ID, found.Prompted
}

func (l *loop) openAtDesk(ctx context.Context, topic topicKey) {
	live := l.live[topic]

	var found *store.Session
	if live != nil {
		found = l.record(live.id)
	} else {
		found = l.recordAt(topic)
	}

	switch {
	case found == nil:
		l.sendNotice(topic, notRunningText)

		return
	case found.Desk && found.Status != store.StatusEnded:
		l.sendNotice(topic, alreadyAtDeskText)

		return
	}

	refusal := l.deskRefusal(*found, live != nil)
	if refusal != "" {
		l.sendNotice(topic, refusal)

		return
	}

	if live != nil && live.busy {
		live.openAtTurnEnd = func() { l.openAtDesk(ctx, live.key) }

		l.sendNotice(topic, opensAtTurnEndText)

		return
	}

	conversationID, _ := conversationOf(*found)
	folder := found.RunFolder()

	switch {
	case live != nil:
		l.pauseForDesk(live)
	case found.Desk:
		l.takeFromDesk(found.ID, conversationID)
		l.saveState()
	}

	l.startOpening(ctx, &deskOpening{
		topic: topic, folder: folder, conversationID: conversationID, cancel: nil, until: time.Time{},
	})
}

func (l *loop) openWaiting(live *liveSession) {
	open := live.openAtTurnEnd
	if open == nil || live.busy || len(live.queue) > 0 {
		return
	}

	live.openAtTurnEnd = nil

	open()
}

func (l *loop) deskRefusal(found store.Session, running bool) string {
	conversationID, prompted := conversationOf(found)

	switch {
	case conversationID == "":
		return unknownConversationText
	case !prompted:
		return noPromptText
	}

	_, err := os.Stat(found.RunFolder())
	if err != nil {
		return cannotOpenText + ". " + folderGoneText(found.RunFolder())
	}

	holder := l.record(conversationID)

	switch {
	case holder != nil && holder.ID != found.ID:
		return anotherTopicText + " " + topicLink(holder.ChatID, holder.ThreadID) + staysEndedText
	case !running && owned.OpenElsewhere(l.options.Home, conversationID):
		return alreadyAtDeskText
	}

	return ""
}

func (l *loop) pauseForDesk(live *liveSession) {
	l.stopProcess(live)
	l.releaseLive(live, continuesAtDeskOutcome)
	l.sendDroppedNote(live.key, live.dropped)
	l.setStatus(live.id, store.StatusPaused)
}

func (l *loop) startOpening(ctx context.Context, opening *deskOpening) {
	l.sendNotice(opening.topic, openingAtDeskText)

	openCtx, cancel := context.WithCancel(ctx)
	opening.cancel = cancel
	opening.until = time.Now().Add(l.openings.wait)
	l.openings.running[opening] = true
	l.openings.topics[opening.topic] = opening

	desktopApp := l.settings.inUse.DesktopApp
	open := l.openWindow

	l.openings.openers.Go(func() {
		err := open(openCtx, desktopApp, opening.folder, opening.conversationID)

		l.post(func() { l.finishOpening(opening, err) })
	})
}

func (l *loop) finishOpening(opening *deskOpening, err error) {
	delete(l.openings.running, opening)
	opening.cancel()

	if err != nil && l.openings.topics[opening.topic] == opening {
		delete(l.openings.topics, opening.topic)
		l.sendNotice(opening.topic, cannotOpenText+": "+err.Error()+". To continue there: "+
			owned.ResumeCommand(opening.folder, opening.conversationID)+
			". Or write here to continue it from Telegram.")
	}
}
