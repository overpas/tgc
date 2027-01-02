package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	waitsText      = "Waits"
	textAnswer     = "answer"
	textMessage    = "message"
	textPermission = "permission"
	textDecided    = "decided"
	textClose      = "close the topic"
	textReopen     = "reopen the topic"
	textRename     = "rename the topic to "
	textDelete     = "delete the topic"
	textProbe      = "probe the topic"
	textFile       = "upload "
	textCreate     = "create the topic "
	textReact      = "react "
	textPin        = "pin "
	textUnsend     = "delete the message "
	textStatus     = "status"

	textClearButtons = "clear the buttons"
	textTwo          = "two"
	textProgress     = "progress"
	textThreadGone   = "Bad Request: message thread not found"
	textChatGone     = "Bad Request: chat not found"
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

func (f *fakeSender) deliver(_ context.Context, item delivery) (int64, error) {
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

func (f *fakeSender) closeTopic(_ context.Context, chatID, threadID int64) error {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.calls = append(f.calls, delivery{
		chatID: chatID, threadID: threadID, messageID: 0, text: textClose, formatted: false,
		silent: false, replyTo: 0, rows: nil,
	})

	return nil
}

func (f *fakeSender) pin(_ context.Context, chatID, messageID int64) error {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	index := len(f.calls)

	f.calls = append(f.calls, delivery{
		chatID: chatID, threadID: 0, messageID: 0,
		text:      textPin + strconv.FormatInt(messageID, 10),
		formatted: false, silent: false, replyTo: 0, rows: nil,
	})

	return f.failures[index]
}

func (f *fakeSender) deleteMessage(_ context.Context, chatID, messageID int64) error {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	index := len(f.calls)

	f.calls = append(f.calls, delivery{
		chatID: chatID, threadID: 0, messageID: 0,
		text:      textUnsend + strconv.FormatInt(messageID, 10),
		formatted: false, silent: false, replyTo: 0, rows: nil,
	})

	return f.failures[index]
}

func (f *fakeSender) reopenTopic(_ context.Context, chatID, threadID int64) error {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.calls = append(f.calls, delivery{
		chatID: chatID, threadID: threadID, messageID: 0, text: textReopen, formatted: false,
		silent: false, replyTo: 0, rows: nil,
	})

	return nil
}

func (f *fakeSender) renameTopic(_ context.Context, chatID, threadID int64, name string) error {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.calls = append(f.calls, delivery{
		chatID: chatID, threadID: threadID, messageID: 0, text: textRename + name, formatted: false,
		silent: false, replyTo: 0, rows: nil,
	})

	return nil
}

func (f *fakeSender) deleteTopic(_ context.Context, chatID, threadID int64) error {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	index := len(f.calls)

	f.calls = append(f.calls, delivery{
		chatID: chatID, threadID: threadID, messageID: 0, text: textDelete, formatted: false,
		silent: false, replyTo: 0, rows: nil,
	})

	return f.failures[index]
}

func (f *fakeSender) upload(
	_ context.Context, chatID, threadID int64, file outgoingFile,
) (int64, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	index := len(f.calls)

	f.calls = append(f.calls, delivery{
		chatID: chatID, threadID: threadID, messageID: 0, text: textFile + file.path,
		formatted: false, silent: false, replyTo: 0, rows: nil,
	})

	err := f.failures[index]
	if err != nil {
		return 0, err
	}

	f.nextID++

	return 100 + f.nextID, nil
}

func (f *fakeSender) probeTopic(_ context.Context, chatID, threadID int64) error {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	index := len(f.calls)

	f.calls = append(f.calls, delivery{
		chatID: chatID, threadID: threadID, messageID: 0, text: textProbe, formatted: false,
		silent: false, replyTo: 0, rows: nil,
	})

	return f.failures[index]
}

func (f *fakeSender) createTopic(_ context.Context, chatID int64, name string) (int64, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	index := len(f.calls)

	f.calls = append(f.calls, delivery{
		chatID: chatID, threadID: 0, messageID: 0, text: textCreate + name, formatted: false,
		silent: false, replyTo: 0, rows: nil,
	})

	err := f.failures[index]
	if err != nil {
		return 0, err
	}

	f.nextID++

	return 500 + f.nextID, nil
}

func (f *fakeSender) react(_ context.Context, chatID, messageID int64, emoji string) error {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	index := len(f.calls)

	f.calls = append(f.calls, delivery{
		chatID: chatID, threadID: 0, messageID: messageID, text: textReact + emoji, formatted: false,
		silent: false, replyTo: 0, rows: nil,
	})

	return f.failures[index]
}

func (f *fakeSender) clearButtons(_ context.Context, chatID, messageID int64) error {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	index := len(f.calls)

	f.calls = append(f.calls, delivery{
		chatID: chatID, threadID: 0, messageID: messageID, text: textClearButtons, formatted: false,
		silent: false, replyTo: 0, rows: nil,
	})

	return f.failures[index]
}

type updatingSender struct {
	*fakeSender

	during func()
}

func (u *updatingSender) deliver(ctx context.Context, item delivery) (int64, error) {
	u.during()

	return u.fakeSender.deliver(ctx, item)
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
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	for range 25 {
		_ = queue.enqueue(newItem(1, 0, []string{"a"}, levelMessage))
	}

	for range 3 {
		_ = queue.enqueue(newItem(2, 0, []string{"b"}, levelMessage))
	}

	wait, _ := queue.process(t.Context())

	if got := len(sent.texts()); got != 23 || wait != time.Minute {
		t.Fatalf("sent %d calls and waits %v, want 23 (20 + 3) and a wait of 1m", got, wait)
	}

	timeSource.Advance(time.Minute)

	wait, _ = queue.process(t.Context())

	if got := len(sent.texts()); got != 28 || wait != 0 {
		t.Fatalf("sent %d calls and waits %v, want all 28 sent", got, wait)
	}
}

func TestQueueCountsReactionsInTheWindowOfTheChat(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	for index := range 15 {
		_ = queue.SetReaction(1, int64(index+1), "👀")
	}

	for range 10 {
		_ = queue.ClearReaction(1, 1)
	}

	wait, _ := queue.process(t.Context())

	if got := len(sent.texts()); got != 20 || wait != time.Minute {
		t.Fatalf("sent %d calls and waits %v, want 20 and a wait of 1m", got, wait)
	}
}

func TestQueueSendsAReactionAgainAfterTooManyRequests(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	sent.failures[0] = &tooManyError{wait: 2 * time.Second}

	setErr := queue.SetReaction(1, 77, "👀")

	first, _ := queue.process(t.Context())

	timeSource.Advance(2 * time.Second)
	queue.process(t.Context())

	want := []string{textReact + "👀", textReact + "👀"}

	if texts := sent.texts(); setErr != nil || first != 2*time.Second || !slices.Equal(texts, want) {
		t.Fatalf("calls = %q, wait = %v, error = %v, want %q after the wait", texts, first, setErr, want)
	}
}

func TestQueueSendsPermissionsBeforeMessagesBeforeProgress(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	progress := NewProgress(1, 0, nil)
	progress.messageID = 50

	queue.chats[1] = &chatQueue{
		calls: nil, pausedUntil: timeSource.Now().Add(time.Second), uploading: nil,
		lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	queue.Update(progress, textProgress, ProgressWorking, nil)
	_ = queue.enqueue(newItem(1, 0, []string{textMessage}, levelMessage))
	_ = queue.enqueue(newItem(1, 0, []string{textPermission}, levelPermission))

	first, _ := queue.process(t.Context())

	timeSource.Advance(time.Second)

	queue.process(t.Context())

	texts := sent.texts()

	if first != time.Second || len(texts) != 3 || texts[0] != textPermission ||
		texts[1] != textMessage || texts[2] != textProgress {
		t.Fatalf("waited %v and sent %q, want permission, message, progress", first, texts)
	}
}

func TestQueueKeepsOnlyTheLatestTextOfAProgressChange(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	progress := NewProgress(1, 0, nil)
	progress.messageID = 50

	queue.Update(progress, "one", ProgressWorking, nil)
	queue.Update(progress, textTwo, ProgressWorking, nil)
	queue.Update(progress, "three", ProgressWorking, nil)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 1 || texts[0] != "three" {
		t.Fatalf("sent %q, want only the latest text", texts)
	}
}

func TestQueueKeepsFivePlacesFreeFromProgressChanges(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	progress := NewProgress(1, 0, nil)
	progress.messageID = 50

	used := make([]time.Time, 15)
	for index := range used {
		used[index] = timeSource.Now()
	}

	queue.chats[1] = &chatQueue{
		calls: used, pausedUntil: time.Time{}, uploading: nil, lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	queue.Update(progress, textProgress, ProgressWorking, nil)
	_ = queue.enqueue(newItem(1, 0, []string{textMessage}, levelMessage))

	wait, _ := queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 1 || texts[0] != textMessage || wait != time.Minute {
		t.Fatalf("sent %q and waits %v, want only the message and a wait of 1m", texts, wait)
	}

	timeSource.Advance(time.Minute)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 2 || texts[1] != textProgress {
		t.Fatalf("sent %q, want the progress change after the window moves", texts)
	}
}

func TestQueueWaitsThreeSecondsBetweenChangesOfOneProgressMessage(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	progress := NewProgress(1, 0, nil)
	progress.messageID = 50

	queue.Update(progress, "one", ProgressWorking, nil)
	queue.process(t.Context())
	queue.Update(progress, textTwo, ProgressWorking, nil)

	wait, _ := queue.process(t.Context())

	if len(sent.texts()) != 1 || wait != 3*time.Second {
		t.Fatalf("sent %q and waits %v, want one call and a wait of 3s", sent.texts(), wait)
	}

	timeSource.Advance(3 * time.Second)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 2 || texts[1] != textTwo {
		t.Fatalf("sent %q, want the second change after 3s", texts)
	}
}

func TestQueueKeepsAChangeAtProgressPriorityWhileTheFirstSendIsInFlight(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	progress := NewProgress(1, 0, nil)
	updating := &updatingSender{fakeSender: sent, during: nil}
	queue := newSendQueue(updating, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	updating.during = func() {
		queue.Update(progress, textTwo, ProgressWorking, nil)

		updating.during = func() {}
	}

	queue.Update(progress, "one", ProgressWorking, nil)

	wait, _ := queue.process(t.Context())

	if len(sent.texts()) != 1 || wait != 3*time.Second {
		t.Fatalf("sent %q and waits %v, want one call and a wait of 3s", sent.texts(), wait)
	}

	timeSource.Advance(3 * time.Second)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 2 || texts[1] != textTwo {
		t.Fatalf("sent %q, want the change after 3s", texts)
	}
}

func TestQueueKeepsMessagePriorityForTheFirstSendThatTelegramLimitsWhileAChangeWaits(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	progress := NewProgress(1, 0, nil)
	other := NewProgress(1, 0, nil)
	other.messageID = 60
	updating := &updatingSender{fakeSender: sent, during: nil}
	queue := newSendQueue(updating, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	sent.failures[0] = &tooManyError{wait: 2 * time.Second}

	updating.during = func() {
		queue.Update(progress, textTwo, ProgressWorking, nil)

		updating.during = func() {}
	}

	queue.Update(progress, "one", ProgressWorking, nil)
	queue.Update(other, "other", ProgressWorking, nil)
	queue.process(t.Context())

	timeSource.Advance(2 * time.Second)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 3 || texts[1] != textTwo || texts[2] != "other" {
		t.Fatalf("sent %q, want the first send of the progress message before the other change", texts)
	}
}

func TestQueueSendsTheLimitedFirstProgressSendBeforeAnAnswerThatCameDuringIt(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		state ProgressState
	}{
		{name: "a change comes during the first send", state: ProgressWorking},
		{name: "the final state comes during the first send", state: ProgressDone},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
			timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
			progress := NewProgress(1, 0, nil)
			updating := &updatingSender{fakeSender: sent, during: nil}
			queue := newSendQueue(
				updating, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {},
			)
			sent.failures[0] = &tooManyError{wait: 2 * time.Second}

			updating.during = func() {
				_ = queue.enqueue(newItem(1, 0, []string{"answer"}, levelMessage))
				queue.Update(progress, textTwo, test.state, nil)

				updating.during = func() {}
			}

			queue.Update(progress, "one", ProgressWorking, nil)
			queue.process(t.Context())
			timeSource.Advance(2 * time.Second)
			queue.process(t.Context())

			if texts := sent.texts(); len(texts) != 3 || texts[1] != textTwo || texts[2] != "answer" {
				t.Fatalf("sent %q, want the progress message before the answer", texts)
			}
		})
	}
}

func TestQueueSendsAFinalStateAtOnceAndInPlaceOfAWaitingChange(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	progress := NewProgress(1, 0, nil)
	progress.messageID = 50

	queue.Update(progress, "one", ProgressWorking, nil)
	queue.process(t.Context())
	queue.Update(progress, textTwo, ProgressWorking, nil)
	queue.Update(progress, "done", ProgressDone, nil)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 2 || texts[1] != "done" {
		t.Fatalf("sent %q, want the final state at once, with no change before it", texts)
	}
}

func TestQueueSendsAProgressMessageOnceWithTheLatestTextWhileItWaits(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	progress := NewProgress(1, 0, nil)

	queue.chats[1] = &chatQueue{
		calls: nil, pausedUntil: timeSource.Now().Add(time.Second), uploading: nil,
		lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	queue.Update(progress, "first", ProgressWorking, nil)
	queue.Update(progress, "second", ProgressWorking, nil)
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
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	sent.failures[0] = &tooManyError{wait: 2 * time.Second}

	progress := NewProgress(1, 0, nil)
	progress.messageID = 50

	queue.Update(progress, "change", ProgressWorking, nil)
	queue.process(t.Context())

	_ = queue.enqueue(newItem(1, 0, []string{textPermission}, levelPermission))
	_ = queue.enqueue(newItem(2, 0, []string{"other chat"}, levelMessage))

	wait, _ := queue.process(t.Context())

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
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	sent.failures[0] = errRefused

	progress := NewProgress(1, 0, nil)
	progress.messageID = 50

	queue.Update(progress, "one", ProgressWorking, nil)
	queue.process(t.Context())
	queue.Update(progress, textTwo, ProgressDone, nil)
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
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	progress := NewProgress(1, 0, nil)
	progress.messageID = 50

	used := make([]time.Time, windowSize)
	for index := range used {
		used[index] = timeSource.Now()
	}

	queue.chats[1] = &chatQueue{
		calls: used, pausedUntil: time.Time{}, uploading: nil, lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	queue.Update(progress, "change", ProgressWorking, nil)

	_, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: textAnswer, Format: FormatPlain, Urgent: false,
		Silent: false, ReplyTo: 0, Rows: nil,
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
		ChatID: 1, ThreadID: 0, Text: "late", Format: FormatPlain, Urgent: false,
		Silent: false, ReplyTo: 0, Rows: nil,
	})
	if !errors.Is(err, errQueueClosed) {
		t.Fatalf("Send() after Close() = %v, want errQueueClosed", err)
	}
}

func TestQueueSendsAPermissionRequestBeforeAnAnswerThatWaitsForTheWindow(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	used := make([]time.Time, windowSize)
	for index := range used {
		used[index] = timeSource.Now()
	}

	queue.chats[1] = &chatQueue{
		calls: used, pausedUntil: time.Time{}, uploading: nil, lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	answer, answerErr := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: textAnswer, Format: FormatPlain, Urgent: false,
		Silent: false, ReplyTo: 0, Rows: nil,
	})
	request, requestErr := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: textPermission, Format: FormatPlain, Urgent: true,
		Silent: false, ReplyTo: 0, Rows: nil,
	})

	wait, _ := queue.process(t.Context())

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
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	receipt, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: textPermission, Format: FormatPlain, Urgent: true,
		Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	err = queue.Revise(receipt, Revision{Text: textDecided, Rows: nil, Format: FormatPlain})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	if len(sent.calls) != 2 || sent.calls[1].messageID != 101 || sent.calls[1].text != textDecided {
		t.Fatalf("calls = %+v, want an edit of message 101", sent.calls)
	}
}

