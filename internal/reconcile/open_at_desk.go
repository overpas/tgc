package reconcile

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/overpas/tgc/internal/bot"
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
	openAtDeskPrefix        = "o:"
	openAtDeskButton        = "Open at desk"
	notEndedText            = "This session is not ended any more."
	unknownTopicText        = "tgc does not know this session any more."
)

type deskOpening struct {
	topic          topicKey
	folder         string
	conversationID string
	buttonMessage  int64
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

func (t *openingTracker) take(topic topicKey) bool {
	_, found := t.topics[topic]
	delete(t.topics, topic)

	return found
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

func (l *loop) openAtDeskByCommand(ctx context.Context, topic topicKey) {
	blocked := l.openAtDesk(ctx, topic, 0)
	if blocked != "" {
		l.sendNotice(topic, blocked)
	}
}

func (l *loop) openAtDeskBlock(topic topicKey, sessionID string) string {
	switch {
	case l.openings.holds(topic):
		return openingText
	case l.deletions.inProgress[sessionID]:
		return choiceClosedText
	}

	return ""
}

func (l *loop) openAtDesk(ctx context.Context, topic topicKey, buttonMessage int64) string {
	live := l.live[topic]

	var found *store.Session
	if live != nil {
		found = l.record(live.id)
	} else {
		found = l.recordAt(topic)
	}

	if found == nil {
		l.sendNotice(topic, notRunningText)

		return ""
	}

	blocked := l.openAtDeskBlock(topic, found.ID)
	if blocked != "" {
		return blocked
	}

	refusal := l.openAtDeskRefusal(*found, live != nil)
	if refusal != "" {
		l.sendNotice(topic, refusal)

		return ""
	}

	if live != nil && live.busy {
		live.openAtTurnEnd = func() { l.openAtDeskByCommand(ctx, live.key) }

		l.sendNotice(topic, opensAtTurnEndText)

		return ""
	}

	conversationID, _ := found.Conversation()
	folder := found.RunFolder()

	switch {
	case live != nil:
		l.pauseForDesk(live)
	case found.Desk:
		l.takeFromDesk(found.ID, conversationID)
		l.saveState()
	}

	l.startOpening(ctx, &deskOpening{
		topic: topic, folder: folder, conversationID: conversationID,
		buttonMessage: buttonMessage, cancel: nil, until: time.Time{},
	})

	return ""
}

func (l *loop) openWaiting(live *liveSession) {
	open := live.openAtTurnEnd
	if open == nil || live.busy || len(live.queue) > 0 || l.files.holds(live.key) {
		return
	}

	live.openAtTurnEnd = nil

	open()
}

func (l *loop) openAtDeskRefusal(found store.Session, running bool) string {
	conversationID, prompted := found.Conversation()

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

	held := l.heldElsewhereText(conversationID, found)

	switch {
	case held != "":
		return held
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

	if err == nil {
		l.removeButtons(opening.topic.chatID, opening.buttonMessage)

		return
	}

	if l.openings.topics[opening.topic] == opening {
		delete(l.openings.topics, opening.topic)
		l.sendNotice(opening.topic, cannotOpenText+": "+err.Error()+". To continue there: "+
			owned.ResumeCommand(opening.folder, opening.conversationID)+
			". Or write here to continue it from Telegram.")
	}
}

func (l *loop) removeButtons(chatID, messageID int64) {
	if messageID == 0 {
		return
	}

	err := l.sends.ClearButtons(chatID, messageID)
	if err != nil {
		l.reportf("Cannot remove the button of a message: %v", err)
	}
}

func (l *loop) openAtDeskRows(sessionID string, topic topicKey) [][]bot.Button {
	found := l.record(sessionID)
	if found == nil || !found.Prompted {
		return nil
	}

	data := openAtDeskPrefix + strconv.FormatInt(topic.threadID, 10)

	return [][]bot.Button{{{Text: openAtDeskButton, Data: data}}}
}

func (l *loop) tapOpenAtDesk(ctx context.Context, callback bot.Callback) {
	threadID, err := strconv.ParseInt(
		strings.TrimPrefix(callback.Data, openAtDeskPrefix), 10, 64,
	)
	topic := topicKey{chatID: callback.ChatID, threadID: threadID}
	found := l.recordAt(topic)

	switch {
	case err != nil || found == nil:
		l.answer(ctx, callback.ID, unknownTopicText)
	case !l.openings.holds(topic) && (found.Status != store.StatusEnded || l.live[topic] != nil):
		l.answer(ctx, callback.ID, notEndedText)
	default:
		l.answer(ctx, callback.ID, l.openAtDesk(ctx, topic, callback.MessageID))
	}
}
