package bot

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	levelPermission = iota
	levelMessage
	levelProgress
	levelProbe
	levelCount
)

const (
	windowSize      = 20
	windowSpan      = time.Minute
	progressReserve = 5
	progressGap     = 3 * time.Second
)

var (
	errQueueClosed     = errors.New("tgc stops and sends no more messages")
	errNotSent         = errors.New("the message to change was not sent")
	errRevisionTooLong = errors.New("the text is too long for one message")
	ErrNoText          = errors.New("the message has no text")
	errTooSlow         = errors.New("the upload took too long")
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
	deliver(ctx context.Context, item delivery) (int64, error)
	closeTopic(ctx context.Context, chatID, threadID int64) error
	reopenTopic(ctx context.Context, chatID, threadID int64) error
	renameTopic(ctx context.Context, chatID, threadID int64, name string) error
	deleteTopic(ctx context.Context, chatID, threadID int64) error
	upload(ctx context.Context, chatID, threadID int64, file outgoingFile) (int64, error)
	probeTopic(ctx context.Context, chatID, threadID int64) error
	createTopic(ctx context.Context, chatID int64, name string) (int64, error)
	messageChanger
}

type messageChanger interface {
	react(ctx context.Context, chatID, messageID int64, emoji string) error
	clearButtons(ctx context.Context, chatID, messageID int64) error
	pin(ctx context.Context, chatID, messageID int64) error
	deleteMessage(ctx context.Context, chatID, messageID int64) error
}

type itemKind int

const (
	kindMessage itemKind = iota
	kindCloseTopic
	kindReopenTopic
	kindRenameTopic
	kindDeleteTopic
	kindProbeTopic
	kindCreateTopic
	kindFile
	kindReaction
	kindClearButtons
	kindPin
	kindDeleteMessage
)

type Receipt struct {
	chatID     int64
	threadID   int64
	id         atomic.Int64
	lastPart   string
	lastBlocks []block
	format     TextFormat
}

func (r *Receipt) Sent() bool {
	return r.messageID() != 0
}

func (r *Receipt) noted(note string) string {
	return fitWithNote(r.lastPart, r.lastBlocks, note, r.format)
}

func (r *Receipt) messageID() int64 {
	return r.id.Load()
}

type item struct {
	chatID    int64
	threadID  int64
	parts     []string
	formatted bool
	rows      [][]Button
	level     int
	edited    *editedMessage
	next      int
	sending   bool
	receipt   *Receipt
	editOf    *Receipt
	replyTo   int64
	silent    bool
	kind      itemKind
	finished  func(error)
	created   func(threadID int64, err error)
	file      *outgoingFile
	deadline  time.Time
	messageID int64
}

func (i *item) topicCall() bool {
	switch i.kind {
	case kindMessage, kindFile, kindReaction, kindClearButtons, kindPin, kindDeleteMessage:
		return false
	case kindCloseTopic, kindReopenTopic, kindRenameTopic, kindDeleteTopic, kindProbeTopic,
		kindCreateTopic:
	}

	return true
}

func newItem(chatID, threadID int64, parts []string, level int) *item {
	return &item{
		chatID: chatID, threadID: threadID, parts: parts, formatted: false,
		rows: nil, level: level, edited: nil, next: 0, sending: false, receipt: nil, editOf: nil,
		replyTo: 0, silent: false, kind: kindMessage, finished: nil, created: nil, file: nil,
		deadline: time.Time{}, messageID: 0,
	}
}

func (i *item) target() int64 {
	switch {
	case i.editOf != nil:
		return i.editOf.messageID()
	case i.edited != nil:
		return i.edited.messageID
	}

	return 0
}

func (i *item) delivery() delivery {
	last := i.next == len(i.parts)-1
	next := delivery{
		chatID: i.chatID, threadID: i.threadID, messageID: i.target(), text: i.parts[i.next],
		formatted: i.formatted, silent: i.next > 0 || i.silent, replyTo: i.replyTo, rows: nil,
	}

	if last {
		next.rows = i.rows
	}

	if i.edited != nil {
		next.silent = true
	}

	return next
}

