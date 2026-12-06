package bot

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

const (
	textAnswer     = "answer"
	textMessage    = "message"
	textPermission = "permission"
)

var errRefused = errors.New("refused")

type fakeClock struct {
	mutex sync.Mutex
	now   time.Time
}

func (f *fakeClock) Now() time.Time {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	return f.now
}

func (f *fakeClock) After(wait time.Duration) <-chan time.Time {
	f.Advance(wait)

	fired := make(chan time.Time, 1)
	fired <- f.Now()

	return fired
}

func (f *fakeClock) Advance(wait time.Duration) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.now = f.now.Add(wait)
}

type fakeSender struct {
	mutex    sync.Mutex
	calls    []delivery
	failures map[int]error
	nextID   int64
}

func (f *fakeSender) deliver(_ context.Context, item delivery, _ retryPolicy) (int64, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	index := len(f.calls)
	f.calls = append(f.calls, item)

	err := f.failures[index]
	if err != nil {
		return 0, err
	}

	f.nextID++

	return 100 + f.nextID, nil
}

func (f *fakeSender) texts() []string {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	texts := make([]string, 0, len(f.calls))
	for _, call := range f.calls {
		texts = append(texts, call.text)
	}

	return texts
}

func TestQueueSendsAtMostTwentyCallsPerMinuteForEachChat(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})

	for range 25 {
		_ = queue.enqueue(newItem(1, 0, []string{"a"}, levelMessage))
	}

	for range 3 {
		_ = queue.enqueue(newItem(2, 0, []string{"b"}, levelMessage))
	}

	wait := queue.process(t.Context())

	if got := len(sent.texts()); got != 23 || wait != time.Minute {
		t.Fatalf("sent %d calls and waits %v, want 23 (20 + 3) and a wait of 1m", got, wait)
	}

	timeSource.Advance(time.Minute)

	wait = queue.process(t.Context())

	if got := len(sent.texts()); got != 28 || wait != 0 {
		t.Fatalf("sent %d calls and waits %v, want all 28 sent", got, wait)
	}
}

func TestQueueSendsPermissionsBeforeMessagesBeforeProgress(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})
	progress := NewProgress(1, 0)
	progress.messageID = 50

	queue.chats[1] = &chatQueue{
		calls: nil, pausedUntil: timeSource.Now().Add(time.Second), lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	queue.Update(progress, "progress", false)
	_ = queue.enqueue(newItem(1, 0, []string{textMessage}, levelMessage))
	_ = queue.enqueue(newItem(1, 0, []string{textPermission}, levelPermission))

	first := queue.process(t.Context())

	timeSource.Advance(time.Second)

	queue.process(t.Context())

	texts := sent.texts()

	if first != time.Second || len(texts) != 3 || texts[0] != textPermission ||
		texts[1] != textMessage || texts[2] != "progress" {
		t.Fatalf("waited %v and sent %q, want permission, message, progress", first, texts)
	}
}

func TestQueueKeepsOnlyTheLatestTextOfAProgressChange(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})
	progress := NewProgress(1, 0)
	progress.messageID = 50

	queue.Update(progress, "one", false)
	queue.Update(progress, "two", false)
	queue.Update(progress, "three", false)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 1 || texts[0] != "three" {
		t.Fatalf("sent %q, want only the latest text", texts)
	}
}

func TestQueueKeepsFivePlacesFreeFromProgressChanges(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})
	progress := NewProgress(1, 0)
	progress.messageID = 50

	used := make([]time.Time, 15)
	for index := range used {
		used[index] = timeSource.Now()
	}

	queue.chats[1] = &chatQueue{
		calls: used, pausedUntil: time.Time{}, lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	queue.Update(progress, "progress", false)
	_ = queue.enqueue(newItem(1, 0, []string{textMessage}, levelMessage))

	wait := queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 1 || texts[0] != textMessage || wait != time.Minute {
		t.Fatalf("sent %q and waits %v, want only the message and a wait of 1m", texts, wait)
	}

	timeSource.Advance(time.Minute)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 2 || texts[1] != "progress" {
		t.Fatalf("sent %q, want the progress change after the window moves", texts)
	}
}

func TestQueueWaitsThreeSecondsBetweenChangesOfOneProgressMessage(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})
	progress := NewProgress(1, 0)
	progress.messageID = 50

	queue.Update(progress, "one", false)
	queue.process(t.Context())
	queue.Update(progress, "two", false)

	wait := queue.process(t.Context())

	if len(sent.texts()) != 1 || wait != 3*time.Second {
		t.Fatalf("sent %q and waits %v, want one call and a wait of 3s", sent.texts(), wait)
	}

	timeSource.Advance(3 * time.Second)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 2 || texts[1] != "two" {
		t.Fatalf("sent %q, want the second change after 3s", texts)
	}
}

func TestQueueSendsAFinalStateAtOnceAndInPlaceOfAWaitingChange(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})
	progress := NewProgress(1, 0)
	progress.messageID = 50

	queue.Update(progress, "one", false)
	queue.process(t.Context())
	queue.Update(progress, "two", false)
	queue.Update(progress, "done", true)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 2 || texts[1] != "done" {
		t.Fatalf("sent %q, want the final state at once, with no change before it", texts)
	}
}

func TestQueueSendsAProgressMessageOnceWithTheLatestTextWhileItWaits(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})
	progress := NewProgress(1, 0)

	queue.chats[1] = &chatQueue{
		calls: nil, pausedUntil: timeSource.Now().Add(time.Second), lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	queue.Update(progress, "first", false)
	queue.Update(progress, "second", false)
	timeSource.Advance(time.Second)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 1 || texts[0] != "second" || progress.messageID == 0 {
		t.Fatalf("sent %q with message id %d, want one send with the latest text",
			texts, progress.messageID)
	}
}

