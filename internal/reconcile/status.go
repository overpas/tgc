package reconcile

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	commandStatus     = "status"
	unknownStatusText = "The status of this session is not known yet."
)

type statusMessage struct {
	sent    *bot.StatusMessage
	pinning bool
}

type statusTracker struct {
	messages map[topicKey]*statusMessage
	mutex    sync.Mutex
	results  []func()
}

func newStatusTracker() *statusTracker {
	return &statusTracker{messages: map[topicKey]*statusMessage{}, mutex: sync.Mutex{}, results: nil}
}

func (t *statusTracker) add(result func()) {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	t.results = append(t.results, result)
}

func (t *statusTracker) take() []func() {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	taken := t.results
	t.results = nil

	return taken
}

func mergedStatusLine(line store.StatusLine, labels owned.SettingLabels) store.StatusLine {
	if labels.Model != "" {
		line.Model, line.Effort = labels.Model, labels.Effort
	}

	if labels.Mode != "" {
		line.Mode = labels.Mode
	}

	return line
}

func statusText(line store.StatusLine) string {
	values := []string{line.Model, line.Effort, line.Mode, line.Branch}

	return strings.Join(slices.DeleteFunc(values, func(value string) bool {
		return value == ""
	}), separator)
}

func (l *loop) statusFolder(found store.Session) string {
	if found.ProcessID != 0 {
		record, ok := owned.ReadLiveRecord(l.options.Home, found.ProcessID)
		if ok && record.Cwd != "" {
			return record.Cwd
		}
	}

	return found.RunFolder()
}

func (l *loop) refreshStatusLine(topic topicKey) {
	found := l.recordAt(topic)
	if found == nil {
		return
	}

	if live := l.live[topic]; live != nil {
		l.updateStatusLine(found, live.session.SettingLabels())

		return
	}

	if l.desks.sessions[found.ID] != nil {
		unchanged := owned.SettingLabels{Model: "", Effort: "", Mode: ""}
		l.updateStatusLine(found, unchanged)
	}
}

func (l *loop) refreshStatusLines() {
	for topic := range l.live {
		l.refreshStatusLine(topic)
	}

	for _, desk := range l.desks.sessions {
		l.refreshStatusLine(desk.topic)
	}
}

func (l *loop) deskStatusLine(desk *deskSession, labels owned.SettingLabels) {
	found := l.record(desk.key)
	if found == nil || mergedStatusLine(found.StatusLine, labels) == found.StatusLine {
		return
	}

	l.updateStatusLine(found, labels)
}

func (l *loop) updateStatusLine(found *store.Session, labels owned.SettingLabels) {
	line := mergedStatusLine(found.StatusLine, labels)
	line.Branch = owned.BranchOf(l.statusFolder(*found))

	if line != found.StatusLine {
		found.StatusLine = line

		l.saveState()
	}

	l.pinStatusLine(found)
	l.showStatusLine(found)
}

func (l *loop) showStatusLine(found *store.Session) {
	line := found.StatusLine

	text := statusText(line)
	if text == "" {
		return
	}

	l.sends.UpdateStatus(l.statusMessageOf(found).sent, text)
}

func (l *loop) statusMessageOf(found *store.Session) *statusMessage {
	topic := topicKey{chatID: found.ChatID, threadID: found.ThreadID}
	if message := l.statuses.messages[topic]; message != nil {
		return message
	}

	message := &statusMessage{sent: nil, pinning: false}
	message.sent = bot.NewStatusMessage(
		topic.chatID, topic.threadID, found.StatusLine.MessageID, found.StatusLine.ShownText,
		func(delivered int64, text string) {
			l.statuses.add(func() { l.applyStatusDelivery(topic, message, delivered, text) })
			l.post(l.applyStatusResults)
		},
	)
	l.statuses.messages[topic] = message

	return message
}

func (l *loop) applyStatusResults() {
	for _, result := range l.statuses.take() {
		result()
	}
}

func (l *loop) applyStatusDelivery(
	topic topicKey, message *statusMessage, messageID int64, text string,
) {
	found := l.recordAt(topic)
	if found == nil || l.statuses.messages[topic] != message {
		return
	}

	found.StatusLine.MessageID = messageID
	found.StatusLine.ShownText = text

	l.saveState()
	l.pinStatusLine(found)
}

func (l *loop) pinStatusLine(found *store.Session) {
	line := found.StatusLine
	if line.MessageID == 0 || line.PinRequested {
		return
	}

	message := l.statusMessageOf(found)
	if message.pinning {
		return
	}

	topic := topicKey{chatID: found.ChatID, threadID: found.ThreadID}

	err := l.sends.PinMessage(topic.chatID, topic.threadID, line.MessageID, func(err error) {
		dropped := errors.Is(err, context.Canceled)

		l.statuses.add(func() { l.applyPinResult(topic, message, dropped) })
		l.post(l.applyStatusResults)
	})
	if err != nil {
		l.reportf("Cannot pin the status message: %v", err)

		return
	}

	message.pinning = true
}

func (l *loop) applyPinResult(topic topicKey, message *statusMessage, dropped bool) {
	found := l.recordAt(topic)
	if found == nil || l.statuses.messages[topic] != message || dropped {
		return
	}

	message.pinning = false
	found.StatusLine.PinRequested = true

	l.saveState()
}

func (l *loop) removePinLine(line bot.PinLine) {
	ownPin := slices.ContainsFunc(l.state.Sessions, func(found store.Session) bool {
		return found.ChatID == line.ChatID && found.StatusLine.MessageID == line.PinnedID
	})
	if !ownPin {
		return
	}

	err := l.sends.DeleteMessage(line.ChatID, line.MessageID)
	if err != nil {
		l.reportf("Cannot delete the line of a pin: %v", err)
	}
}

func (l *loop) handleStatusCommand(command string, topic topicKey) bool {
	if command != commandStatus || topic.chatID == l.mainChat() || l.recordAt(topic) == nil {
		return false
	}

	l.refreshStatusLine(topic)

	text := statusText(l.recordAt(topic).StatusLine)
	if text == "" {
		text = unknownStatusText
	}

	l.sendNotice(topic, text)

	return true
}
