package bot

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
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
	errEmptyText   = errors.New("the message has no text")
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

type outcome struct {
	messageID int64
	err       error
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
	result    chan outcome
}

func newItem(chatID, threadID int64, parts []string, level int) *item {
	return &item{
		chatID: chatID, threadID: threadID, messageID: 0, parts: parts, formatted: false,
		rows: nil, level: level, progress: nil, next: 0, sending: false, result: nil,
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

func (c *chatQueue) readyAt(next *item, now time.Time, flushing bool) time.Time {
	ready := c.pausedUntil

	if flushing {
		return ready
	}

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

type Messenger struct {
	sender    sender
	clock     clock
	mutex     sync.Mutex
	chats     map[int64]*chatQueue
	order     []int64
	closed    bool
	wake      chan struct{}
	closing   chan struct{}
	closeOnce sync.Once
}

func NewMessenger(client *Client) *Messenger {
	return newMessenger(client, systemClock{})
}

func newMessenger(send sender, timeSource clock) *Messenger {
	return &Messenger{
		sender: send, clock: timeSource, mutex: sync.Mutex{}, chats: map[int64]*chatQueue{},
		order: nil, closed: false, wake: make(chan struct{}, 1), closing: make(chan struct{}),
		closeOnce: sync.Once{},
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

func (m *Messenger) Send(ctx context.Context, message Outgoing) (int64, error) {
	level := levelMessage
	if message.Urgent {
		level = levelPermission
	}

	parts := split(message.Text)
	if message.Markdown {
		parts = markdownParts(message.Text)
	}

	if len(parts) == 0 {
		return 0, errEmptyText
	}

	queued := newItem(message.ChatID, message.ThreadID, parts, level)
	queued.formatted = message.Markdown
	queued.rows = message.Rows

	return m.await(ctx, queued)
}

func (m *Messenger) Edit(ctx context.Context, chatID, messageID int64, text string) error {
	queued := newItem(chatID, 0, []string{text}, levelMessage)
	queued.messageID = messageID

	_, err := m.await(ctx, queued)

	return err
}

func (m *Messenger) Update(progress *Progress, markup string, final bool) {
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

func (m *Messenger) Close() {
	m.mutex.Lock()
	m.closed = true
	m.mutex.Unlock()

	m.closeOnce.Do(func() { close(m.closing) })
}

func (m *Messenger) Run(ctx context.Context) {
	for {
		wait := m.process(ctx, false)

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

func (m *Messenger) await(ctx context.Context, queued *item) (int64, error) {
	queued.result = make(chan outcome, 1)

	err := m.enqueue(queued)
	if err != nil {
		return 0, err
	}

	select {
	case done := <-queued.result:
		return done.messageID, done.err
	case <-ctx.Done():
		return 0, fmt.Errorf("wait to send a message: %w", ctx.Err())
	}
}

func (m *Messenger) enqueue(queued *item) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	if m.closed {
		return errQueueClosed
	}

	m.add(queued)

	return nil
}

func (m *Messenger) add(queued *item) {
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

func (m *Messenger) flush(ctx context.Context) {
	m.mutex.Lock()

	for _, chat := range m.chats {
		for _, dropped := range chat.lists[levelProgress] {
			dropped.progress.pending = nil
		}

		chat.lists[levelProgress] = nil
	}

	m.mutex.Unlock()

	for {
		wait := m.process(ctx, true)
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

func (m *Messenger) abort(err error) {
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

func (m *Messenger) process(ctx context.Context, flushing bool) time.Duration {
	for {
		now := m.clock.Now()

		m.mutex.Lock()
		chat, next, wait := m.pick(now, flushing)

		if next == nil {
			m.mutex.Unlock()

			return wait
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

func (m *Messenger) pick(now time.Time, flushing bool) (*chatQueue, *item, time.Duration) {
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

				ready := chat.readyAt(queued, now, flushing)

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

func (m *Messenger) settle(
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

func (m *Messenger) finish(chat *chatQueue, done *item, messageID int64, err error) {
	chat.remove(done)

	if done.result != nil {
		done.result <- outcome{messageID: messageID, err: err}
	}
}
