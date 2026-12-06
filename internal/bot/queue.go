package bot

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	levelPermission = iota
	levelMessage
	levelProgress
	levelCount
)

const (
	windowSize      = 20
	windowSpan      = time.Minute
	progressReserve = 5
	progressGap     = 3 * time.Second
)

var (
	errQueueClosed = errors.New("tgc stops and sends no more messages")
	errNotSent     = errors.New("the message to change was not sent")
	ErrNoText      = errors.New("the message has no text")
)

type clock interface {
	Now() time.Time
	After(wait time.Duration) <-chan time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time {
	return time.Now()
}

func (systemClock) After(wait time.Duration) <-chan time.Time {
	return time.After(wait)
}

type sender interface {
	deliver(ctx context.Context, item delivery, policy retryPolicy) (int64, error)
}

type Receipt struct {
	id atomic.Int64
}

func (r *Receipt) ID() int64 {
	return r.id.Load()
}

type item struct {
	chatID    int64
	threadID  int64
	messageID int64
	parts     []string
	formatted bool
	rows      [][]Button
	level     int
	progress  *Progress
	next      int
	sending   bool
	receipt   *Receipt
	editOf    *Receipt
}

func newItem(chatID, threadID int64, parts []string, level int) *item {
	return &item{
		chatID: chatID, threadID: threadID, messageID: 0, parts: parts, formatted: false,
		rows: nil, level: level, progress: nil, next: 0, sending: false, receipt: nil, editOf: nil,
	}
}

func (i *item) delivery() delivery {
	last := i.next == len(i.parts)-1
	next := delivery{
		chatID: i.chatID, threadID: i.threadID, messageID: i.messageID, text: i.parts[i.next],
		formatted: i.formatted, silent: i.next > 0, rows: nil,
	}

	if last {
		next.rows = i.rows
	}

	if i.progress != nil {
		next.messageID = i.progress.messageID
		next.silent = true
	}

	return next
}

type Progress struct {
	chatID    int64
	threadID  int64
	messageID int64
	failed    bool
	lastCall  time.Time
	pending   *item
}

func NewProgress(chatID, threadID int64) *Progress {
	return &Progress{
		chatID: chatID, threadID: threadID, messageID: 0, failed: false,
		lastCall: time.Time{}, pending: nil,
	}
}

type chatQueue struct {
	calls       []time.Time
	pausedUntil time.Time
	lists       [levelCount][]*item
}

func (c *chatQueue) windowReady(limit int, now time.Time) time.Time {
	c.calls = slices.DeleteFunc(c.calls, func(call time.Time) bool {
		return !call.Add(windowSpan).After(now)
	})

	if len(c.calls) < limit {
		return time.Time{}
	}

	return c.calls[len(c.calls)-limit].Add(windowSpan)
}

func (c *chatQueue) readyAt(next *item, now time.Time) time.Time {
	ready := c.pausedUntil

	limit := windowSize
	if next.level == levelProgress {
		limit -= progressReserve
		ready = later(ready, next.progress.lastCall.Add(progressGap))
	}

	return later(ready, c.windowReady(limit, now))
}

func (c *chatQueue) remove(gone *item) {
	c.lists[gone.level] = slices.DeleteFunc(c.lists[gone.level], func(other *item) bool {
		return other == gone
	})
}

func later(first, second time.Time) time.Time {
	if second.After(first) {
		return second
	}

	return first
}

type SendQueue struct {
	sender    sender
	clock     clock
	mutex     sync.Mutex
	chats     map[int64]*chatQueue
	order     []int64
	closed    bool
	wake      chan struct{}
	closing   chan struct{}
	closeOnce sync.Once
	report    func(error)
}

func NewSendQueue(client *Client, report func(error)) *SendQueue {
	return newSendQueue(client, systemClock{}, report)
}

func newSendQueue(send sender, timeSource clock, report func(error)) *SendQueue {
	return &SendQueue{
		sender: send, clock: timeSource, mutex: sync.Mutex{}, chats: map[int64]*chatQueue{},
		order: nil, closed: false, wake: make(chan struct{}, 1), closing: make(chan struct{}),
		closeOnce: sync.Once{}, report: report,
	}
}

type Outgoing struct {
	ChatID   int64
	ThreadID int64
	Text     string
	Markdown bool
	Urgent   bool
	Rows     [][]Button
}

func (m *SendQueue) Send(message Outgoing) (*Receipt, error) {
	level := levelMessage
	if message.Urgent {
		level = levelPermission
	}

	parts := split(message.Text)
	if message.Markdown {
		parts = markdownParts(message.Text)
	}

	if len(parts) == 0 {
		return nil, ErrNoText
	}

	queued := newItem(message.ChatID, message.ThreadID, parts, level)
	queued.formatted = message.Markdown
	queued.rows = message.Rows
	queued.receipt = &Receipt{id: atomic.Int64{}}

	return queued.receipt, m.enqueue(queued)
}

func (m *SendQueue) Edit(chatID int64, target *Receipt, text string) error {
	queued := newItem(chatID, 0, []string{text}, levelMessage)
	queued.editOf = target

	return m.enqueue(queued)
}

func (m *SendQueue) Update(progress *Progress, markup string, final bool) {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	if m.closed || progress.failed {
		return
	}

	urgent := final || progress.messageID == 0

	if waiting := progress.pending; waiting != nil {
		waiting.parts[0] = markup

		if urgent && waiting.level == levelProgress {
			m.chats[waiting.chatID].remove(waiting)
			waiting.level = levelMessage
			m.add(waiting)
		}

		return
	}

	level := levelProgress
	if urgent {
		level = levelMessage
	}

	queued := newItem(progress.chatID, progress.threadID, []string{markup}, level)
	queued.formatted = true
	queued.progress = progress
	progress.pending = queued

	m.add(queued)
}

func (m *SendQueue) Close() {
	m.mutex.Lock()
	m.closed = true
	m.mutex.Unlock()

	m.closeOnce.Do(func() { close(m.closing) })
}

func (m *SendQueue) Run(ctx context.Context) {
	for {
		wait := m.process(ctx)

		var timer <-chan time.Time
		if wait > 0 {
			timer = m.clock.After(wait)
		}

		select {
		case <-m.wake:
		case <-timer:
		case <-m.closing:
			m.flush(ctx)

			return
		case <-ctx.Done():
			m.abort(ctx.Err())

			return
		}
	}
}

func (m *SendQueue) enqueue(queued *item) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	if m.closed {
		return errQueueClosed
	}

	m.add(queued)

	return nil
}

