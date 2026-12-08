package reconcile

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/store"
)

const (
	deskEndText    = "The session ended at the desk."
	deskAnswerText = "This session runs at the desk. Type there. " +
		"Prompts from Telegram come in a later version."
	deskPromptLabel = "You at the desk"
	deskPostWait    = 15 * time.Second
	topicTitleLimit = 128
)

type postedKey struct {
	chatID    int64
	messageID int64
}

type deskSession struct {
	key       string
	topic     topicKey
	name      string
	processID int
	busy      bool
	waiting   bool
	changed   time.Time
	turn      *turn
	turns     int
}

func newDeskSession(found store.Session, processID int) *deskSession {
	return &deskSession{
		key: found.ID, topic: topicKey{chatID: found.ChatID, threadID: found.ThreadID},
		name: found.TopicName, processID: processID, busy: false, waiting: false,
		changed: time.Now(), turn: nil, turns: 0,
	}
}

func (l *loop) takeMirrored(message bot.Message) bool {
	key := postedKey{chatID: message.ChatID, messageID: message.ID}
	if message.ID == 0 || !l.mirrored[key] {
		return false
	}

	delete(l.mirrored, key)

	return true
}

func (l *loop) ownsKey(event attached.Event) bool {
	for _, live := range l.live {
		if live.id == event.Key || live.id == event.SessionID {
			return true
		}
	}

	return false
}

func (l *loop) deskAlive(pid int) bool {
	return l.options.DeskAlive == nil || l.options.DeskAlive(pid)
}

func (l *loop) handleDeskEvent(ctx context.Context, event attached.Event) {
	if l.ownsKey(event) {
		return
	}

	desk := l.desks[event.Key]

	if desk == nil {
		if event.Kind != attached.EventPrompt {
			return
		}

		desk = l.startDesk(ctx, event)
		if desk == nil {
			return
		}
	}

	l.followProcess(desk, event.ProcessID)
	l.renameDesk(desk, event.Name)

	switch event.Kind {
	case attached.EventPrompt:
		l.deskPrompt(ctx, desk, event.Text)
	case attached.EventStep:
		l.deskStep(desk, event.Step)
	case attached.EventNote:
		l.deskNote(desk, event.Text)
	case attached.EventWaiting:
		l.deskWaits(desk)
	case attached.EventAnswer:
		l.deskAnswer(desk, event.Text)
	case attached.EventEnd:
		l.endDesk(desk)
	}
}

func (l *loop) followProcess(desk *deskSession, processID int) {
	found := l.record(desk.key)
	if processID == 0 || found == nil || found.ProcessID == processID {
		return
	}

	desk.processID = processID
	found.ProcessID = processID

	l.saveState()
}

func deskTitle(event attached.Event) string {
	name := truncate(strings.Join(strings.Fields(event.Name), " "), topicTitleLimit)
	if name != "" {
		return name
	}

	return strings.TrimSpace(topicName(event.Text))
}

func (l *loop) startDesk(ctx context.Context, event attached.Event) *deskSession {
	found := l.record(event.Key)
	if found == nil {
		found = l.record(event.SessionID)
	}

	if found != nil {
		return l.resumeDesk(found, event)
	}

	title := deskTitle(event)

	chatID, threadID, err := l.newTopic(ctx, event.Folder, title)
	if err != nil {
		l.reportf("Cannot make the topic of a desk session: %v", err)

		return nil
	}

	l.state.Sessions = append(l.state.Sessions, store.Session{
		ID: event.Key, Folder: event.Folder, ChatID: chatID, ThreadID: threadID,
		TopicName: title, Status: store.StatusOpen, StartedAt: time.Now(), EndedAt: time.Time{},
		ProcessID: event.ProcessID, ProgressMessageID: 0, Prompted: false, Desk: true,
	})
	l.saveState()

	desk := newDeskSession(*l.record(event.Key), event.ProcessID)
	l.desks[event.Key] = desk

	return desk
}

func (l *loop) resumeDesk(found *store.Session, event attached.Event) *deskSession {
	if found.Status != store.StatusOpen || !found.Desk {
		err := l.sends.ReopenTopic(found.ChatID, found.ThreadID)
		if err != nil {
			l.reportf("Cannot reopen the topic: %v", err)
		}
	}

	found.ID = event.Key
	found.Desk = true
	found.EndedAt = time.Time{}

	applyStatus(found, store.StatusOpen, event.ProcessID)
	l.saveState()

	desk := newDeskSession(*found, event.ProcessID)
	l.desks[event.Key] = desk

	return desk
}