type editedMessage struct {
	chatID    int64
	threadID  int64
	messageID int64
	failed    bool
	sending   bool
	lastCall  time.Time
	pending   *item
	formatted bool
	shownText string
	delivered func(messageID int64, text string, first bool)
}

type Progress struct {
	editedMessage
}

type StatusMessage struct {
	editedMessage

	latestText string
}

func NewProgress(chatID, threadID int64, onSent func(messageID int64)) *Progress {
	return &Progress{
		chatID: chatID, threadID: threadID, messageID: 0, failed: false, sending: false,
		lastCall: time.Time{}, pending: nil, formatted: true, shownText: "",
		delivered: func(messageID int64, _ string, first bool) {
			if first && onSent != nil {
				onSent(messageID)
			}
		},
	}
}

func NewStatusMessage(
	chatID, threadID, messageID int64, shownText string,
	delivered func(messageID int64, text string),
) *StatusMessage {
	return &StatusMessage{
		latestText: shownText,
		chatID:     chatID, threadID: threadID, messageID: messageID, failed: false, sending: false,
		lastCall: time.Time{}, pending: nil, formatted: false, shownText: shownText,
		delivered: func(messageID int64, text string, _ bool) {
			delivered(messageID, text)
		},
	}
}

type chatQueue struct {
	calls       []time.Time
	pausedUntil time.Time
	uploading   map[int64]struct{}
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

func (c *chatQueue) held(queued *item) bool {
	if _, uploads := c.uploading[queued.threadID]; uploads {
		return true
	}

	if queued.editOf == nil || queued.editOf.messageID() != 0 {
		return false
	}

	_, uploads := c.uploading[queued.editOf.threadID]

	return uploads
}

func (c *chatQueue) busyUploading() bool {
	return len(c.uploading) > 0
}

func (c *chatQueue) beginUpload(next *item, now time.Time) {
	if c.uploading == nil {
		c.uploading = map[int64]struct{}{}
	}

	c.uploading[next.threadID] = struct{}{}
	c.calls = append(c.calls, now)

	c.remove(next)
}

func (c *chatQueue) endUpload(done *item) {
	delete(c.uploading, done.threadID)
}

func (c *chatQueue) putBackUpload(limited *item, started time.Time) {
	c.lists[limited.level] = slices.Insert(c.lists[limited.level], 0, limited)

	if index := slices.Index(c.calls, started); index >= 0 {
		c.calls = slices.Delete(c.calls, index, index+1)
	}
}

func (c *chatQueue) eligible(next *item) bool {
	switch {
	case next.sending:
		return false
	case next.kind == kindProbeTopic:
		return c.noneWaiting(levelPermission, levelMessage, levelProgress)
	case next.topicCall():
		return c.noneWaiting(levelPermission) && c.firstMessageOutsideUploads() == next
	}

	return true
}

func (c *chatQueue) firstMessageOutsideUploads() *item {
	for _, queued := range c.lists[levelMessage] {
		if !c.held(queued) {
			return queued
		}
	}

	return nil
}

func (c *chatQueue) noneWaiting(levels ...int) bool {
	return !slices.ContainsFunc(levels, func(level int) bool {
		return slices.ContainsFunc(c.lists[level], func(queued *item) bool {
			return !c.held(queued)
		})
	})
}

func (c *chatQueue) readyAt(next *item, now time.Time) time.Time {
	ready := c.pausedUntil

	if next.topicCall() {
		return ready
	}

	limit := windowSize

	if next.level == levelProgress {
		limit -= progressReserve
		ready = later(ready, next.edited.lastCall.Add(progressGap))
	}

	return later(ready, c.windowReady(limit, now))
}

func (c *chatQueue) remove(gone *item) {
	c.lists[gone.level] = slices.DeleteFunc(c.lists[gone.level], func(other *item) bool {
		return other == gone
	})
}

func (c *chatQueue) retry(limited *item) {
	switch {
	case limited.edited == nil:
	case limited.edited.pending == nil:
		limited.edited.pending = limited
	case limited.edited.messageID == 0:
		c.takePlace(limited, limited.edited.pending)
	default:
		c.remove(limited)
	}
}

func (c *chatQueue) takePlace(old, next *item) {
	c.remove(next)
	next.level = old.level
	c.lists[old.level][slices.Index(c.lists[old.level], old)] = next
}

func later(first, second time.Time) time.Time {
	if second.After(first) {
		return second
	}

	return first
}

type SendQueue struct {
	sender      sender
	clock       clock
	mutex       sync.Mutex
	chats       map[int64]*chatQueue
	order       []int64
	closed      bool
	wake        chan struct{}
	closing     chan struct{}
	closeOnce   sync.Once
	report      func(error)
	afterUnlock []func()
	uploads     sync.WaitGroup
	gone        func(chatID, threadID int64)
	chatGone    func(chatID int64)
}

func NewSendQueue(
	client *Client, report func(error), gone func(chatID, threadID int64),
	chatGone func(chatID int64),
) *SendQueue {
	return newSendQueue(client, systemClock{}, report, gone, chatGone)
}

func newSendQueue(
	send sender, timeSource clock, report func(error),
	gone func(chatID, threadID int64), chatGone func(chatID int64),
) *SendQueue {
	return &SendQueue{
		sender: send, clock: timeSource, mutex: sync.Mutex{}, chats: map[int64]*chatQueue{},
		order: nil, closed: false, wake: make(chan struct{}, 1), closing: make(chan struct{}),
		closeOnce: sync.Once{}, report: report, afterUnlock: nil, uploads: sync.WaitGroup{},
		gone: gone, chatGone: chatGone,
	}
}

type Outgoing struct {
	ChatID   int64
	ThreadID int64
	Text     string
	Format   TextFormat
	Urgent   bool
	Silent   bool
	ReplyTo  int64
	Rows     [][]Button
}

func (q *SendQueue) Send(message Outgoing) (*Receipt, error) {
	level := levelMessage
	if message.Urgent {
		level = levelPermission
	}

	var (
		parts    []string
		lastPart string
		blocks   []block
	)

	switch message.Format {
	case FormatNotice:
		bodies := splitNotice(message.Text)
		for _, body := range bodies {
			parts = append(parts, noticeHTML(body))
		}

		lastPart = lastOf(bodies)
	case FormatMarkdown:
		parts, blocks = markdownPartsAndLastBlocks(message.Text)
		lastPart = lastOf(parts)
	case FormatPlain:
		parts = SplitText(message.Text)
		lastPart = lastOf(parts)
	}

	if len(parts) == 0 {
		return nil, ErrNoText
	}

	queued := newItem(message.ChatID, message.ThreadID, parts, level)
	queued.formatted = message.Format.sendsHTML()
	queued.rows = message.Rows
	queued.silent = message.Silent
	queued.replyTo = message.ReplyTo
	queued.receipt = &Receipt{
		chatID: message.ChatID, threadID: message.ThreadID, id: atomic.Int64{}, lastPart: lastPart,
		lastBlocks: blocks, format: message.Format,
	}

	return queued.receipt, q.enqueue(queued)
}

func (q *SendQueue) SendFolded(chatID, threadID int64, line, detail string) error {
	queued := newItem(chatID, threadID, []string{foldedMarkup(line, detail)}, levelMessage)
	queued.formatted = true
	queued.silent = true

	return q.enqueue(queued)
}

func lastOf(parts []string) string {
	if len(parts) == 0 {
		return ""
	}

	return parts[len(parts)-1]
}

func (q *SendQueue) Note(target *Receipt, note string) error {
	queued := newItem(target.chatID, 0, []string{target.noted(note)}, levelPermission)
	queued.editOf = target
	queued.formatted = target.format.sendsHTML()

	return q.enqueue(queued)
}

func (q *SendQueue) EditMessage(chatID, messageID int64, text string) error {
	target := &Receipt{
		chatID: chatID, threadID: 0, id: atomic.Int64{}, lastPart: "", lastBlocks: nil,
		format: FormatPlain,
	}
	target.id.Store(messageID)

	queued := newItem(chatID, 0, []string{text}, levelMessage)
	queued.editOf = target

	return q.enqueue(queued)
}

type Revision struct {
	Text   string
	Rows   [][]Button
	Format TextFormat
}

func (q *SendQueue) Revise(target *Receipt, revision Revision) error {
	text, err := revisedText(revision)
	if err != nil {
		return err
	}

	queued := newItem(target.chatID, 0, []string{text}, levelPermission)
	queued.formatted = revision.Format.sendsHTML()
	queued.editOf = target
	queued.rows = revision.Rows

	return q.enqueue(queued)
}

func revisedText(revision Revision) (string, error) {
	switch revision.Format {
	case FormatNotice:
		return noticeHTML(revision.Text), nil
	case FormatMarkdown:
		parts, _ := markdownPartsAndLastBlocks(revision.Text)

		switch {
		case len(parts) > 1:
			return "", errRevisionTooLong
		case len(parts) == 1:
			return parts[0], nil
		}
	case FormatPlain:
	}

	return revision.Text, nil
}

func (q *SendQueue) CloseTopic(chatID, threadID int64) error {
	queued := newItem(chatID, threadID, nil, levelMessage)
	queued.kind = kindCloseTopic

	return q.enqueue(queued)
}

func (q *SendQueue) ReopenTopic(chatID, threadID int64) error {
	queued := newItem(chatID, threadID, nil, levelMessage)
	queued.kind = kindReopenTopic

	return q.enqueue(queued)
}

func (q *SendQueue) RenameTopic(chatID, threadID int64, name string, done func(error)) error {
	queued := newItem(chatID, threadID, []string{name}, levelMessage)
	queued.kind = kindRenameTopic
	queued.finished = done

	return q.enqueue(queued)
}

func (q *SendQueue) DeleteTopic(chatID, threadID int64, done func(error)) error {
	queued := newItem(chatID, threadID, nil, levelMessage)
	queued.kind = kindDeleteTopic
	queued.finished = done

	return q.enqueue(queued)
}

func (q *SendQueue) ProbeTopic(chatID, threadID int64, done func(error)) error {
	queued := newItem(chatID, threadID, nil, levelProbe)
	queued.kind = kindProbeTopic
	queued.finished = done

	return q.enqueue(queued)
}

func (q *SendQueue) CreateTopic(
	chatID int64, name string, done func(threadID int64, err error),
) error {
	queued := newItem(chatID, 0, []string{name}, levelMessage)
	queued.kind = kindCreateTopic
	queued.created = done

	return q.enqueue(queued)
}

func (q *SendQueue) SetReaction(chatID, messageID int64, emoji string) error {
	return q.enqueue(reactionItem(chatID, messageID, emoji))
}

func (q *SendQueue) ClearReaction(chatID, messageID int64) error {
	return q.enqueue(reactionItem(chatID, messageID, ""))
}

func reactionItem(chatID, messageID int64, emoji string) *item {
	queued := newItem(chatID, 0, []string{emoji}, levelMessage)
	queued.kind = kindReaction
	queued.messageID = messageID

	return queued
}

func (q *SendQueue) ClearButtons(chatID, messageID int64) error {
	queued := newItem(chatID, 0, []string{""}, levelMessage)
	queued.kind = kindClearButtons
	queued.messageID = messageID

	return q.enqueue(queued)
}

func (q *SendQueue) PinMessage(chatID, threadID, messageID int64, done func(error)) error {
	queued := newItem(chatID, threadID, nil, levelMessage)
	queued.kind = kindPin
	queued.messageID = messageID
	queued.finished = done

	return q.enqueue(queued)
}

func (q *SendQueue) DeleteMessage(chatID, messageID int64) error {
	queued := newItem(chatID, 0, nil, levelMessage)
	queued.kind = kindDeleteMessage
	queued.messageID = messageID

	return q.enqueue(queued)
}

func (q *SendQueue) SendFile(
	chatID, threadID int64, path, caption string, asPhoto bool, deadline time.Time, done func(error),
) error {
	kind := fileDocument
	if asPhoto {
		kind = filePhoto
	}

	file := outgoingFile{path: path, caption: caption, kind: kind}

	return q.enqueueFile(chatID, threadID, file, deadline, done)
}

func (q *SendQueue) SendVoice(
	chatID, threadID int64, path, caption string, deadline time.Time, done func(error),
) error {
	file := outgoingFile{path: path, caption: caption, kind: fileVoice}

	return q.enqueueFile(chatID, threadID, file, deadline, done)
}

func (q *SendQueue) Update(
	progress *Progress, markup string, state ProgressState, rows [][]Button,
) {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	q.update(&progress.editedMessage, markup, state.live(), rows)
}

func (q *SendQueue) UpdateStatus(status *StatusMessage, text string) {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	if text == status.latestText {
		return
	}

	status.latestText = text
	edited := &status.editedMessage

	if waiting := edited.pending; waiting != nil && !edited.sending && text == edited.shownText {
		q.chats[waiting.chatID].remove(waiting)

		edited.pending = nil

		return
	}

	q.update(edited, text, true, nil)
}

func (q *SendQueue) Close() {
	q.mutex.Lock()
	q.closed = true
	q.mutex.Unlock()

	q.closeOnce.Do(func() { close(q.closing) })
}

func (q *SendQueue) Run(ctx context.Context) {
	for {
		wait, _ := q.process(ctx)

		var timer <-chan time.Time
		if wait > 0 {
			timer = q.clock.After(wait)
		}

		select {
		case <-q.wake:
		case <-timer:
		case <-q.closing:
			q.flush(ctx)

			return
		case <-ctx.Done():
			q.uploads.Wait()
			q.abort(ctx.Err())

			return
		}
	}
}

func (q *SendQueue) update(
	edited *editedMessage, text string, live bool, rows [][]Button,
) {
	if q.closed || edited.failed {
		return
	}

	firstOrFinal := !live || (edited.messageID == 0 && !edited.sending)

	if waiting := edited.pending; waiting != nil {
		waiting.parts[0] = text
		waiting.rows = rows

		if firstOrFinal && waiting.level == levelProgress {
			q.chats[waiting.chatID].remove(waiting)
			waiting.level = levelMessage
			q.add(waiting)
		}

		return
	}

	level := levelProgress
	if firstOrFinal {
		level = levelMessage
	}

	queued := newItem(edited.chatID, edited.threadID, []string{text}, level)
	queued.formatted = edited.formatted
	queued.rows = rows
	queued.edited = edited
	edited.pending = queued

	q.add(queued)
}

func (q *SendQueue) enqueueFile(
	chatID, threadID int64, file outgoingFile, deadline time.Time, done func(error),
) error {
	queued := newItem(chatID, threadID, nil, levelMessage)
	queued.kind = kindFile
	queued.finished = done
	queued.file = &file
	queued.deadline = deadline

	return q.enqueue(queued)
}

func (q *SendQueue) enqueue(queued *item) error {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	if q.closed {
		return errQueueClosed
	}

	q.add(queued)

	return nil
}

func (q *SendQueue) add(queued *item) {
	chat, found := q.chats[queued.chatID]
	if !found {
		chat = &chatQueue{
			calls: nil, pausedUntil: time.Time{}, uploading: nil, lists: [levelCount][]*item{},
		}
		q.chats[queued.chatID] = chat
		q.order = append(q.order, queued.chatID)
	}

	chat.lists[queued.level] = append(chat.lists[queued.level], queued)

	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *SendQueue) flush(ctx context.Context) {
	q.mutex.Lock()

	for _, chat := range q.chats {
		for _, dropped := range chat.lists[levelProgress] {
			dropped.edited.pending = nil
		}

		chat.lists[levelProgress] = nil
		chat.lists[levelProbe] = nil

		for _, queued := range slices.Clone(chat.lists[levelMessage]) {
			if queued.kind == kindCreateTopic || queued.kind == kindFile {
				q.finish(chat, queued, 0, errQueueClosed)
			}
		}
	}

	q.unlockAndNotify()

	for {
		wait, busy := q.process(ctx)

		var timer <-chan time.Time
		if wait > 0 {
			timer = q.clock.After(wait)
		}

		if wait <= 0 && !busy {
			return
		}

		select {
		case <-q.wake:
		case <-timer:
		case <-ctx.Done():
			q.uploads.Wait()
			q.abort(ctx.Err())

			return
		}
	}
}

func (q *SendQueue) abort(err error) {
	q.mutex.Lock()

	for _, chat := range q.chats {
		for level := range chat.lists {
			for _, queued := range slices.Clone(chat.lists[level]) {
				q.finish(chat, queued, 0, err)
			}
		}
	}

	q.unlockAndNotify()
}

func (q *SendQueue) unlockAndNotify() {
	callbacks := q.afterUnlock
	q.afterUnlock = nil

	q.mutex.Unlock()

	for _, callback := range callbacks {
		callback()
	}
}

func (q *SendQueue) process(ctx context.Context) (time.Duration, bool) {
	for {
		now := q.clock.Now()

		q.mutex.Lock()
		chat, next, wait := q.pick(now)

		if next == nil {
			busy := q.busyUploading()

			q.unlockAndNotify()

			return wait, busy
		}

		if next.editOf != nil && next.target() == 0 {
			q.finish(chat, next, 0, errNotSent)
			q.unlockAndNotify()

			continue
		}

		if next.kind == kindFile && !now.Before(next.deadline) {
			q.finish(chat, next, 0, errTooSlow)
			q.unlockAndNotify()

			continue
		}

		next.sending = true

		if next.edited != nil {
			next.edited.sending = true

			if next.edited.pending == next {
				next.edited.pending = nil
			}
		}

		call := q.callFor(next)

		if next.kind == kindFile {
			q.startUpload(ctx, chat, next, call, now)

			continue
		}

		q.mutex.Unlock()

		messageID, err := call(ctx)

		q.mutex.Lock()
		q.settle(chat, next, messageID, err, now)
		q.unlockAndNotify()
	}
}

func (q *SendQueue) busyUploading() bool {
	return slices.ContainsFunc(slices.Collect(maps.Values(q.chats)), (*chatQueue).busyUploading)
}

func (q *SendQueue) startUpload(
	ctx context.Context, chat *chatQueue, next *item, call func(context.Context) (int64, error),
	now time.Time,
) {
	chat.beginUpload(next, now)

	q.mutex.Unlock()

	q.uploads.Go(func() { q.finishUpload(ctx, chat, next, call, now) })
}

func (q *SendQueue) finishUpload(
	ctx context.Context, chat *chatQueue, next *item, call func(context.Context) (int64, error),
	now time.Time,
) {
	messageID, err := call(ctx)

	q.mutex.Lock()
	q.settleUpload(chat, next, messageID, err, now)
	q.unlockAndNotify()

	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *SendQueue) settleUpload(
	chat *chatQueue, done *item, messageID int64, err error, now time.Time,
) {
	chat.endUpload(done)

	done.sending = false

	if waiting, limited := errors.AsType[*tooManyError](err); limited {
		chat.pausedUntil = now.Add(waiting.wait)

		chat.putBackUpload(done, now)

		return
	}

	q.finish(chat, done, messageID, err)
}

func (q *SendQueue) callFor(next *item) func(context.Context) (int64, error) {
	var topicCall func(context.Context, int64, int64) error

	switch next.kind {
	case kindCloseTopic:
		topicCall = q.sender.closeTopic
	case kindReopenTopic:
		topicCall = q.sender.reopenTopic
	case kindRenameTopic:
		name := next.parts[0]

		topicCall = func(ctx context.Context, chatID, threadID int64) error {
			return q.sender.renameTopic(ctx, chatID, threadID, name)
		}
	case kindDeleteTopic:
		topicCall = q.sender.deleteTopic
	case kindProbeTopic:
		topicCall = q.sender.probeTopic
	case kindCreateTopic:
		chatID, name := next.chatID, next.parts[0]

		return func(ctx context.Context) (int64, error) {
			return q.sender.createTopic(ctx, chatID, name)
		}
	case kindFile:
		chatID, threadID, file, deadline := next.chatID, next.threadID, *next.file, next.deadline

		return func(ctx context.Context) (int64, error) {
			limited, cancel := context.WithDeadline(ctx, deadline)
			defer cancel()

			messageID, err := q.sender.upload(limited, chatID, threadID, file)
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				return 0, errTooSlow
			}

			return messageID, err
		}
	case kindReaction, kindClearButtons, kindPin, kindDeleteMessage:
		return q.messageChangeCall(next)
	case kindMessage:
	}

	if topicCall != nil {
		chatID, threadID := next.chatID, next.threadID

		return func(ctx context.Context) (int64, error) {
			return 0, topicCall(ctx, chatID, threadID)
		}
	}

	request := next.delivery()

	return func(ctx context.Context) (int64, error) {
		return q.sender.deliver(ctx, request)
	}
}

