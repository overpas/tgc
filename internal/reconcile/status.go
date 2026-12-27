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
	waiting string
	pinning bool
}

type statusDelivery struct {
	topic     topicKey
	message   *statusMessage
	messageID int64
	text      string
}

type pinResult struct {
	topic   topicKey
	message *statusMessage
	dropped bool
}

type statusTracker struct {
	messages  map[topicKey]*statusMessage
	mutex     sync.Mutex
	delivered []statusDelivery
	pinned    []pinResult
}

func newStatusTracker() *statusTracker {
	return &statusTracker{
		messages: map[topicKey]*statusMessage{}, mutex: sync.Mutex{}, delivered: nil, pinned: nil,
	}
}

func (t *statusTracker) add(delivery statusDelivery) {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	t.delivered = append(t.delivered, delivery)
}

func (t *statusTracker) take() []statusDelivery {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	taken := t.delivered
	t.delivered = nil

	return taken
}

func (t *statusTracker) addPin(result pinResult) {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	t.pinned = append(t.pinned, result)
}

func (t *statusTracker) takePins() []pinResult {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	taken := t.pinned
	t.pinned = nil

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

func (l *loop) statusFolder(found store.Session, processID int) string {
	if processID != 0 {
		record, ok := owned.ReadLiveRecord(l.options.Home, processID)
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
		l.updateStatusLine(found, live.session.SettingLabels(), live.session.ProcessID())

		return
	}

	if l.desks.sessions[found.ID] != nil {
		unchanged := owned.SettingLabels{Model: "", Effort: "", Mode: ""}
		l.updateStatusLine(found, unchanged, found.ProcessID)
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

	l.updateStatusLine(found, labels, found.ProcessID)
}

func (l *loop) updateStatusLine(
	found *store.Session, labels owned.SettingLabels, processID int,
) {
	line := mergedStatusLine(found.StatusLine, labels)
	line.Branch = owned.BranchOf(l.statusFolder(*found, processID))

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

	message := l.statusMessageOf(found)

	expected := message.waiting
	if expected == "" {
		expected = line.ShownText
	}

	if text == expected {
		return
	}

	message.waiting = text

	if !l.sends.UpdateStatus(message.sent, text) {
		message.waiting = ""
	}
}

func (l *loop) statusMessageOf(found *store.Session) *statusMessage {
	topic := topicKey{chatID: found.ChatID, threadID: found.ThreadID}
	if message := l.statuses.messages[topic]; message != nil {
		return message
	}

	message := &statusMessage{sent: nil, waiting: "", pinning: false}
	message.sent = bot.NewStatusMessage(
		topic.chatID, topic.threadID, found.StatusLine.MessageID, found.StatusLine.ShownText,
		func(delivered int64, text string) {
			l.statuses.add(statusDelivery{
				topic: topic, message: message, messageID: delivered, text: text,
			})
			l.post(l.applyStatusDeliveries)
		},
	)
	l.statuses.messages[topic] = message

	return message
}

func (l *loop) applyStatusDeliveries() {
	for _, delivery := range l.statuses.take() {
		l.applyStatusDelivery(delivery)
	}

	for _, result := range l.statuses.takePins() {
		l.applyPinResult(result)
	}
}

func (l *loop) applyStatusDelivery(delivery statusDelivery) {
	found := l.recordAt(delivery.topic)
	if found == nil || l.statuses.messages[delivery.topic] != delivery.message {
		return
	}

	found.StatusLine.MessageID = delivery.messageID
	found.StatusLine.ShownText = delivery.text

	if delivery.message.waiting == delivery.text {
		delivery.message.waiting = ""
	}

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
		l.statuses.addPin(pinResult{
			topic: topic, message: message, dropped: errors.Is(err, context.Canceled),
		})
		l.post(l.applyStatusDeliveries)
	})
	if err != nil {
		l.reportf("Cannot pin the status message: %v", err)

		return
	}

	message.pinning = true
}

func (l *loop) applyPinResult(result pinResult) {
	found := l.recordAt(result.topic)
	if found == nil || l.statuses.messages[result.topic] != result.message || result.dropped {
		return
	}

	result.message.pinning = false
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
