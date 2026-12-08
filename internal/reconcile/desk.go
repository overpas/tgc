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
	deskPostWait    = 2 * time.Second
	unconfirmedWait = time.Minute
)

type postedKey struct {
	chatID    int64
	messageID int64
}

type unconfirmedPrompt struct {
	topic topicKey
	text  string
	until time.Time
}

type deskSession struct {
	key     string
	topic   topicKey
	naming  string
	waiting bool
	changed time.Time
	turn    *turn
	turns   int
}

type deskTracker struct {
	sessions    map[string]*deskSession
	mirrored    map[postedKey]bool
	unconfirmed []unconfirmedPrompt
	starts      map[string][]attached.Event
}

func newDeskTracker() deskTracker {
	return deskTracker{
		sessions: map[string]*deskSession{}, mirrored: map[postedKey]bool{},
		unconfirmed: nil, starts: map[string][]attached.Event{},
	}
}

func newDeskSession(found store.Session) *deskSession {
	return &deskSession{
		key: found.ID, topic: topicKey{chatID: found.ChatID, threadID: found.ThreadID},
		naming: "", waiting: false, changed: time.Now(), turn: nil, turns: 0,
	}
}

func (l *loop) takeMirrored(message bot.Message) bool {
	key := postedKey{chatID: message.ChatID, messageID: message.ID}
	if message.ID != 0 && l.desks.mirrored[key] {
		delete(l.desks.mirrored, key)

		return true
	}

	return l.takeUnconfirmed(message)
}

func (l *loop) takeUnconfirmed(message bot.Message) bool {
	now := time.Now()
	topic := topicKey{chatID: message.ChatID, threadID: message.ThreadID}
	text := strings.TrimSpace(message.Text)
	taken := false

	l.desks.unconfirmed = slices.DeleteFunc(l.desks.unconfirmed, func(prompt unconfirmedPrompt) bool {
		if !prompt.until.After(now) {
			return true
		}

		if !taken && prompt.topic == topic && prompt.text == text {
			taken = true

			return true
		}

		return false
	})

	return taken
}

func (l *loop) ownsKey(event attached.Event) bool {
	for _, live := range l.live {
		if live.id == event.Key || live.id == event.SessionID {
			return true
		}
	}

	return false
}

func (l *loop) handleDeskEvent(ctx context.Context, event attached.Event) {
	if l.ownsKey(event) {
		return
	}

	queued, starting := l.desks.starts[event.Key]
	if starting {
		l.desks.starts[event.Key] = append(queued, event)

		return
	}

	desk := l.desks.sessions[event.Key]
	if desk != nil {
		l.applyDeskEvent(ctx, desk, event)

		return
	}

	if event.Kind == attached.EventPrompt {
		l.startDesk(ctx, event)
	}
}

func (l *loop) applyDeskEvent(ctx context.Context, desk *deskSession, event attached.Event) {
	l.followProcess(desk, event.ProcessID)
	l.renameDesk(desk, event.Name)

	switch event.Kind {
	case attached.EventNone:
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

	found.ProcessID = processID

	l.saveState()
}

func deskTitle(event attached.Event) string {
	name := cleanTopicName(event.Name)
	if name != "" {
		return name
	}

	return strings.TrimSpace(nameFromPrompt(event.Text))
}

func (l *loop) deskRecord(event attached.Event) *store.Session {
	found := l.record(event.Key)
	if found == nil {
		found = l.record(event.SessionID)
	}

	return found
}

func (l *loop) startDesk(ctx context.Context, event attached.Event) {
	found := l.deskRecord(event)

	if found == nil || found.Status == store.StatusOpen && found.Desk || l.probes.posted {
		l.finishStart(ctx, []attached.Event{event})

		return
	}

	l.desks.starts[event.Key] = []attached.Event{event}

	id, chatID := found.ID, found.ChatID

	err := l.sends.ProbeTopic(found.ChatID, found.ThreadID, func(err error) {
		l.post(func() {
			l.applyProbeResult(id, chatID, err)
			l.finishStart(ctx, l.takeStart(event.Key))
		})
	})
	if err != nil {
		delete(l.desks.starts, event.Key)
		l.reportf("Cannot probe the topic of a desk session: %v", err)
	}
}

func (l *loop) takeStart(key string) []attached.Event {
	queued := l.desks.starts[key]

	delete(l.desks.starts, key)

	return queued
}

func (l *loop) finishStart(ctx context.Context, events []attached.Event) {
	desk := l.beginDesk(ctx, events[0])
	if desk == nil {
		return
	}

	for _, event := range events {
		l.applyDeskEvent(ctx, desk, event)
	}
}

func (l *loop) beginDesk(ctx context.Context, event attached.Event) *deskSession {
	found := l.deskRecord(event)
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

	desk := newDeskSession(*l.record(event.Key))
	l.desks.sessions[event.Key] = desk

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

	desk := newDeskSession(*found)
	l.desks.sessions[event.Key] = desk

	return desk
}

func (l *loop) renameDesk(desk *deskSession, title string) {
	name := cleanTopicName(title)

	found := l.record(desk.key)
	if name == "" || found == nil || name == found.TopicName || name == desk.naming {
		return
	}

	desk.naming = name

	l.setTopicName(desk.key, desk.topic, name, func(err error) {
		if err == nil && desk.naming == name {
			desk.naming = ""
		}
	})
}

func (l *loop) deskPrompt(ctx context.Context, desk *deskSession, text string) {
	l.endDeskTurn(desk, bot.ProgressStopped)
	l.postPrompt(ctx, desk, text)

	desk.turns++
	desk.turn = newTurn(desk.turns, nil)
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
			l.desks.unconfirmed = append(l.desks.unconfirmed, unconfirmedPrompt{
				topic: desk.topic, text: strings.TrimSpace(part),
				until: time.Now().Add(unconfirmedWait),
			})
			l.send(desk.topic, deskPromptLabel+":\n"+strings.Join(parts[index:], "\n"))

			return
		}

		l.desks.mirrored[postedKey{chatID: desk.topic.chatID, messageID: messageID}] = true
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

	desk.turn.addText(text)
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

	delete(l.desks.sessions, desk.key)

	l.setStatus(desk.key, store.StatusEnded)

	found := l.record(desk.key)
	if found != nil {
		l.send(desk.topic, deskEndText+deletionSentence(*found, l.options.Settings))
	}

	l.closeTopic(desk.topic.chatID, desk.topic.threadID)
}

func (l *loop) sweepDesks() {
	for _, desk := range slices.Collect(maps.Values(l.desks.sessions)) {
		found := l.record(desk.key)
		if found != nil && found.ProcessID != 0 && !l.options.DeskAlive(found.ProcessID, found.ID) {
			l.endDesk(desk)
		}
	}
}

func (l *loop) releaseDesks() {
	for _, desk := range l.desks.sessions {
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

		desk := newDeskSession(found)
		l.desks.sessions[found.ID] = desk

		if found.ProcessID != 0 && !l.options.DeskAlive(found.ProcessID, found.ID) {
			l.endDesk(desk)
		}
	}
}