func TestQueueRefusesARevisionThatDoesNotFitOneMessage(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 100}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	receipt, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: textPermission, Format: FormatPlain, Urgent: true,
		Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	err = queue.Revise(receipt, Revision{
		Text: strings.Repeat("word ", 2000), Rows: nil, Format: FormatMarkdown,
	})

	queue.process(t.Context())

	if !errors.Is(err, errRevisionTooLong) || len(sent.calls) != 1 {
		t.Fatalf("error = %v, calls = %d, want no edit", err, len(sent.calls))
	}
}

func TestQueueReportsAnErrorAndSkipsTheEditOfAMessageThatWasNotSent(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{
		mutex: sync.Mutex{}, calls: nil, failures: map[int]error{0: errRefused}, nextID: 0,
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}

	var reported []error

	queue := newSendQueue(
		sent, timeSource, func(err error) { reported = append(reported, err) },
		func(int64, int64) {}, func(int64) {},
	)

	receipt, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: textPermission, Format: FormatPlain, Urgent: true,
		Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	err = queue.Revise(receipt, Revision{Text: textDecided, Rows: nil, Format: FormatPlain})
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
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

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

	if len(sent.calls) != 22 || sent.calls[21].text != textClose || sent.calls[20].text == textClose {
		t.Fatalf("calls = %+v, want the close after the last message", sent.calls)
	}
}

