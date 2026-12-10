package reconcile

import (
	"context"
	"errors"
	"fmt"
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
	deskEndNoticeText      = "The session ended at the desk."
	writeToContinueText    = " Write here to continue it from Telegram."
	continuesAtDeskText    = "This session continues at the desk."
	continuesAtDeskOutcome = "Not answered: the session continues at the desk."
	deskFollowedText       = "Followed from now. The earlier work is at the desk."
	deskPromptLabel        = "You at the desk"
	deskPostWait           = 2 * time.Second
	unconfirmedWait        = time.Minute
	endedGrace             = 15 * time.Second
	deskTopicRetryWait     = time.Minute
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
	key         string
	topic       topicKey
	seenName    string
	waiting     bool
	busy        bool
	placeholder bool
	changed     time.Time
	turn        *turn
	turns       int
	handed      []handedText
}

type deskTracker struct {
	sessions    map[string]*deskSession
	mirrored    map[postedKey]bool
	unconfirmed []unconfirmedPrompt
	starts      map[string][]attached.Event
	unlisted    map[string]bool
	retryAt     map[string]time.Time
	requests    map[string]*deskRequest
}

func newDeskTracker() deskTracker {
	return deskTracker{
		sessions: map[string]*deskSession{}, mirrored: map[postedKey]bool{},
		unconfirmed: nil, starts: map[string][]attached.Event{},
		unlisted: map[string]bool{}, retryAt: map[string]time.Time{},
		requests: map[string]*deskRequest{},
	}
}

func (d *deskTracker) unlist(key string) {
	d.unlisted[key] = true
}

func (d *deskTracker) relist(key string) {
	delete(d.unlisted, key)
}

func (d *deskTracker) clearRetry(key string) {
	delete(d.retryAt, key)
}

func (d *deskTracker) listed(key string) bool {
	return !d.unlisted[key]
}