func (m *SendQueue) add(queued *item) {
	chat, found := m.chats[queued.chatID]
	if !found {
		chat = &chatQueue{calls: nil, pausedUntil: time.Time{}, lists: [levelCount][]*item{}}
		m.chats[queued.chatID] = chat
		m.order = append(m.order, queued.chatID)
	}

	chat.lists[queued.level] = append(chat.lists[queued.level], queued)

	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *SendQueue) flush(ctx context.Context) {
	m.mutex.Lock()

	for _, chat := range m.chats {
		for _, dropped := range chat.lists[levelProgress] {
			dropped.progress.pending = nil
		}

		chat.lists[levelProgress] = nil
	}

	m.mutex.Unlock()

	for {
		wait := m.process(ctx)
		if wait <= 0 {
			return
		}

		select {
		case <-m.clock.After(wait):
		case <-ctx.Done():
			m.abort(ctx.Err())

			return
		}
	}
}

func (m *SendQueue) abort(err error) {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	for _, chat := range m.chats {
		for level := range chat.lists {
			for _, queued := range slices.Clone(chat.lists[level]) {
				m.finish(chat, queued, 0, err)
			}
		}
	}
}

func (m *SendQueue) process(ctx context.Context) time.Duration {
	for {
		now := m.clock.Now()

		m.mutex.Lock()
		chat, next, wait := m.pick(now)

		if next == nil {
			m.mutex.Unlock()

			return wait
		}

		if next.editOf != nil {
			next.messageID = next.editOf.ID()

			if next.messageID == 0 {
				m.finish(chat, next, 0, errNotSent)
				m.mutex.Unlock()

				continue
			}
		}

		next.sending = true

		if next.progress != nil && next.progress.pending == next {
			next.progress.pending = nil
		}

		request := next.delivery()
		m.mutex.Unlock()

		messageID, err := m.sender.deliver(ctx, request, retryQueued)

		m.mutex.Lock()
		m.settle(chat, next, messageID, err, now)
		m.mutex.Unlock()
	}
}

func (m *SendQueue) pick(now time.Time) (*chatQueue, *item, time.Duration) {
	var bestChat *chatQueue

	var best *item

	var soonest time.Time

	for _, chatID := range m.order {
		chat := m.chats[chatID]

		for level := range chat.lists {
			for _, queued := range slices.Clone(chat.lists[level]) {
				if queued.sending {
					continue
				}

				if queued.progress != nil && queued.progress.failed {
					queued.progress.pending = nil
					chat.remove(queued)

					continue
				}

				ready := chat.readyAt(queued, now)

				switch {
				case !ready.After(now):
					if best == nil || queued.level < best.level {
						bestChat, best = chat, queued
					}
				case soonest.IsZero() || ready.Before(soonest):
					soonest = ready
				}
			}
		}
	}

	if best != nil || soonest.IsZero() {
		return bestChat, best, 0
	}

	return nil, nil, soonest.Sub(now)
}

func (m *SendQueue) settle(
	chat *chatQueue, done *item, messageID int64, err error, now time.Time,
) {
	done.sending = false

	if waiting, limited := errors.AsType[*tooManyError](err); limited {
		chat.pausedUntil = now.Add(waiting.wait)

		if done.progress != nil && done.progress.pending != nil {
			chat.remove(done)
		} else if done.progress != nil {
			done.progress.pending = done
		}

		return
	}

	chat.calls = append(chat.calls, now)

	if done.progress != nil {
		done.progress.lastCall = now
	}

	if err != nil {
		if done.progress != nil {
			done.progress.failed = true
		}

		m.finish(chat, done, 0, err)

		return
	}

	done.next++

	if done.progress != nil && done.progress.messageID == 0 {
		done.progress.messageID = messageID
	}

	if done.next == len(done.parts) {
		m.finish(chat, done, messageID, nil)
	}
}

func (m *SendQueue) finish(chat *chatQueue, done *item, messageID int64, err error) {
	chat.remove(done)

	if err != nil {
		m.report(err)

		return
	}

	if done.receipt != nil {
		done.receipt.id.Store(messageID)
	}
}