func TestQueueReopensAndRenamesTheTopicAfterTheMessagesBeforeIt(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	_ = queue.enqueue(newItem(1, 7, []string{"a"}, levelMessage))

	reopenErr := queue.ReopenTopic(1, 7)
	renameErr := queue.RenameTopic(1, 7, "New name", nil)

	queue.process(t.Context())

	texts := make([]string, 0, len(sent.calls))
	for _, call := range sent.calls {
		texts = append(texts, call.text)
	}

	want := []string{"a", textReopen, textRename + "New name"}

	if reopenErr != nil || renameErr != nil || !slices.Equal(texts, want) {
		t.Fatalf("calls = %q, %v, %v, want %q", texts, reopenErr, renameErr, want)
	}
}

func TestSendQueueCarriesThreadAndKeyboardOnTheWire(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var path string

	var body map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		mutex.Lock()
		defer mutex.Unlock()

		path = req.URL.Path
		_ = json.Unmarshal(data, &body)

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":42}}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)
	queue := newSendQueue(client, systemClock{}, func(error) {}, func(int64, int64) {}, func(int64) {})
	rows := [][]Button{{{Text: "Allow", Data: "a:1"}, {Text: "Refuse", Data: "r:1"}}}

	receipt, err := queue.Send(Outgoing{
		ChatID: -1001, ThreadID: 55, Text: "hello", Format: FormatPlain, Urgent: true,
		Silent: false, ReplyTo: 0, Rows: rows,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	mutex.Lock()
	defer mutex.Unlock()

	if receipt.messageID() != 42 || path != "/bot123:tok/sendMessage" {
		t.Fatalf("message id = %d, path = %q", receipt.messageID(), path)
	}

	if body["chat_id"] != float64(-1001) || body["message_thread_id"] != float64(55) ||
		body["text"] != "hello" {
		t.Fatalf("body = %v", body)
	}

	markup, marshalErr := json.Marshal(body["reply_markup"])
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}

	want := `{"inline_keyboard":[[{"callback_data":"a:1","text":"Allow"},` +
		`{"callback_data":"r:1","text":"Refuse"}]]}`

	if string(markup) != want {
		t.Fatalf("reply_markup = %s, want %s", markup, want)
	}
}

func TestSendQueueSplitsLongTextAtLineBreakWithTheKeyboardOnTheLastPart(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var bodies []map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		var body map[string]any

		_ = json.Unmarshal(data, &body)

		mutex.Lock()
		defer mutex.Unlock()

		bodies = append(bodies, body)

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":1}}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)
	queue := newSendQueue(client, systemClock{}, func(error) {}, func(int64, int64) {}, func(int64) {})
	first := strings.Repeat("a", 4000)
	second := strings.Repeat("b", 3000)
	rows := [][]Button{{{Text: "Allow", Data: "a:1"}}}

	_, err := queue.Send(Outgoing{
		ChatID: -1001, ThreadID: 55, Text: first + "\n" + second,
		Format: FormatPlain, Urgent: false,
		Silent: false, ReplyTo: 0,
		Rows: rows,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	mutex.Lock()
	defer mutex.Unlock()

	if len(bodies) != 2 || bodies[0]["text"] != first || bodies[1]["text"] != second {
		t.Fatalf("bodies = %d, want 2 parts split at the line break", len(bodies))
	}

	_, firstSilent := bodies[0]["disable_notification"]
	_, firstKeyboard := bodies[0]["reply_markup"]

	if firstSilent || firstKeyboard || bodies[1]["disable_notification"] != true ||
		bodies[1]["reply_markup"] == nil || bodies[1]["message_thread_id"] != float64(55) {
		t.Fatalf("bodies = %v, want the later part silent with the keyboard", bodies)
	}
}

func TestQueueSendsAnUrgentEditWithButtonsBeforeAWaitingProgressChange(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	progress := NewProgress(1, 0, nil)
	progress.messageID = 50

	receipt, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: "question", Format: FormatPlain, Urgent: true,
		Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	queue.Update(progress, textProgress, ProgressWorking, nil)

	rows := [][]Button{{{Text: "Blue", Data: "q:1:0:1"}}}

	err = queue.Revise(receipt, Revision{Text: "next", Rows: rows, Format: FormatPlain})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	if len(sent.calls) != 3 || sent.calls[1].text != "next" || sent.calls[1].messageID != 101 ||
		len(sent.calls[1].rows) != 1 || sent.calls[1].rows[0][0].Data != "q:1:0:1" ||
		sent.calls[2].text != textProgress {
		t.Fatalf("calls = %+v, want the edit with its buttons before the progress change", sent.calls)
	}
}

func TestQueueCarriesButtonsOnEachWorkingChangeAndNoneOnTheFinalState(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	progress := NewProgress(1, 0, nil)
	rows := [][]Button{{{Text: "Stop", Data: "x:1:1"}}}

	queue.Update(progress, "one", ProgressWorking, rows)
	queue.process(t.Context())
	timeSource.Advance(progressGap)
	queue.Update(progress, textTwo, ProgressWorking, rows)
	queue.process(t.Context())
	timeSource.Advance(progressGap)
	queue.Update(progress, "stopped", ProgressStopped, nil)
	queue.process(t.Context())

	if len(sent.calls) != 3 || len(sent.calls[0].rows) != 1 || len(sent.calls[1].rows) != 1 ||
		sent.calls[1].messageID == 0 || len(sent.calls[2].rows) != 0 {
		t.Fatalf("calls = %+v, want the Stop button on the working changes and none at the end",
			sent.calls)
	}
}

func TestNoteEditsTheLastPartWithTheNoteAndNoButtons(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	receipt, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: "**Plan** <b>", Format: FormatMarkdown, Urgent: false,
		Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	err = queue.Note(receipt, "Approved. Mode: Auto.")
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	last := sent.calls[len(sent.calls)-1]
	if last.text != "<b>Plan</b> &lt;b&gt;\n\nApproved. Mode: Auto." || !last.formatted ||
		len(last.rows) != 0 {
		t.Fatalf("call = %+v, want the formatted last part, the note and no buttons", last)
	}
}

func TestNoteCutsALongLastPartSoThatItFitsWithTheNote(t *testing.T) {
	t.Parallel()

	lines := make([]string, 0, 80)
	for range 80 {
		lines = append(lines, strings.Repeat("x", 49))
	}

	text := strings.Join(lines, "\n\n")
	note := "Approved. Mode: Auto."

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	receipt, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: text, Format: FormatMarkdown, Urgent: false,
		Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	err = queue.Note(receipt, note)
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	last := sent.calls[len(sent.calls)-1]
	if !strings.HasSuffix(last.text, "\n\n"+note) || visibleUnits(last.text) > messageLimit ||
		!strings.HasPrefix(last.text, "xxxx") || len(last.text) < 3000 {
		t.Fatalf("text has %d units, want the cut last part with the note within the limit",
			visibleUnits(last.text))
	}
}

func TestNoteKeepsTheLastSentPartWhenAnEmptyFenceFollowsIt(t *testing.T) {
	t.Parallel()

	lines := make([]string, 0, 79)
	for range 78 {
		lines = append(lines, strings.Repeat("x", 49))
	}

	lines = append(lines, strings.Repeat("x", 118))

	text := strings.Join(lines, "\n\n") + "\n\n```\n```"
	note := "Approved. Mode: Auto."

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	receipt, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: text, Format: FormatMarkdown, Urgent: false,
		Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	err = queue.Note(receipt, note)
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	last := sent.calls[len(sent.calls)-1]
	if !strings.HasSuffix(last.text, "\n\n"+note) || visibleUnits(last.text) > messageLimit ||
		!strings.HasPrefix(last.text, "xxxx") {
		t.Fatalf("text = %.80q, want the cut last sent part with the note", last.text)
	}
}

func TestQueueDeletesTopicsBehindMessagesAndWaitsButNotBehindTheWindow(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	queue.chats[1] = &chatQueue{
		calls: nil, pausedUntil: timeSource.Now().Add(time.Second), uploading: nil,
		lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	_ = queue.enqueue(newItem(1, 7, []string{textMessage}, levelMessage))

	for thread := range int64(25) {
		err := queue.DeleteTopic(1, 100+thread, func(error) {})
		if err != nil {
			t.Fatal(err)
		}
	}

	first, _ := queue.process(t.Context())

	timeSource.Advance(time.Second)

	queue.process(t.Context())

	texts := sent.texts()

	if first != time.Second || len(texts) != 26 || texts[0] != textMessage || texts[1] != textDelete ||
		texts[25] != textDelete {
		t.Fatalf("waited %v and sent %q, want the message and 25 deletions", first, texts)
	}
}

func TestQueueKeepsTopicProbesOutsideTheWindowAndHoldsThemForATelegramWait(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	sent.failures[0] = &tooManyError{wait: 2 * time.Second}

	for thread := range int64(25) {
		err := queue.ProbeTopic(1, 100+thread, func(error) {})
		if err != nil {
			t.Fatal(err)
		}
	}

	first, _ := queue.process(t.Context())
	afterWait := len(sent.texts())

	timeSource.Advance(2 * time.Second)

	second, _ := queue.process(t.Context())

	if first != 2*time.Second || afterWait != 1 || second != 0 || len(sent.texts()) != 26 {
		t.Fatalf("waits %v, %v and calls %d, %d, want a Telegram wait after the first call and "+
			"then all probes with no window wait", first, second, afterWait, len(sent.texts()))
	}
}

func TestQueueSendsAMessageBeforeTheProbesQueuedAheadOfIt(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	for thread := range int64(30) {
		err := queue.ProbeTopic(1, 100+thread, func(error) {})
		if err != nil {
			t.Fatal(err)
		}
	}

	_, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: textMessage, Format: FormatPlain, Urgent: false,
		Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	texts := sent.texts()

	if len(texts) != 31 || texts[0] != textMessage || texts[1] != textProbe {
		t.Fatalf("sent %q, want the message first and then 30 probes", texts)
	}
}

func TestQueueHoldsAProbeBehindAProgressChangeThatTheWindowHolds(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	progress := NewProgress(1, 0, nil)
	progress.messageID = 50

	used := make([]time.Time, 15)
	for index := range used {
		used[index] = timeSource.Now()
	}

	queue.chats[1] = &chatQueue{
		calls: used, pausedUntil: time.Time{}, uploading: nil, lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	queue.Update(progress, textProgress, ProgressWorking, nil)

	err := queue.ProbeTopic(1, 7, func(error) {})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	held := sent.texts()

	timeSource.Advance(time.Minute)
	queue.process(t.Context())

	texts := sent.texts()

	if len(held) != 0 || len(texts) != 2 || texts[0] != textProgress || texts[1] != textProbe {
		t.Fatalf("sent %q then %q, want nothing while the window holds the change, "+
			"then the change before the probe", held, texts)
	}
}

func TestQueueReportsTheOutcomeOfATopicProbeToItsCallerOnly(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}

	var reported []error

	queue := newSendQueue(
		sent, timeSource, func(err error) { reported = append(reported, err) },
		func(int64, int64) {}, func(int64) {},
	)
	sent.failures[0] = &apiError{code: 400, description: textThreadGone}
	sent.failures[1] = &apiError{code: 400, description: "Bad Request: not enough rights"}

	var outcomes []error

	for thread := range int64(2) {
		err := queue.ProbeTopic(1, 7+thread, func(err error) { outcomes = append(outcomes, err) })
		if err != nil {
			t.Fatal(err)
		}
	}

	queue.process(t.Context())

	if len(outcomes) != 2 || !errors.Is(outcomes[0], ErrTopicGone) || outcomes[1] == nil ||
		len(reported) != 0 {
		t.Fatalf("callers heard %v and the report got %v, want both outcomes to the callers only",
			outcomes, reported)
	}
}

func TestQueueReportsAGoneTopicToTheCallerAndNotToTheErrorReport(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}

	var reported []error

	queue := newSendQueue(
		sent, timeSource, func(err error) { reported = append(reported, err) },
		func(int64, int64) {}, func(int64) {},
	)
	sent.failures[0] = &apiError{code: 400, description: textThreadGone}
	sent.failures[1] = &apiError{code: 400, description: "Bad Request: not enough rights"}

	var outcomes []error

	for thread := range int64(2) {
		err := queue.DeleteTopic(1, 7+thread, func(err error) { outcomes = append(outcomes, err) })
		if err != nil {
			t.Fatal(err)
		}
	}

	queue.process(t.Context())

	if len(outcomes) != 2 || !errors.Is(outcomes[0], ErrTopicGone) ||
		errors.Is(outcomes[1], ErrTopicGone) || len(reported) != 1 ||
		errors.Is(reported[0], ErrTopicGone) {
		t.Fatalf("callers heard %v and the report got %v, want the gone topic only to its caller",
			outcomes, reported)
	}
}

func TestQueueReportsTheMessageIDOfTheFirstProgressSend(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	var reported []int64

	progress := NewProgress(1, 0, func(id int64) { reported = append(reported, id) })

	queue.Update(progress, "first", ProgressWorking, nil)
	queue.process(t.Context())
	timeSource.Advance(progressGap)
	queue.Update(progress, "second", ProgressWorking, nil)
	queue.process(t.Context())

	if len(reported) != 1 || reported[0] != progress.messageID || reported[0] == 0 {
		t.Fatalf("reported %v, want the id of the first send once", reported)
	}
}

func TestQueueRemovesTheButtonsOfAMessageByItsID(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	err := queue.ClearButtons(1, 77)
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	if len(sent.calls) != 1 || sent.calls[0].messageID != 77 || sent.calls[0].chatID != 1 ||
		sent.calls[0].text != textClearButtons {
		t.Fatalf("calls = %+v, want the buttons of message 77 removed", sent.calls)
	}
}

func TestQueueEditsAMessageByItsID(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	err := queue.EditMessage(1, 77, "Stopped")
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	if len(sent.calls) != 1 || sent.calls[0].messageID != 77 || sent.calls[0].text != "Stopped" ||
		sent.calls[0].chatID != 1 {
		t.Fatalf("calls = %+v, want one edit of message 77", sent.calls)
	}
}

func TestQueueTellsWhenAMessageGoesToATopicThatIsGone(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}

	var reported []error

	var gone [][2]int64

	queue := newSendQueue(
		sent, timeSource, func(err error) { reported = append(reported, err) },
		func(chatID, threadID int64) { gone = append(gone, [2]int64{chatID, threadID}) },
		func(int64) {},
	)
	sent.failures[0] = &apiError{code: 400, description: textThreadGone}

	_ = queue.enqueue(newItem(5, 9, []string{textMessage}, levelMessage))
	queue.process(t.Context())

	if len(gone) != 1 || gone[0] != [2]int64{5, 9} || len(reported) != 0 {
		t.Fatalf("gone topics = %v and reports = %v, want the topic once and no report", gone, reported)
	}
}

func TestQueueTellsWhenAMessageGoesToAChatThatIsGone(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}

	var reported []error

	var goneChats []int64

	queue := newSendQueue(
		sent, timeSource, func(err error) { reported = append(reported, err) }, func(int64, int64) {},
		func(chatID int64) { goneChats = append(goneChats, chatID) },
	)

	sent.failures[0] = &apiError{code: 400, description: textChatGone}

	_ = queue.enqueue(newItem(5, 9, []string{textMessage}, levelMessage))
	queue.process(t.Context())

	if len(goneChats) != 1 || goneChats[0] != 5 || len(reported) != 0 {
		t.Fatalf("gone chats = %v and reports = %v, want the chat once and no report",
			goneChats, reported)
	}
}

func TestQueueReportsAGoneChatToTheCallerOfADeletionOnly(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}

	var reported []error

	queue := newSendQueue(
		sent, timeSource, func(err error) { reported = append(reported, err) },
		func(int64, int64) {}, func(int64) {},
	)
	sent.failures[0] = &apiError{code: 400, description: textChatGone}

	var outcome error

	err := queue.DeleteTopic(1, 7, func(err error) { outcome = err })
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	if !errors.Is(outcome, ErrChatGone) || len(reported) != 0 {
		t.Fatalf("caller heard %v and the report got %v, want the gone chat only to its caller",
			outcome, reported)
	}
}