func TestQueuePausesTheChatOnTooManyRequestsThenSendsTheHighestPriority(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})
	sent.failures[0] = &tooManyError{wait: 2 * time.Second}

	progress := NewProgress(1, 0)
	progress.messageID = 50

	queue.Update(progress, "change", false)
	queue.process(t.Context())

	_ = queue.enqueue(newItem(1, 0, []string{textPermission}, levelPermission))
	_ = queue.enqueue(newItem(2, 0, []string{"other chat"}, levelMessage))

	wait := queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 2 || texts[1] != "other chat" || wait != 2*time.Second {
		t.Fatalf("sent %q and waits %v, want the other chat only and a wait of 2s", texts, wait)
	}

	timeSource.Advance(2 * time.Second)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 4 || texts[2] != textPermission || texts[3] != "change" {
		t.Fatalf("sent %q, want the permission before the change that waited", texts)
	}
}

func TestQueueStopsChangesOfAProgressMessageTelegramRefuses(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})
	sent.failures[0] = errRefused

	progress := NewProgress(1, 0)
	progress.messageID = 50

	queue.Update(progress, "one", false)
	queue.process(t.Context())
	queue.Update(progress, "two", true)
	timeSource.Advance(time.Minute)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 1 {
		t.Fatalf("sent %q, want no call after the refused one", texts)
	}
}

func TestQueueFlushesMessagesAfterTheWindowAndDropsProgressChangesWhenClosed(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})
	progress := NewProgress(1, 0)
	progress.messageID = 50

	used := make([]time.Time, windowSize)
	for index := range used {
		used[index] = timeSource.Now()
	}

	queue.chats[1] = &chatQueue{
		calls: used, pausedUntil: time.Time{}, lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	queue.Update(progress, "change", false)

	_, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: textAnswer, Markdown: false, Urgent: false, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.Close()
	queue.flush(t.Context())

	if texts := sent.texts(); len(texts) != 1 || texts[0] != textAnswer {
		t.Fatalf("sent %q, want the answer only", texts)
	}

	if waited := timeSource.Now().Sub(time.Unix(1000, 0)); waited != time.Minute {
		t.Fatalf("the flush waited %v, want the window of 1m to keep the limit", waited)
	}

	_, err = queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: "late", Markdown: false, Urgent: false, Rows: nil,
	})
	if !errors.Is(err, errQueueClosed) {
		t.Fatalf("Send() after Close() = %v, want errQueueClosed", err)
	}
}

func TestQueueSendsAPermissionRequestBeforeAnAnswerThatWaitsForTheWindow(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})

	used := make([]time.Time, windowSize)
	for index := range used {
		used[index] = timeSource.Now()
	}

	queue.chats[1] = &chatQueue{
		calls: used, pausedUntil: time.Time{}, lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	answer, answerErr := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: textAnswer, Markdown: false, Urgent: false, Rows: nil,
	})
	request, requestErr := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: textPermission, Markdown: false, Urgent: true, Rows: nil,
	})

	wait := queue.process(t.Context())

	if answerErr != nil || requestErr != nil || wait != time.Minute || len(sent.texts()) != 0 ||
		answer.messageID() != 0 || request.messageID() != 0 {
		t.Fatalf("Send() waited for the window: sent %q, wait %v", sent.texts(), wait)
	}

	timeSource.Advance(time.Minute)
	queue.process(t.Context())

	texts := sent.texts()

	if len(texts) != 2 || texts[0] != textPermission || texts[1] != textAnswer ||
		request.messageID() != 101 || answer.messageID() != 102 {
		t.Fatalf(
			"sent %q with ids %d and %d, want the request first",
			texts, request.messageID(), answer.messageID(),
		)
	}
}

func TestQueueEditsTheMessageThatAReceiptNames(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})

	receipt, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: textPermission, Markdown: false, Urgent: true, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	err = queue.Edit(receipt, "decided")
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	if len(sent.calls) != 2 || sent.calls[1].messageID != 101 || sent.calls[1].text != "decided" {
		t.Fatalf("calls = %+v, want an edit of message 101", sent.calls)
	}
}

func TestQueueReportsAnErrorAndSkipsTheEditOfAMessageThatWasNotSent(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{
		mutex: sync.Mutex{}, calls: nil, failures: map[int]error{0: errRefused}, nextID: 0,
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}

	var reported []error

	queue := newSendQueue(sent, timeSource, func(err error) { reported = append(reported, err) })

	receipt, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: textPermission, Markdown: false, Urgent: true, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	err = queue.Edit(receipt, "decided")
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	if len(sent.texts()) != 1 || len(reported) != 2 || !errors.Is(reported[0], errRefused) ||
		!errors.Is(reported[1], errNotSent) {
		t.Fatalf("sent %q and reported %v, want the refusal and no edit", sent.texts(), reported)
	}
}

func TestQueueClosesTheTopicAfterTheMessagesBeforeIt(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {})

	for range 21 {
		_ = queue.enqueue(newItem(1, 7, []string{"a"}, levelMessage))
	}

	err := queue.CloseTopic(1, 7)
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	if len(sent.calls) != 20 {
		t.Fatalf("sent %d calls, want 20 and the close waiting", len(sent.calls))
	}

	timeSource.Advance(time.Minute)
	queue.process(t.Context())

	if len(sent.calls) != 22 || !sent.calls[21].closing || sent.calls[20].closing {
		t.Fatalf("calls = %+v, want the close after the last message", sent.calls)
	}
}
