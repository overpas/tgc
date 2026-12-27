package reconcile

import (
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
	progress *bot.Progress
	waiting  string
}

type statusDelivery struct {
	topic     topicKey
	message   *statusMessage
	messageID int64
	text      string
}

type statusTracker struct {
	topics    map[topicKey]*statusMessage
	mutex     sync.Mutex
	delivered []statusDelivery
}

func newStatusTracker() *statusTracker {
	return &statusTracker{
		topics: map[topicKey]*statusMessage{}, mutex: sync.Mutex{}, delivered: nil,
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

func statusLineOf(found store.Session) store.StatusLine {
	if found.StatusLine != nil {
		return *found.StatusLine
	}

	return store.StatusLine{
		MessageID: 0, PinRequested: false, Text: "", Model: "", Effort: "", Mode: "", Branch: "",
	}
}

func mergedStatus(line store.StatusLine, status *owned.Status) store.StatusLine {
	if status == nil {
		return line
	}

	if status.Model != "" {
		line.Model, line.Effort = status.Model, status.Effort
	}

	if status.Mode != "" {
		line.Mode = status.Mode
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

func (l *loop) refreshStatus(topic topicKey) {
	found := l.recordAt(topic)
	if found == nil {
		return
	}

	if live := l.live[topic]; live != nil {
		status := live.session.Status()
		l.updateStatus(found, &status, live.session.ProcessID())

		return
	}

	if l.desks.sessions[found.ID] != nil {
		l.updateStatus(found, nil, found.ProcessID)
	}
}

func (l *loop) refreshStatuses() {
	for topic := range l.live {
		l.refreshStatus(topic)
	}

	for _, desk := range l.desks.sessions {
		l.refreshStatus(desk.topic)
	}
}

func (l *loop) deskStatus(desk *deskSession, status *owned.Status) {
	found := l.record(desk.key)
	if found == nil || mergedStatus(statusLineOf(*found), status) == statusLineOf(*found) {
		return
	}

	l.updateStatus(found, status, found.ProcessID)
}

func (l *loop) updateStatus(found *store.Session, status *owned.Status, processID int) {
	before := statusLineOf(*found)
	line := mergedStatus(before, status)
	line.Branch = owned.BranchOf(l.statusFolder(*found, processID))

	if line != before {
		found.StatusLine = &line

		l.saveState()
	}

	l.pinStatus(found)
	l.showStatus(topicKey{chatID: found.ChatID, threadID: found.ThreadID}, line)
}

func (l *loop) showStatus(topic topicKey, line store.StatusLine) {
	text := statusText(line)
	if text == "" {
		return
	}

	message := l.statuses.topics[topic]
	if message == nil {
		message = l.newStatusMessage(topic, line.MessageID)
	}

	expected := message.waiting
	if expected == "" {
		expected = line.Text
	}

	if text == expected {
		return
	}

	message.waiting = text

	l.sends.UpdateStatus(message.progress, text)
}

func (l *loop) newStatusMessage(topic topicKey, messageID int64) *statusMessage {
	message := &statusMessage{progress: nil, waiting: ""}
	message.progress = bot.NewStatusMessage(
		topic.chatID, topic.threadID, messageID,
		func(delivered int64, text string) {
			l.statuses.add(statusDelivery{
				topic: topic, message: message, messageID: delivered, text: text,
			})
			l.post(l.applyStatusDeliveries)
		},
	)
	l.statuses.topics[topic] = message

	return message
}

func (l *loop) applyStatusDeliveries() {
	for _, delivery := range l.statuses.take() {
		l.applyStatusDelivery(delivery)
	}
}

func (l *loop) applyStatusDelivery(delivery statusDelivery) {
	found := l.recordAt(delivery.topic)
	if found == nil || l.statuses.topics[delivery.topic] != delivery.message {
		return
	}

	line := statusLineOf(*found)
	line.MessageID, line.Text = delivery.messageID, delivery.text
	found.StatusLine = &line

	if delivery.message.waiting == delivery.text {
		delivery.message.waiting = ""
	}

	l.saveState()
	l.pinStatus(found)
}

func (l *loop) pinStatus(found *store.Session) {
	line := statusLineOf(*found)
	if line.MessageID == 0 || line.PinRequested {
		return
	}

	err := l.sends.PinMessage(found.ChatID, found.ThreadID, line.MessageID)
	if err != nil {
		l.reportf("Cannot pin the status message: %v", err)

		return
	}

	line.PinRequested = true
	found.StatusLine = &line

	l.saveState()
}

func (l *loop) removePinLine(line bot.PinLine) {
	ownPin := slices.ContainsFunc(l.state.Sessions, func(found store.Session) bool {
		return found.ChatID == line.ChatID && found.StatusLine != nil &&
			found.StatusLine.MessageID == line.PinnedID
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

	l.refreshStatus(topic)

	text := statusText(statusLineOf(*l.recordAt(topic)))
	if text == "" {
		text = unknownStatusText
	}

	l.sendNotice(topic, text)

	return true
}
