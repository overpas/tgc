package bot

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

const (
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

func (f *fakeClock) After(time.Duration) <-chan time.Time {
	return make(chan time.Time)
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

func newFakes() (*fakeSender, *fakeClock, *Messenger) {
	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}

	return sent, timeSource, newMessenger(sent, timeSource)
}

func TestQueueSendsAtMostTwentyCallsPerMinuteForEachChat(t *testing.T) {
	t.Parallel()

	sent, timeSource, messenger := newFakes()

	for range 25 {
		_ = messenger.enqueue(newItem(1, 0, []string{"a"}, levelMessage))
	}

	for range 3 {
		_ = messenger.enqueue(newItem(2, 0, []string{"b"}, levelMessage))
	}

	wait := messenger.process(t.Context(), false)

	if got := len(sent.texts()); got != 23 || wait != time.Minute {
		t.Fatalf("sent %d calls and waits %v, want 23 (20 + 3) and a wait of 1m", got, wait)
	}

	timeSource.Advance(time.Minute)

	wait = messenger.process(t.Context(), false)

	if got := len(sent.texts()); got != 28 || wait != 0 {
		t.Fatalf("sent %d calls and waits %v, want all 28 sent", got, wait)
	}
}

func TestQueueSendsPermissionsBeforeMessagesBeforeProgress(t *testing.T) {
	t.Parallel()

	sent, timeSource, messenger := newFakes()
	progress := NewProgress(1, 0)
	progress.messageID = 50

	messenger.chats[1] = &chatQueue{
		calls: nil, pausedUntil: timeSource.Now().Add(time.Second), lists: [levelCount][]*item{},
	}
	messenger.order = []int64{1}

	messenger.Update(progress, "progress", false)
	_ = messenger.enqueue(newItem(1, 0, []string{textMessage}, levelMessage))
	_ = messenger.enqueue(newItem(1, 0, []string{textPermission}, levelPermission))

	first := messenger.process(t.Context(), false)

	timeSource.Advance(time.Second)

	messenger.process(t.Context(), false)

	texts := sent.texts()

	if first != time.Second || len(texts) != 3 || texts[0] != textPermission ||
		texts[1] != textMessage || texts[2] != "progress" {
		t.Fatalf("waited %v and sent %q, want permission, message, progress", first, texts)
	}
}

func TestQueueKeepsOnlyTheLatestTextOfAProgressChange(t *testing.T) {
	t.Parallel()

	sent, _, messenger := newFakes()
	progress := NewProgress(1, 0)
	progress.messageID = 50

	messenger.Update(progress, "one", false)
	messenger.Update(progress, "two", false)
	messenger.Update(progress, "three", false)
	messenger.process(t.Context(), false)

	if texts := sent.texts(); len(texts) != 1 || texts[0] != "three" {
		t.Fatalf("sent %q, want only the latest text", texts)
	}
}

func TestQueueKeepsFivePlacesFreeFromProgressChanges(t *testing.T) {
	t.Parallel()

	sent, timeSource, messenger := newFakes()
	progress := NewProgress(1, 0)
	progress.messageID = 50

	used := make([]time.Time, 15)
	for index := range used {
		used[index] = timeSource.Now()
	}

	messenger.chats[1] = &chatQueue{
		calls: used, pausedUntil: time.Time{}, lists: [levelCount][]*item{},
	}
	messenger.order = []int64{1}

	messenger.Update(progress, "progress", false)
	_ = messenger.enqueue(newItem(1, 0, []string{textMessage}, levelMessage))

	wait := messenger.process(t.Context(), false)

	if texts := sent.texts(); len(texts) != 1 || texts[0] != textMessage || wait != time.Minute {
		t.Fatalf("sent %q and waits %v, want only the message and a wait of 1m", texts, wait)
	}

	timeSource.Advance(time.Minute)
	messenger.process(t.Context(), false)

	if texts := sent.texts(); len(texts) != 2 || texts[1] != "progress" {
		t.Fatalf("sent %q, want the progress change after the window moves", texts)
	}
}

func TestQueueWaitsThreeSecondsBetweenChangesOfOneProgressMessage(t *testing.T) {
	t.Parallel()

	sent, timeSource, messenger := newFakes()
	progress := NewProgress(1, 0)
	progress.messageID = 50

	messenger.Update(progress, "one", false)
	messenger.process(t.Context(), false)
	messenger.Update(progress, "two", false)

	wait := messenger.process(t.Context(), false)

	if len(sent.texts()) != 1 || wait != 3*time.Second {
		t.Fatalf("sent %q and waits %v, want one call and a wait of 3s", sent.texts(), wait)
	}

	timeSource.Advance(3 * time.Second)
	messenger.process(t.Context(), false)

	if texts := sent.texts(); len(texts) != 2 || texts[1] != "two" {
		t.Fatalf("sent %q, want the second change after 3s", texts)
	}
}

func TestQueueSendsAFinalStateAtOnceAndInPlaceOfAWaitingChange(t *testing.T) {
	t.Parallel()

	sent, _, messenger := newFakes()
	progress := NewProgress(1, 0)
	progress.messageID = 50

	messenger.Update(progress, "one", false)
	messenger.process(t.Context(), false)
	messenger.Update(progress, "two", false)
	messenger.Update(progress, "done", true)
	messenger.process(t.Context(), false)

	if texts := sent.texts(); len(texts) != 2 || texts[1] != "done" {
		t.Fatalf("sent %q, want the final state at once, with no change before it", texts)
	}
}

func TestQueueSendsAProgressMessageOnceWithTheLatestTextWhileItWaits(t *testing.T) {
	t.Parallel()

	sent, timeSource, messenger := newFakes()
	progress := NewProgress(1, 0)

	messenger.chats[1] = &chatQueue{
		calls: nil, pausedUntil: timeSource.Now().Add(time.Second), lists: [levelCount][]*item{},
	}
	messenger.order = []int64{1}

	messenger.Update(progress, "first", false)
	messenger.Update(progress, "second", false)
	timeSource.Advance(time.Second)
	messenger.process(t.Context(), false)

	if texts := sent.texts(); len(texts) != 1 || texts[0] != "second" || progress.messageID == 0 {
		t.Fatalf("sent %q with message id %d, want one send with the latest text",
			texts, progress.messageID)
	}
}

func TestQueuePausesTheChatOnTooManyRequestsThenSendsTheHighestPriority(t *testing.T) {
	t.Parallel()

	sent, timeSource, messenger := newFakes()
	sent.failures[0] = &tooManyError{wait: 2 * time.Second}

	progress := NewProgress(1, 0)
	progress.messageID = 50

	messenger.Update(progress, "change", false)
	messenger.process(t.Context(), false)

	_ = messenger.enqueue(newItem(1, 0, []string{textPermission}, levelPermission))
	_ = messenger.enqueue(newItem(2, 0, []string{"other chat"}, levelMessage))

	wait := messenger.process(t.Context(), false)

	if texts := sent.texts(); len(texts) != 2 || texts[1] != "other chat" || wait != 2*time.Second {
		t.Fatalf("sent %q and waits %v, want the other chat only and a wait of 2s", texts, wait)
	}

	timeSource.Advance(2 * time.Second)
	messenger.process(t.Context(), false)

	if texts := sent.texts(); len(texts) != 4 || texts[2] != textPermission || texts[3] != "change" {
		t.Fatalf("sent %q, want the permission before the change that waited", texts)
	}
}

func TestQueueStopsChangesOfAProgressMessageTelegramRefuses(t *testing.T) {
	t.Parallel()

	sent, timeSource, messenger := newFakes()
	sent.failures[0] = errRefused

	progress := NewProgress(1, 0)
	progress.messageID = 50

	messenger.Update(progress, "one", false)
	messenger.process(t.Context(), false)
	messenger.Update(progress, "two", true)
	timeSource.Advance(time.Minute)
	messenger.process(t.Context(), false)

	if texts := sent.texts(); len(texts) != 1 {
		t.Fatalf("sent %q, want no call after the refused one", texts)
	}
}

func TestQueueFlushesMessagesAndDropsProgressChangesWhenClosed(t *testing.T) {
	t.Parallel()

	sent, timeSource, messenger := newFakes()
	progress := NewProgress(1, 0)
	progress.messageID = 50

	used := make([]time.Time, windowSize)
	for index := range used {
		used[index] = timeSource.Now()
	}

	messenger.chats[1] = &chatQueue{
		calls: used, pausedUntil: time.Time{}, lists: [levelCount][]*item{},
	}
	messenger.order = []int64{1}

	messenger.Update(progress, "change", false)

	var running sync.WaitGroup

	running.Go(func() { messenger.Run(t.Context()) })

	answered := make(chan error, 1)

	go func() {
		_, err := messenger.Send(t.Context(), Outgoing{
			ChatID: 1, ThreadID: 0, Text: "answer", Markdown: false, Urgent: false, Rows: nil,
		})
		answered <- err
	}()

	for {
		messenger.mutex.Lock()
		queued := len(messenger.chats[1].lists[levelMessage])
		messenger.mutex.Unlock()

		if queued == 1 {
			break
		}

		time.Sleep(time.Millisecond)
	}

	messenger.Close()
	running.Wait()

	err := <-answered
	if err != nil {
		t.Fatal(err)
	}

	if texts := sent.texts(); len(texts) != 1 || texts[0] != "answer" {
		t.Fatalf("sent %q, want the answer only", texts)
	}

	_, err = messenger.Send(t.Context(), Outgoing{
		ChatID: 1, ThreadID: 0, Text: "late", Markdown: false, Urgent: false, Rows: nil,
	})
	if !errors.Is(err, errQueueClosed) {
		t.Fatalf("Send() after Close() = %v, want errQueueClosed", err)
	}
}