func newDeskSession(found store.Session) *deskSession {
	return &deskSession{
		key: found.ID, topic: topicKey{chatID: found.ChatID, threadID: found.ThreadID},
		seenName: "", waiting: false, busy: false, placeholder: false, changed: time.Now(),
		turn: nil, turns: 0, handed: nil,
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

func (l *loop) liveOf(event attached.Event) *liveSession {
	for _, live := range l.live {
		if live.id == event.Key || live.id == event.SessionID {
			return live
		}
	}

	return nil
}

func (l *loop) ownProcess(event attached.Event) bool {
	if event.ProcessID == 0 {
		return false
	}

	for _, live := range l.live {
		if live.session != nil && live.session.ProcessID() == event.ProcessID {
			return true
		}

		found := l.record(live.id)
		if found != nil && found.ProcessID == event.ProcessID {
			return true
		}
	}

	return false
}

func (l *loop) takeOverLive(event attached.Event) {
	if event.Kind == attached.EventEnd {
		return
	}

	live := l.liveOf(event)
	if live != nil {
		l.handOverToDesk(live, event)
	}
}

func (l *loop) handleDeskEvent(ctx context.Context, event attached.Event) {
	if !l.routeDeskEvent(ctx, event) {
		l.releaseUnseen(event)
	}
}

func (l *loop) routeDeskEvent(ctx context.Context, event attached.Event) bool {
	if l.ownProcess(event) {
		return false
	}

	l.takeOverLive(event)

	queued, starting := l.desks.starts[event.Key]
	if starting {
		l.desks.starts[event.Key] = append(queued, event)

		return true
	}

	desk := l.desks.sessions[event.Key]
	if desk != nil {
		l.applyDeskEvent(ctx, desk, event)

		return true
	}

	if event.Kind == attached.EventPrompt {
		l.startDesk(ctx, event)

		return true
	}

	return false
}

func (l *loop) listDesks(ctx context.Context) {
	if l.options.DeskSessions == nil {
		return
	}

	for _, event := range l.options.DeskSessions(ctx) {
		l.handleListed(ctx, event)
	}
}

func (l *loop) handleListed(ctx context.Context, event attached.Event) {
	if l.ownProcess(event) {
		return
	}

	l.takeOverLive(event)

	desk := l.desks.sessions[event.Key]
	if desk != nil {
		if desk.turn == nil {
			desk.busy = event.Busy
		}

		return
	}

	_, starting := l.desks.starts[event.Key]
	if starting || !l.desks.listed(event.Key) ||
		time.Now().Before(l.desks.retryAt[event.Key]) {
		return
	}

	found := l.deskRecord(event)
	if found != nil && found.Status == store.StatusEnded && time.Since(found.EndedAt) < endedGrace {
		return
	}

	l.startDesk(ctx, event)
}

func (l *loop) applyDeskEvent(ctx context.Context, desk *deskSession, event attached.Event) {
	l.followProcess(desk, event.ProcessID)
	l.followConversation(desk, event.SessionID)
	l.renameDesk(desk, desk.nameAfter(event))

	switch event.Kind {
	case attached.EventNone, attached.EventListed:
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
	case attached.EventFinished:
		l.deskFinished(desk, event.InputKey)
	case attached.EventRequest:
		l.deskAsks(desk, event)
	case attached.EventRequestGone:
		l.deskRequestEnded(desk, event.RequestID, answeredAtDeskText, false)
	case attached.EventRequestExpired:
		l.deskRequestEnded(desk, event.RequestID, notAnsweredInTimeText, true)
	}
}

func (d *deskSession) nameAfter(event attached.Event) string {
	if event.Name != "" {
		d.placeholder = false

		return event.Name
	}

	if !d.placeholder || event.Kind != attached.EventPrompt {
		return ""
	}

	name := nameFromPrompt(event.Text)
	d.placeholder = name == ""

	return name
}

func (l *loop) followProcess(desk *deskSession, processID int) {
	found := l.record(desk.key)
	if processID == 0 || found == nil || found.ProcessID == processID {
		return
	}

	found.ProcessID = processID

	l.saveState()
}

func (l *loop) followConversation(desk *deskSession, sessionID string) {
	found := l.record(desk.key)
	if sessionID == "" || found == nil || found.ConversationID == sessionID {
		return
	}

	found.ConversationID = sessionID

	l.saveState()
}

func deskTitle(event attached.Event) string {
	name := cleanTopicName(event.Name)
	if name != "" {
		return name
	}

	name = cleanTopicName(event.PlaceholderName)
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

	switch {
	case found == nil:
		l.createDeskTopic(ctx, event, nil, false)
	case found.Status == store.StatusOpen && found.Desk, l.probes.posted:
		l.finishStart(ctx, []attached.Event{event})
	default:
		l.probeThenStart(ctx, found, event)
	}
}

func (l *loop) probeThenStart(ctx context.Context, found *store.Session, event attached.Event) {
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

func isPrompt(event attached.Event) bool {
	return event.Kind == attached.EventPrompt
}

func (l *loop) skipToFirstPrompt(events []attached.Event) []attached.Event {
	index := slices.IndexFunc(events, isPrompt)
	if index < 0 {
		index = len(events)
	}

	for _, skipped := range events[:index] {
		l.releaseUnseen(skipped)
	}

	return events[index:]
}

func (l *loop) takeStart(key string) []attached.Event {
	queued := l.desks.starts[key]

	delete(l.desks.starts, key)

	return queued
}

func (l *loop) createDeskTopic(
	ctx context.Context, event attached.Event, later []attached.Event, retried bool,
) {
	chatID, err := l.groupFor(ctx, event.Folder)
	if err != nil {
		l.deskTopicFailed(ctx, event, later, err)

		return
	}

	l.desks.starts[event.Key] = later

	err = l.sends.CreateTopic(chatID, deskTitle(event), func(threadID int64, err error) {
		l.post(func() { l.topicMade(ctx, event, chatID, threadID, err, retried) })
	})
	if err != nil {
		delete(l.desks.starts, event.Key)
		l.deskTopicFailed(ctx, event, later, err)
	}
}

func (l *loop) deskTopicFailed(
	ctx context.Context, event attached.Event, later []attached.Event, err error,
) {
	l.desks.retryAt[event.Key] = time.Now().Add(deskTopicRetryWait)
	l.reportf("Cannot make the topic of a desk session: %v", err)

	l.finishStart(ctx, l.skipToFirstPrompt(later))
}

func (l *loop) topicMade(
	ctx context.Context, event attached.Event, chatID, threadID int64, err error, retried bool,
) {
	later := l.takeStart(event.Key)

	if errors.Is(err, bot.ErrChatGone) && !retried {
		l.replaceGroup(event.Folder, chatID)
		l.createDeskTopic(ctx, event, later, true)

		return
	}

	if err != nil {
		l.deskTopicFailed(ctx, event, later, fmt.Errorf("create the topic: %w", err))

		return
	}

	desk := l.registerDesk(event, chatID, threadID)

	if event.Kind != attached.EventPrompt && !slices.ContainsFunc(later, isPrompt) {
		l.send(desk.topic, deskFollowedText)
	}

	l.applyDeskEvent(ctx, desk, event)

	for _, other := range later {
		l.applyDeskEvent(ctx, desk, other)
	}
}

func (l *loop) finishStart(ctx context.Context, events []attached.Event) {
	if len(events) > 0 && events[0].Kind == attached.EventListed && !l.desks.listed(events[0].Key) {
		events = l.skipToFirstPrompt(events)
	}

	if len(events) == 0 {
		return
	}

	found := l.deskRecord(events[0])
	if found == nil {
		l.createDeskTopic(ctx, events[0], events[1:], false)

		return
	}

	desk := l.resumeDesk(found, events[0])

	for _, event := range events {
		l.applyDeskEvent(ctx, desk, event)
	}
}

func (l *loop) registerDesk(event attached.Event, chatID, threadID int64) *deskSession {
	l.state.Sessions = append(l.state.Sessions, store.Session{
		ID: event.Key, Folder: event.Folder, ChatID: chatID, ThreadID: threadID,
		TopicName: deskTitle(event), Status: store.StatusOpen, StartedAt: time.Now(),
		EndedAt: time.Time{}, ProcessID: event.ProcessID, ProgressMessageID: 0, Prompted: false,
		Desk: true, ConversationID: event.SessionID,
	})

	l.desks.relist(event.Key)

	desk := l.followAtDesk(l.record(event.Key), event)
	desk.placeholder = event.Kind == attached.EventListed && event.Name == ""

	return desk
}

func (l *loop) resumeDesk(found *store.Session, event attached.Event) *deskSession {
	if found.Status != store.StatusOpen || !found.Desk {
		err := l.sends.ReopenTopic(found.ChatID, found.ThreadID)
		if err != nil {
			l.reportf("Cannot reopen the topic: %v", err)
		}
	}

	return l.followAtDesk(found, event)
}

func (l *loop) followAtDesk(found *store.Session, event attached.Event) *deskSession {
	found.ID = event.Key
	found.Desk = true
	found.ConversationID = event.SessionID

	applyStatus(found, store.StatusOpen, event.ProcessID)
	l.saveState()

	desk := newDeskSession(*found)
	desk.busy = event.Busy
	l.desks.sessions[event.Key] = desk

	return desk
}

func (l *loop) renameDesk(desk *deskSession, title string) {
	name := cleanTopicName(title)

	found := l.record(desk.key)
	if name == "" || found == nil || name == found.TopicName || name == desk.seenName {
		return
	}

	desk.seenName = name

	l.setTopicName(desk.key, desk.topic, name)
}

func (l *loop) deskPrompt(ctx context.Context, desk *deskSession, text string) {
	l.closeDeskRequests(desk, answeredAtDeskText)

	posted := !desk.takeHanded(text)

	l.endDeskTurn(desk, bot.ProgressStopped)

	if posted {
		l.postPrompt(ctx, desk, text)
	}

	desk.openTurn()
	desk.waiting = false
	desk.changed = time.Now()

	l.markPrompted(desk.key)
}

func (d *deskSession) working() bool {
	return d.turn != nil || d.busy
}

func (d *deskSession) openTurn() {
	d.turns++
	d.turn = newTurn(d.turns, nil)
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

func (d *deskSession) ensureTurn() {
	if d.turn == nil {
		d.openTurn()
		d.busy = false
		d.changed = time.Now()
	}
}

func (l *loop) deskWaiting(desk *deskSession) bool {
	return desk.waiting || l.hasOpenRequests(desk)
}

func (l *loop) deskProgressState(desk *deskSession) bot.ProgressState {
	switch {
	case l.hasOpenRequests(desk):
		return bot.ProgressWaitsForYou
	case desk.waiting:
		return bot.ProgressWaitsAtDesk
	}

	return bot.ProgressWorking
}

func (l *loop) showDeskProgress(desk *deskSession) {
	if desk.turn != nil {
		l.showProgress(desk.turn, desk.topic, l.deskProgressState(desk))
	}
}

func (l *loop) deskStep(desk *deskSession, step attached.Step) {
	desk.ensureTurn()

	desk.waiting = false

	desk.turn.addStep(step.Tool, step.Detail)
	l.showDeskProgress(desk)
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

	l.showDeskProgress(desk)
}

func (l *loop) deskAnswer(desk *deskSession, text string) {
	l.closeDeskRequests(desk, answeredAtDeskText)

	desk.forgetEnteredHanded()

	if !desk.working() {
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
	desk.busy = false

	l.settleProgress(desk.key, desk.topic, current, state)
}

func (l *loop) endDesk(desk *deskSession) {
	l.closeDeskRequests(desk, sessionEndedOutcome)
	l.endDeskTurn(desk, bot.ProgressStopped)

	delete(l.desks.sessions, desk.key)

	l.setStatus(desk.key, store.StatusEnded)

	found := l.record(desk.key)
	if found != nil {
		l.send(
			desk.topic,
			deskEndNoticeText+deletionSentence(*found, l.options.Settings)+writeToContinueText,
		)
	}

	l.closeTopic(desk.topic.chatID, desk.topic.threadID)
}

func (l *loop) sweepDesks(ctx context.Context) {
	for _, desk := range slices.Collect(maps.Values(l.desks.sessions)) {
		found := l.record(desk.key)
		if found != nil && found.ProcessID != 0 && !l.options.DeskAlive(ctx, found.ProcessID, found.ID) {
			l.endDesk(desk)
		}
	}
}

func (l *loop) releaseDesks() {
	l.closeAllDeskRequests(tgcStoppedText)

	for _, desk := range l.desks.sessions {
		l.endDeskTurn(desk, bot.ProgressNotFollowed)
	}
}

func (l *loop) recoverDesks(ctx context.Context) {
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

		if found.ProcessID != 0 && !l.options.DeskAlive(ctx, found.ProcessID, found.ID) {
			l.endDesk(desk)
		}
	}
}

func (l *loop) handOverToDesk(live *liveSession, event attached.Event) {
	found := l.record(live.id)
	if found == nil || l.deskKeyTaken(live.id, event.Key) {
		return
	}

	l.stopProcess(live)
	l.releaseLive(live, continuesAtDeskOutcome)
	l.send(live.key, continuesAtDeskText+droppedText(live.dropped+len(live.queue)))

	desk := l.followAtDesk(found, event)
	desk.seenName = cleanTopicName(event.Name)
}

func (l *loop) deskKeyTaken(liveID, key string) bool {
	return key != liveID && (l.desks.sessions[key] != nil || l.record(key) != nil)
}
