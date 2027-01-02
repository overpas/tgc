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
	deskEndNoticeText   = "The session ended at the desk."
	writeToContinueText = " Write here to continue it from Telegram."
	deskFollowedText    = "Followed from now. The earlier work is at the desk."
	deskPromptLabel     = "You at the desk"
	unnamedDeskTitle    = "Session"
	deskPostWait        = 2 * time.Second
	unconfirmedWait     = time.Minute
	endedGrace          = 15 * time.Second
	deskTopicRetryWait  = time.Minute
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
	key               string
	topic             topicKey
	seenName          string
	waiting           bool
	busy              bool
	ignoresListedBusy bool
	placeholder       bool
	changed           time.Time
	turn              *turn
	turns             int
	handed            []handedText
}

type deskTracker struct {
	sessions    map[string]*deskSession
	mirrored    map[postedKey]bool
	unconfirmed []unconfirmedPrompt
	starts      map[string][]attached.Event
	unlisted    map[string]bool
	retryAt     map[string]time.Time
	permissions map[string]*deskPermission
	approved    map[string]*pendingPlan
	clearing    map[*deskSession]*clearRun
}

func newDeskTracker() deskTracker {
	return deskTracker{
		sessions: map[string]*deskSession{}, mirrored: map[postedKey]bool{},
		unconfirmed: nil, starts: map[string][]attached.Event{},
		unlisted: map[string]bool{}, retryAt: map[string]time.Time{},
		permissions: map[string]*deskPermission{}, approved: map[string]*pendingPlan{},
		clearing: map[*deskSession]*clearRun{},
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
		seenName: "", waiting: false, busy: false, ignoresListedBusy: false, placeholder: false,
		changed: time.Now(),
		turn:    nil, turns: 0, handed: nil,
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

func (l *loop) handleDeskEvent(ctx context.Context, event attached.Event) {
	if !l.routeDeskEvent(ctx, event) {
		l.releaseUnseen(event)
	}
}

func (l *loop) routeDeskEvent(ctx context.Context, event attached.Event) bool {
	if l.takeOverUnlessOwn(event) {
		return false
	}

	l.adoptCleared(event)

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
	if l.takeOverUnlessOwn(event) {
		return
	}

	l.adoptCleared(event)

	desk := l.desks.sessions[event.Key]
	if desk != nil {
		if desk.turn == nil {
			desk.ignoresListedBusy = desk.ignoresListedBusy && event.Busy
			desk.busy = event.Busy && !desk.ignoresListedBusy
		}

		l.deskStatusLine(desk, event.SettingLabels)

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
	if l.endsClearedConversation(desk, event) {
		return
	}

	l.followProcess(desk, event.ProcessID)
	l.followConversationAt(desk, event)
	l.renameDesk(desk, desk.nameAfter(event))
	l.deskStatusLine(desk, event.SettingLabels)

	switch event.Kind {
	case attached.EventNone, attached.EventListed:
	case attached.EventPrompt:
		l.deskPrompt(ctx, desk, event.Text, event.Notice)
	case attached.EventStep:
		l.deskStep(desk, event.Step)
	case attached.EventCompaction:
		l.deskCompaction(desk, event.Step)
	case attached.EventNote:
		l.deskNote(desk, event.Text)
	case attached.EventWaiting:
		l.deskWaits(desk)
	case attached.EventAnswer:
		l.deskAnswer(ctx, desk, event.Text)
	case attached.EventEnd, attached.EventClearEnd:
		l.endDesk(desk)
	case attached.EventFinished:
		l.deskFinished(desk, event)
	case attached.EventPermission:
		l.showDeskPermission(desk, event)
	case attached.EventQuestion:
		l.deskQuestion(desk, event)
	case attached.EventPlan:
		l.deskPlan(desk, event)
	case attached.EventRequestGone:
		l.deskRequestEnded(desk, event.RequestID, endAtDesk, false)
	case attached.EventRequestExpired:
		l.deskRequestEnded(desk, event.RequestID, endExpired, true)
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

func (l *loop) followConversationAt(desk *deskSession, event attached.Event) {
	found := l.record(desk.key)
	if found == nil {
		return
	}

	previous := found.ConversationID
	if !applyConversation(found, event) {
		return
	}

	if previous != found.ConversationID && l.desks.clearing[desk] != nil {
		markFreshConversation(found, found.ConversationID)
	}

	l.saveState()
}

func applyConversation(found *store.Session, event attached.Event) bool {
	folder := found.WorkFolder
	if found.ConversationID != event.SessionID || event.WorkFolder != "" {
		folder = event.WorkFolder
	}

	changed := found.ConversationID != event.SessionID || found.WorkFolder != folder

	found.WorkFolder = folder
	found.FreshConversation = found.FreshConversation && found.ConversationID == event.SessionID
	found.ConversationID = event.SessionID

	return changed
}

func deskTitle(event attached.Event) (string, bool) {
	if name := cleanTopicName(event.Name); name != "" {
		return name, false
	}

	if name := strings.TrimSpace(nameFromPrompt(event.Text)); name != "" {
		return name, false
	}

	if name := cleanTopicName(event.PlaceholderName); name != "" {
		return name, true
	}

	if name := folderTitle(event.Folder); name != "" {
		return name, true
	}

	return unnamedDeskTitle, true
}

func (l *loop) deskRecord(event attached.Event) *store.Session {
	found := l.record(event.Key)
	if found == nil {
		found = l.record(event.SessionID)
	}

	return found
}

func (l *loop) deskStartInProgress(found store.Session) bool {
	for _, queued := range l.desks.starts {
		if slices.ContainsFunc(queued, func(event attached.Event) bool {
			record := l.deskRecord(event)

			return record != nil && record.ID == found.ID
		}) {
			return true
		}
	}

	return false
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

	title, _ := deskTitle(event)

	err = l.sends.CreateTopic(chatID, title, func(threadID int64, err error) {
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
		l.sendNotice(desk.topic, deskFollowedText)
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
	title, fallback := deskTitle(event)

	l.state.Sessions = append(l.state.Sessions, store.Session{
		ID: event.Key, Folder: event.Folder, ChatID: chatID, ThreadID: threadID,
		TopicName: title, Status: store.StatusOpen, StartedAt: time.Now(),
		EndedAt: time.Time{}, ProcessID: event.ProcessID, ProgressMessageID: 0, Prompted: false,
		Desk: true, ConversationID: "", StartID: "",
		FreshConversation: false, WorkFolder: "", OwnerNamed: false,
		StatusLine: store.StatusLine{
			MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
		},
	})

	l.desks.relist(event.Key)

	desk := l.followAtDesk(l.record(event.Key), event)
	desk.placeholder = fallback

	return desk
}

func (l *loop) resumeDesk(found *store.Session, event attached.Event) *deskSession {
	if found.Status != store.StatusOpen || !found.Desk {
		l.reopenTopic(found.ChatID, found.ThreadID)
	}

	return l.followAtDesk(found, event)
}

func (l *loop) followAtDesk(found *store.Session, event attached.Event) *deskSession {
	found.ID = event.Key
	found.Desk = true
	applyConversation(found, event)

	applyStatus(found, store.StatusOpen, event.ProcessID)
	l.saveState()

	desk := newDeskSession(*found)
	if l.openings.take(desk.topic) {
		desk.seenName = cleanTopicName(event.Name)
	}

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

	l.setTopicName(desk.topic, name)
}

func (l *loop) deskPrompt(
	ctx context.Context, desk *deskSession, text string, notice attached.Notice,
) {
	if notice.Line != "" && desk.turn != nil {
		l.sendPromptNotice(desk.topic, notice)
		desk.changed = time.Now()

		return
	}

	l.closeDeskRequests(desk, endAtDesk)

	var taken handedText

	posted := false

	if notice.Line == "" && text != "" {
		var handed bool

		taken, handed = l.takeHanded(desk, text)
		posted = !handed
	}

	l.endDeskTurn(desk, bot.ProgressStopped)

	switch {
	case notice.Line != "":
		l.sendPromptNotice(desk.topic, notice)
	case posted:
		l.postPrompt(ctx, desk, text)
	}

	desk.openTurn()
	desk.turn.origin = taken.origin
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

func (l *loop) sendPromptNotice(target topicKey, notice attached.Notice) {
	err := l.sends.SendFolded(target.chatID, target.threadID, notice.Line, notice.Detail)
	if err != nil {
		l.reportf("Cannot send a message: %v", err)
	}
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
			l.sendNotice(desk.topic, deskPromptLabel+":\n"+strings.Join(parts[index:], "\n"))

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

func (l *loop) deskCompaction(desk *deskSession, step attached.Step) {
	if !desk.working() {
		return
	}

	l.deskStep(desk, step)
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

func (l *loop) deskAnswer(ctx context.Context, desk *deskSession, text string) {
	l.closeDeskRequests(desk, endAtDesk)

	l.forgetEnteredHanded(desk)

	if !desk.working() && !desk.ignoresListedBusy {
		desk.ignoresListedBusy = true

		return
	}

	desk.waiting = false
	desk.changed = time.Now()

	l.sendAnswer(ctx, desk.topic, desk.turn, text)

	l.endDeskTurn(desk, bot.ProgressDone)
}

func (l *loop) endDeskTurn(desk *deskSession, state bot.ProgressState) {
	current := desk.turn
	desk.turn = nil
	desk.busy = false
	desk.ignoresListedBusy = true

	l.settleProgress(desk.key, desk.topic, current, state)
}

func (l *loop) forgetDesk(desk *deskSession) {
	delete(l.desks.clearing, desk)
	l.dropCommandListings(desk)
	delete(l.desks.sessions, desk.key)
}

func (l *loop) forgetDesks(match func(topicKey) bool) {
	for _, desk := range l.desks.sessions {
		if match(desk.topic) {
			l.forgetDesk(desk)
		}
	}
}

func (l *loop) endDesk(desk *deskSession) {
	l.endHanded(desk)
	l.closeDeskRequests(desk, endSession)
	l.endDeskTurn(desk, bot.ProgressStopped)

	l.forgetDesk(desk)

	l.setStatus(desk.key, store.StatusEnded)

	found := l.record(desk.key)
	if found != nil {
		l.sendNotice(
			desk.topic,
			deskEndNoticeText+deletionSentence(*found, l.settings.inUse)+writeToContinueText,
		)
	}

	l.closeTopic(desk.topic.chatID, desk.topic.threadID)
}

func (l *loop) sweepDesks(ctx context.Context) {
	for _, desk := range slices.Collect(maps.Values(l.desks.sessions)) {
		found := l.record(desk.key)
		if found != nil && found.ProcessID != 0 &&
			!l.options.DeskAlive(ctx, found.ProcessID, found.ID) && !l.useToleratedMiss(desk) {
			l.endDesk(desk)
		}
	}
}

func (l *loop) releaseDesks() {
	l.closeAllDeskRequests(endStopped)

	for _, desk := range l.desks.sessions {
		l.endHanded(desk)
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