func (l *loop) renameDesk(desk *deskSession, title string) {
	name := truncate(strings.Join(strings.Fields(title), " "), topicTitleLimit)
	if name == "" || name == desk.name {
		return
	}

	err := l.sends.RenameTopic(desk.topic.chatID, desk.topic.threadID, name)
	if err != nil {
		l.reportf("Cannot rename the topic: %v", err)

		return
	}

	desk.name = name

	found := l.record(desk.key)
	if found != nil {
		found.TopicName = name

		l.saveState()
	}
}

func (l *loop) deskPrompt(ctx context.Context, desk *deskSession, text string) {
	l.endDeskTurn(desk, bot.ProgressStopped)
	l.postPrompt(ctx, desk, text)

	desk.turns++
	desk.turn = newTurn(desk.turns, nil)
	desk.busy = true
	desk.waiting = false
	desk.changed = time.Now()

	l.markPrompted(desk.key)
}

func (l *loop) postPrompt(ctx context.Context, desk *deskSession, text string) {
	parts := bot.SplitText(text)
	group := provision.Group{ChannelID: 0, AccessHash: 0}

	found := l.record(desk.key)
	if found != nil {
		group = provision.GroupOf(l.state.Projects[found.Folder].Group)
	}

	postCtx, cancel := context.WithTimeout(ctx, deskPostWait)
	defer cancel()

	for index, part := range parts {
		if strings.TrimSpace(part) == "" {
			continue
		}

		messageID, err := l.options.Account.PostToTopic(postCtx, group, desk.topic.threadID, part)
		if err != nil {
			l.send(desk.topic, deskPromptLabel+":\n"+strings.Join(parts[index:], "\n"))

			return
		}

		l.mirrored[postedKey{chatID: desk.topic.chatID, messageID: messageID}] = true
	}
}

func (l *loop) deskStep(desk *deskSession, step attached.Step) {
	if desk.turn == nil {
		return
	}

	desk.waiting = false

	desk.turn.addStep(step.Tool, step.Detail)
	l.showProgress(desk.turn, desk.topic, bot.ProgressWorking)
}

func (l *loop) deskNote(desk *deskSession, text string) {
	if desk.turn == nil {
		return
	}

	desk.turn.note = text

	if desk.turn.progress == nil {
		return
	}

	state := bot.ProgressWorking
	if desk.waiting {
		state = bot.ProgressWaitsAtDesk
	}

	l.showProgress(desk.turn, desk.topic, state)
}

func (l *loop) deskWaits(desk *deskSession) {
	if desk.turn == nil {
		return
	}

	desk.waiting = true

	l.showProgress(desk.turn, desk.topic, bot.ProgressWaitsAtDesk)
}

func (l *loop) deskAnswer(desk *deskSession, text string) {
	if desk.turn == nil {
		return
	}

	desk.busy = false
	desk.waiting = false
	desk.changed = time.Now()

	l.sendMarkdown(desk.topic, text)
	l.endDeskTurn(desk, bot.ProgressDone)
}

func (l *loop) endDeskTurn(desk *deskSession, state bot.ProgressState) {
	current := desk.turn
	desk.turn = nil

	l.settleProgress(desk.key, desk.topic, current, state)
}

func (l *loop) endDesk(desk *deskSession) {
	l.endDeskTurn(desk, bot.ProgressStopped)

	delete(l.desks, desk.key)

	l.setStatus(desk.key, store.StatusEnded)

	found := l.record(desk.key)
	if found != nil {
		l.send(desk.topic, deskEndText+deletionSentence(*found, l.options.Settings))
	}

	l.closeTopic(desk.topic.chatID, desk.topic.threadID)
}

func (l *loop) sweepDesks() {
	for _, desk := range slices.Collect(maps.Values(l.desks)) {
		if desk.processID != 0 && !l.deskAlive(desk.processID) {
			l.endDesk(desk)
		}
	}
}

func (l *loop) releaseDesks() {
	for _, desk := range l.desks {
		l.endDeskTurn(desk, bot.ProgressNotFollowed)
	}
}

func (l *loop) recoverDesks() {
	for _, found := range slices.Clone(l.state.Sessions) {
		if !found.Desk || found.Status != store.StatusOpen {
			continue
		}

		if found.ProgressMessageID != 0 {
			err := l.sends.EditMessage(found.ChatID, found.ProgressMessageID, bot.NotFollowedText)
			if err != nil {
				l.reportf("Cannot edit the progress message: %v", err)
			}

			l.clearProgress(found.ID)
		}

		desk := newDeskSession(found, found.ProcessID)
		l.desks[found.ID] = desk

		if found.ProcessID != 0 && !l.deskAlive(found.ProcessID) {
			l.endDesk(desk)
		}
	}
}