func TestQueueSplitsALongMarkdownTextWithLinksAndKeepsEachLink(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	lines := make([]string, 0, 200)
	for index := range 200 {
		lines = append(lines, fmt.Sprintf(
			"[Item number %d](https://t.me/c/1/%d) and some words", index, index,
		))
	}

	_, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 0, Text: strings.Join(lines, "\n"),
		Format: FormatMarkdown, Urgent: false,
		Silent: false, ReplyTo: 0,
		Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	links := 0
	for _, call := range sent.calls {
		links += strings.Count(call.text, "https://t.me/c/1/")
	}

	if len(sent.calls) < 2 || links != 200 {
		t.Fatalf("sent %d messages with %d links, want more than one message and all 200 links",
			len(sent.calls), links)
	}
}

func TestQueueCreatesTheTopicsInOrderAndWaitsOutATelegramWait(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	sent.failures[5] = &tooManyError{wait: 35 * time.Second}

	created := make([]int64, 0, 30)
	failures := make([]error, 0)

	for index := range 30 {
		err := queue.CreateTopic(1, "topic "+strconv.Itoa(index), func(threadID int64, err error) {
			created = append(created, threadID)

			if err != nil {
				failures = append(failures, err)
			}
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	wait, _ := queue.process(t.Context())
	before := len(created)

	timeSource.Advance(wait)
	queue.process(t.Context())

	texts := sent.texts()

	if before != 5 || wait != 35*time.Second || len(created) != 30 || len(failures) != 0 ||
		len(texts) != 31 || texts[5] != textCreate+"topic 5" || texts[6] != textCreate+"topic 5" ||
		texts[30] != textCreate+"topic 29" || created[29] != 530 {
		t.Fatalf(
			"created %d then %d after the wait %v, failures %v, calls %q",
			before, len(created), wait, failures, texts,
		)
	}
}

func TestQueueGivesTheErrorOfAFailedTopicCreationToItsCallerOnly(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{
		mutex: sync.Mutex{}, calls: nil, failures: map[int]error{0: errRefused}, nextID: 0,
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	reported := 0
	queue := newSendQueue(
		sent, timeSource, func(error) { reported++ }, func(int64, int64) {}, func(int64) {},
	)

	var got error

	err := queue.CreateTopic(1, "topic", func(_ int64, err error) { got = err })
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	if !errors.Is(got, errRefused) || reported != 0 {
		t.Fatalf("caller error = %v, reported = %d, want the error for the caller only", got, reported)
	}
}

func TestQueueDoesNotSendAQueuedTopicCreationWhenItCloses(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	var got error

	err := queue.CreateTopic(1, "topic", func(_ int64, err error) { got = err })
	if err != nil {
		t.Fatal(err)
	}

	_ = queue.enqueue(newItem(1, 0, []string{textMessage}, levelMessage))

	queue.Close()
	queue.flush(t.Context())

	texts := sent.texts()
	if !errors.Is(got, errQueueClosed) || len(texts) != 1 || texts[0] != textMessage {
		t.Fatalf("sent %q, caller error %v, want the message only and errQueueClosed", texts, got)
	}
}

func TestQueueSendsASilentReplyToTheMessageThatItNames(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	_, err := queue.Send(Outgoing{
		ChatID: -1001, ThreadID: 55, Text: waitsText,
		Format: FormatPlain, Urgent: false, Silent: true,
		ReplyTo: 777, Rows: nil,
	})

	queue.process(t.Context())

	sent.mutex.Lock()
	defer sent.mutex.Unlock()

	if err != nil || len(sent.calls) != 1 {
		t.Fatalf("Send() = %v, calls = %d", err, len(sent.calls))
	}

	got := sent.calls[0]
	if got.replyTo != 777 || !got.silent || got.threadID != 55 || got.text != "Waits" {
		t.Fatalf("delivery = %+v, want a silent reply to 777 in thread 55", got)
	}
}

func TestQueueKeepsAFileInItsPlaceAmongMessagesAndCountsItInTheWindow(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	var finished []error

	_ = queue.enqueue(newItem(1, 5, []string{"before"}, levelMessage))
	sendErr := queue.SendFile(
		1, 5, "/a/chart.png", "caption", true, time.Now().Add(time.Hour),
		func(err error) { finished = append(finished, err) },
	)
	_ = queue.enqueue(newItem(1, 5, []string{"after"}, levelMessage))

	for range 18 {
		_ = queue.enqueue(newItem(1, 5, []string{"more"}, levelMessage))
	}

	queue.process(t.Context())
	queue.uploads.Wait()

	wait, _ := queue.process(t.Context())

	texts := sent.texts()

	if sendErr != nil || len(texts) != 20 || wait != time.Minute {
		t.Fatalf("sent %d, waits %v, error %v, want the window of 20 used", len(texts), wait, sendErr)
	}

	if texts[0] != "before" || texts[1] != textFile+"/a/chart.png" || texts[2] != "after" {
		t.Fatalf("texts = %q, want the file between the two messages", texts[:3])
	}

	if len(finished) != 1 || finished[0] != nil {
		t.Fatalf("finished = %v, want one report of success", finished)
	}
}

func TestQueueReportsAFileThatTelegramRefuses(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{
		mutex: sync.Mutex{}, calls: nil, failures: map[int]error{0: errRefused}, nextID: 0,
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	var finished []error

	_ = queue.SendFile(1, 5, "/a/log.txt", "", false, time.Now().Add(time.Hour), func(err error) {
		finished = append(finished, err)
	})

	queue.process(t.Context())
	queue.uploads.Wait()

	if len(finished) != 1 || !errors.Is(finished[0], errRefused) {
		t.Fatalf("finished = %v, want the refusal", finished)
	}
}

type holdingSender struct {
	*fakeSender

	release chan struct{}
	started chan struct{}
}

func (h *holdingSender) upload(
	ctx context.Context, chatID, threadID int64, file outgoingFile,
) (int64, error) {
	h.started <- struct{}{}

	<-h.release

	return h.fakeSender.upload(ctx, chatID, threadID, file)
}

const (
	textBehindFile = "behind the file"
	textElsewhere  = "elsewhere"
)

func TestQueueGoesOnInOtherChatsWhileAFileUploads(t *testing.T) {
	t.Parallel()

	inner := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	sent := &holdingSender{
		fakeSender: inner, release: make(chan struct{}), started: make(chan struct{}, 1),
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	_ = queue.SendFile(1, 5, "/a/big.log", "", false, time.Now().Add(time.Hour), func(error) {})
	_ = queue.enqueue(newItem(1, 5, []string{textBehindFile}, levelMessage))
	_ = queue.enqueue(newItem(2, 6, []string{textElsewhere}, levelMessage))

	queue.process(t.Context())

	during := inner.texts()

	close(sent.release)
	queue.uploads.Wait()
	queue.process(t.Context())

	after := inner.texts()

	if len(during) != 1 || during[0] != textElsewhere {
		t.Fatalf("while the file uploads: %q, want only the message of the other chat", during)
	}

	if len(after) != 3 || after[1] != textFile+"/a/big.log" || after[2] != textBehindFile {
		t.Fatalf("after the upload: %q, want the file and then the message behind it", after)
	}
}

func TestQueueGoesOnInOtherTopicsOfTheChatWhileAFileUploads(t *testing.T) {
	t.Parallel()

	inner := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	sent := &holdingSender{
		fakeSender: inner, release: make(chan struct{}), started: make(chan struct{}, 1),
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	_ = queue.SendFile(1, 5, "/a/big.log", "", false, time.Now().Add(time.Hour), func(error) {})
	_ = queue.enqueue(newItem(1, 5, []string{textBehindFile}, levelMessage))
	_ = queue.enqueue(newItem(1, 6, []string{"other topic"}, levelMessage))
	_ = queue.enqueue(newItem(1, 6, []string{"allow or refuse"}, levelPermission))

	queue.process(t.Context())

	during := inner.texts()

	close(sent.release)
	queue.uploads.Wait()
	queue.process(t.Context())

	after := inner.texts()

	if len(during) != 2 || during[0] != "allow or refuse" || during[1] != "other topic" {
		t.Fatalf("while the file uploads: %q, want the other topic to go on", during)
	}

	if len(after) != 4 || after[2] != textFile+"/a/big.log" || after[3] != textBehindFile {
		t.Fatalf("after the upload: %q, want the message behind the file last", after)
	}
}

func TestQueueSendsProbesAndTopicCallsOfOtherTopicsWhileAFileUploads(t *testing.T) {
	t.Parallel()

	inner := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	sent := &holdingSender{
		fakeSender: inner, release: make(chan struct{}), started: make(chan struct{}, 1),
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	_ = queue.SendFile(1, 5, "/a/big.log", "", false, time.Now().Add(time.Hour), func(error) {})
	_ = queue.enqueue(newItem(1, 5, []string{textBehindFile}, levelMessage))
	_ = queue.ProbeTopic(1, 6, func(error) {})
	_ = queue.CreateTopic(1, "new", func(int64, error) {})
	_ = queue.RenameTopic(1, 6, "renamed", func(error) {})

	queue.process(t.Context())

	during := inner.texts()

	close(sent.release)
	queue.uploads.Wait()
	queue.process(t.Context())

	after := inner.texts()

	want := []string{textCreate + "new", textRename + "renamed", textProbe}

	if !slices.Equal(during, want) {
		t.Fatalf("while the file uploads: %q, want %q", during, want)
	}

	if len(after) != 5 || after[3] != textFile+"/a/big.log" || after[4] != textBehindFile {
		t.Fatalf("after the upload: %q, want the file and then the message behind it", after)
	}
}

func TestQueueSendsTopicCallsOfOtherTopicsWhileANoteOfTheUploadingTopicWaits(t *testing.T) {
	t.Parallel()

	inner := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	sent := &holdingSender{
		fakeSender: inner, release: make(chan struct{}), started: make(chan struct{}, 1),
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	_ = queue.SendFile(1, 5, "/a/big.log", "", false, time.Now().Add(time.Hour), func(error) {})

	queue.process(t.Context())

	<-sent.started

	receipt, err := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 5, Text: textBehindFile, Format: FormatPlain, Urgent: true,
		Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	err = queue.Note(receipt, "Approved.")
	if err != nil {
		t.Fatal(err)
	}

	_ = queue.ProbeTopic(1, 6, func(error) {})
	_ = queue.CreateTopic(1, "new", func(int64, error) {})
	_ = queue.RenameTopic(1, 6, "renamed", func(error) {})

	queue.process(t.Context())

	during := inner.texts()

	close(sent.release)
	queue.uploads.Wait()

	want := []string{textCreate + "new", textRename + "renamed", textProbe}

	if !slices.Equal(during, want) {
		t.Fatalf("while the file uploads: %q, want %q", during, want)
	}
}

func TestQueueDropsAFileThatWaitsBehindAnUploadWhenItCloses(t *testing.T) {
	t.Parallel()

	inner := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	sent := &holdingSender{
		fakeSender: inner, release: make(chan struct{}), started: make(chan struct{}, 2),
	}
	queue := newSendQueue(
		sent, &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)},
		func(error) {}, func(int64, int64) {}, func(int64) {},
	)

	var mutex sync.Mutex

	finished := map[string]error{}

	for _, path := range []string{"/a/first.log", "/a/second.log"} {
		_ = queue.SendFile(1, 5, path, "", false, time.Now().Add(time.Hour), func(err error) {
			mutex.Lock()
			defer mutex.Unlock()

			finished[path] = err
		})
	}

	done := make(chan struct{})

	go func() {
		queue.Run(t.Context())
		close(done)
	}()

	<-sent.started

	queue.Close()

	for {
		mutex.Lock()
		_, dropped := finished["/a/second.log"]
		mutex.Unlock()

		if dropped {
			break
		}

		time.Sleep(time.Millisecond)
	}

	close(sent.release)

	<-done

	mutex.Lock()
	defer mutex.Unlock()

	if finished["/a/first.log"] != nil || !errors.Is(finished["/a/second.log"], errQueueClosed) ||
		len(inner.texts()) != 1 {
		t.Fatalf("finished = %v, sent %q, want the first sent and the second dropped",
			finished, inner.texts())
	}
}

func TestQueueDoesNotUploadAFileThatPassedItsDeadline(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	var finished []error

	_ = queue.SendFile(1, 5, "/a/old.log", "", false, time.Unix(999, 0), func(err error) {
		finished = append(finished, err)
	})

	queue.process(t.Context())
	queue.uploads.Wait()

	if len(finished) != 1 || !errors.Is(finished[0], errTooSlow) || len(sent.texts()) != 0 {
		t.Fatalf("finished = %v, sent %q, want the file refused as too slow", finished, sent.texts())
	}
}

func TestQueueHoldsTheEditOfAMessageBehindAnUploadOfItsTopic(t *testing.T) {
	t.Parallel()

	inner := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	sent := &holdingSender{
		fakeSender: inner, release: make(chan struct{}), started: make(chan struct{}, 1),
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	errs := make(chan error, 4)
	queue := newSendQueue(
		sent, timeSource, func(err error) { errs <- err }, func(int64, int64) {}, func(int64) {},
	)

	_ = queue.SendFile(1, 5, "/a/big.log", "", false, time.Now().Add(time.Hour), func(error) {})

	queue.process(t.Context())

	receipt, sendErr := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 5, Text: "allow it", Format: FormatPlain, Urgent: true, Silent: false,
		ReplyTo: 0, Rows: nil,
	})
	noteErr := queue.Note(receipt, "Settled.")

	queue.process(t.Context())

	during := inner.texts()

	close(sent.release)
	queue.uploads.Wait()
	queue.process(t.Context())

	after := inner.texts()

	if sendErr != nil || noteErr != nil || len(during) != 0 {
		t.Fatalf("while the file uploads: %q, want nothing of the topic", during)
	}

	if len(after) != 3 || after[0] != textFile+"/a/big.log" || after[1] != "allow it" ||
		!strings.Contains(after[2], "Settled.") {
		t.Fatalf("after the upload: %q, want the file, the message and then its edit", after)
	}

	if len(errs) != 0 {
		t.Fatalf("reported %v, want no failure", <-errs)
	}
}

func TestQueueReportsThatAnUploadStillRunsWhileMessagesWaitBehindIt(t *testing.T) {
	t.Parallel()

	inner := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	sent := &holdingSender{
		fakeSender: inner, release: make(chan struct{}), started: make(chan struct{}, 1),
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	_ = queue.SendFile(1, 5, "/a/big.log", "", false, time.Now().Add(time.Hour), func(error) {})
	_ = queue.enqueue(newItem(1, 5, []string{textBehindFile}, levelMessage))

	wait, busy := queue.process(t.Context())

	close(sent.release)
	queue.uploads.Wait()

	waitAfter, busyAfter := queue.process(t.Context())

	if wait != 0 || !busy || waitAfter != 0 || busyAfter {
		t.Fatalf("while uploading: wait %v busy %v; after: wait %v busy %v, want busy then idle",
			wait, busy, waitAfter, busyAfter)
	}

	if texts := inner.texts(); len(texts) != 2 || texts[1] != textBehindFile {
		t.Fatalf("sent %q, want the message behind the file after the upload", texts)
	}
}

func TestQueueSendsTheMessagesBehindAnUploadWhenItCloses(t *testing.T) {
	t.Parallel()

	inner := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	sent := &holdingSender{
		fakeSender: inner, release: make(chan struct{}), started: make(chan struct{}, 1),
	}
	queue := newSendQueue(
		sent, &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)},
		func(error) {}, func(int64, int64) {}, func(int64) {},
	)

	_ = queue.SendFile(1, 5, "/a/big.log", "", false, time.Now().Add(time.Hour), func(error) {})
	_ = queue.enqueue(newItem(1, 5, []string{textBehindFile}, levelMessage))

	done := make(chan struct{})

	go func() {
		queue.Run(t.Context())
		close(done)
	}()

	<-sent.started

	queue.Close()
	close(sent.release)

	<-done

	if texts := inner.texts(); len(texts) != 2 || texts[1] != textBehindFile {
		t.Fatalf("sent %q, want the message behind the file sent at close", texts)
	}
}

func TestQueueCountsARunningUploadInTheWindow(t *testing.T) {
	t.Parallel()

	inner := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	sent := &holdingSender{
		fakeSender: inner, release: make(chan struct{}), started: make(chan struct{}, 1),
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	_ = queue.SendFile(1, 5, "/a/big.log", "", false, time.Now().Add(time.Hour), func(error) {})

	for range 25 {
		_ = queue.enqueue(newItem(1, 6, []string{textElsewhere}, levelMessage))
	}

	wait, _ := queue.process(t.Context())

	during := len(inner.texts())

	close(sent.release)
	queue.uploads.Wait()

	if during != windowSize-1 || wait != windowSpan {
		t.Fatalf("sent %d during the upload, wait %v, want %d and the window", during, wait, windowSize-1)
	}
}

func TestQueueTakesAnUploadOutOfTheWindowWhenTelegramAsksToWait(t *testing.T) {
	t.Parallel()

	inner := &fakeSender{
		mutex: sync.Mutex{}, calls: nil, failures: map[int]error{0: &tooManyError{wait: time.Minute}},
		nextID: 0,
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(inner, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	_ = queue.SendFile(1, 5, "/a/big.log", "", false, time.Now().Add(time.Hour), func(error) {})

	queue.process(t.Context())
	queue.uploads.Wait()

	queue.mutex.Lock()
	defer queue.mutex.Unlock()

	chat := queue.chats[1]

	if len(chat.calls) != 0 || len(chat.lists[levelMessage]) != 1 {
		t.Fatalf("calls %v, waiting %d, want the upload out of the window and back in the list",
			chat.calls, len(chat.lists[levelMessage]))
	}
}

func TestQueueSendsTheTextAnswerBeforeTheVoiceMessage(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	queue := newSendQueue(
		sent, &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}, func(error) {},
		func(int64, int64) {}, func(int64) {},
	)

	_, sendErr := queue.Send(Outgoing{
		ChatID: 1, ThreadID: 5, Text: "the answer", Format: FormatPlain, Urgent: false, Silent: false,
		ReplyTo: 0, Rows: nil,
	})
	voiceErr := queue.SendVoice(1, 5, "/a/voice.ogg", "", time.Unix(2000, 0), func(error) {})

	queue.Close()
	queue.Run(t.Context())

	got := sent.texts()
	if errors.Join(sendErr, voiceErr) != nil ||
		!slices.Equal(got, []string{"the answer", textFile + "/a/voice.ogg"}) {
		t.Fatalf("sent %q, %v %v", got, sendErr, voiceErr)
	}
}

func TestQueueSendsAnAnswerAndARequestBeforeAWaitingStatusEdit(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	status := NewStatusMessage(1, 0, 50, "", func(int64, string) {})

	queue.UpdateStatus(status, textStatus)
	_ = queue.enqueue(newItem(1, 0, []string{textAnswer}, levelMessage))
	_ = queue.enqueue(newItem(1, 0, []string{textPermission}, levelPermission))
	queue.process(t.Context())

	texts := sent.texts()

	if !slices.Equal(texts, []string{textPermission, textAnswer, textStatus}) {
		t.Fatalf("sent %q, want the request and the answer before the status", texts)
	}
}

func TestQueueGivesOneEditWithTheLatestStatusAndTellsWhatItDelivered(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	var delivered []string

	status := NewStatusMessage(1, 0, 50, "", func(messageID int64, text string) {
		delivered = append(delivered, strconv.FormatInt(messageID, 10)+" "+text)
	})

	queue.UpdateStatus(status, "one <a>")
	queue.UpdateStatus(status, "two <a>")
	queue.process(t.Context())

	calls := sent.calls

	if len(calls) != 1 || calls[0].messageID != 50 || calls[0].text != "two <a>" ||
		calls[0].formatted || !slices.Equal(delivered, []string{"50 two <a>"}) {
		t.Fatalf("calls = %+v, delivered %q, want one plain edit of the latest text", calls, delivered)
	}
}

func TestQueueSendsTheFirstStatusSilentlyBeforeAMessageThatCameAfterIt(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	var delivered []int64

	status := NewStatusMessage(1, 5, 0, "", func(messageID int64, _ string) {
		delivered = append(delivered, messageID)
	})

	queue.UpdateStatus(status, textStatus)
	_ = queue.enqueue(newItem(1, 5, []string{textMessage}, levelMessage))
	queue.process(t.Context())

	calls := sent.calls

	if len(calls) != 2 || calls[0].text != textStatus || !calls[0].silent ||
		calls[0].messageID != 0 || !slices.Equal(delivered, []int64{101}) {
		t.Fatalf("calls = %+v, delivered %v, want the silent status first", calls, delivered)
	}
}

func TestQueueDoesNotRepeatAStatusEditThatTelegramRefuses(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{
		mutex: sync.Mutex{}, calls: nil, failures: map[int]error{0: errRefused}, nextID: 0,
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	status := NewStatusMessage(1, 0, 50, "", func(int64, string) {})

	queue.UpdateStatus(status, "one")
	queue.process(t.Context())
	queue.UpdateStatus(status, textTwo)
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 1 {
		t.Fatalf("sent %q, want one try", texts)
	}
}

func TestQueueDropsAWaitingStatusEditWhenTheShownTextComesBack(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	status := NewStatusMessage(1, 0, 50, "one", func(int64, string) {})

	queue.UpdateStatus(status, textTwo)
	queue.UpdateStatus(status, "one")
	queue.process(t.Context())

	if texts := sent.texts(); len(texts) != 0 {
		t.Fatalf("sent %q, want no edit", texts)
	}
}

func TestQueueSendsTheShownTextAgainWhenItComesBackWhileAnotherStatusEditIsSent(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	updating := &updatingSender{fakeSender: sent, during: nil}
	queue := newSendQueue(updating, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})
	status := NewStatusMessage(1, 0, 50, "one", func(int64, string) {})

	updating.during = func() {
		queue.UpdateStatus(status, "three")
		queue.UpdateStatus(status, "one")

		updating.during = func() {}
	}

	queue.UpdateStatus(status, textTwo)
	queue.process(t.Context())
	timeSource.Advance(3 * time.Second)
	queue.process(t.Context())

	if texts := sent.texts(); !slices.Equal(texts, []string{textTwo, "one"}) {
		t.Fatalf("sent %q, want %q and then the text that was shown before", texts, textTwo)
	}
}

func TestQueueCountsAPinAndADeletionInTheWindowAndReportsAFailure(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{
		mutex: sync.Mutex{}, calls: nil, failures: map[int]error{0: errRefused}, nextID: 0,
	}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}

	var reported []error

	queue := newSendQueue(sent, timeSource, func(err error) { reported = append(reported, err) },
		func(int64, int64) {}, func(int64) {})

	used := make([]time.Time, windowSize-2)
	for index := range used {
		used[index] = timeSource.Now()
	}

	queue.chats[1] = &chatQueue{
		calls: used, pausedUntil: time.Time{}, uploading: nil, lists: [levelCount][]*item{},
	}
	queue.order = []int64{1}

	_ = queue.PinMessage(1, 5, 40, func(error) {})
	_ = queue.DeleteMessage(1, 41)
	_ = queue.enqueue(newItem(1, 0, []string{textMessage}, levelMessage))

	wait, _ := queue.process(t.Context())

	texts := sent.texts()

	if !slices.Equal(texts, []string{textPin + "40", textUnsend + "41"}) || wait != time.Minute ||
		len(reported) != 1 {
		t.Fatalf("sent %q, waits %v, reported %v", texts, wait, reported)
	}
}