func (q *SendQueue) messageChangeCall(next *item) func(context.Context) (int64, error) {
	chatID, messageID := next.chatID, next.messageID

	var change func(context.Context, int64, int64) error

	switch next.kind {
	case kindClearButtons:
		change = q.sender.clearButtons
	case kindPin:
		change = q.sender.pin
	case kindDeleteMessage:
		change = q.sender.deleteMessage
	case kindReaction:
		emoji := next.parts[0]

		change = func(ctx context.Context, chatID, messageID int64) error {
			return q.sender.react(ctx, chatID, messageID, emoji)
		}
	case kindMessage, kindCloseTopic, kindReopenTopic, kindRenameTopic, kindDeleteTopic,
		kindProbeTopic, kindCreateTopic, kindFile:
	}

	return func(ctx context.Context) (int64, error) {
		return 0, change(ctx, chatID, messageID)
	}
}

func (q *SendQueue) pick(now time.Time) (*chatQueue, *item, time.Duration) {
	var bestChat *chatQueue

	var best *item

	var soonest time.Time

	for _, chatID := range q.order {
		chat := q.chats[chatID]

		for level := range chat.lists {
			for _, queued := range chat.lists[level] {
				if chat.held(queued) || !chat.eligible(queued) {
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

func (q *SendQueue) settle(
	chat *chatQueue, done *item, messageID int64, err error, now time.Time,
) {
	done.sending = false

	if done.edited != nil {
		done.edited.sending = false
	}

	if waiting, limited := errors.AsType[*tooManyError](err); limited {
		chat.pausedUntil = now.Add(waiting.wait)

		chat.retry(done)

		return
	}

	if !done.topicCall() {
		chat.calls = append(chat.calls, now)
	}

	if done.edited != nil {
		done.edited.lastCall = now
	}

	if err != nil {
		if done.edited != nil {
			done.edited.failed = true

			if abandoned := done.edited.pending; abandoned != nil {
				chat.remove(abandoned)

				done.edited.pending = nil
			}
		}

		q.finish(chat, done, 0, err)

		return
	}

	done.next++

	if edited := done.edited; edited != nil {
		first := edited.messageID == 0
		if first {
			edited.messageID = messageID
		}

		id, text := edited.messageID, done.parts[done.next-1]
		edited.shownText = text

		q.afterUnlock = append(q.afterUnlock, func() { edited.delivered(id, text, first) })
	}

	if done.topicCall() || done.next >= len(done.parts) {
		q.finish(chat, done, messageID, nil)
	}
}

func (q *SendQueue) reportFailure(done *item, err error) {
	topicGone := errors.Is(err, ErrTopicGone)

	switch {
	case done.kind == kindProbeTopic, done.kind == kindCreateTopic:
	case done.kind == kindDeleteTopic && (topicGone || errors.Is(err, ErrChatGone)):
	case errors.Is(err, ErrChatGone):
		chatID, handler := done.chatID, q.chatGone

		q.afterUnlock = append(q.afterUnlock, func() { handler(chatID) })
	case topicGone:
		chatID, threadID := done.chatID, done.threadID

		q.afterUnlock = append(q.afterUnlock, func() { q.gone(chatID, threadID) })
	default:
		q.afterUnlock = append(q.afterUnlock, func() { q.report(err) })
	}
}

func (q *SendQueue) finish(chat *chatQueue, done *item, messageID int64, err error) {
	chat.remove(done)

	if done.finished != nil {
		q.afterUnlock = append(q.afterUnlock, func() { done.finished(err) })
	}

	if done.created != nil {
		q.afterUnlock = append(q.afterUnlock, func() { done.created(messageID, err) })
	}

	if err != nil {
		q.reportFailure(done, err)

		return
	}

	if done.receipt != nil {
		done.receipt.id.Store(messageID)
	}
}
