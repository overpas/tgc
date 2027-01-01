package attached

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"time"

	"github.com/overpas/tgc/internal/session/owned"
)

const (
	idLength         = 12
	defaultPollWait  = 20 * time.Second
	defaultPresence  = 15 * time.Second
	defaultTakeWait  = 30 * time.Second
	defaultLiveCheck = time.Hour
)

type RefusalError struct {
	Text string
}

func (r RefusalError) Error() string {
	return r.Text
}

var (
	errNoAddOn = RefusalError{
		Text: "This session cannot take messages from Telegram yet. " +
			"At the desk, type /reload-plugins or start the session again.",
	}
	errSessionGone = errors.New("the session is not running")
)

type PromptResult int

const (
	PromptFailed PromptResult = iota
	PromptEntered
)

type promptTiming struct {
	pollWait  time.Duration
	presence  time.Duration
	takeWait  time.Duration
	liveCheck time.Duration
}

func defaultTiming() promptTiming {
	return promptTiming{
		pollWait: defaultPollWait, presence: defaultPresence, takeWait: defaultTakeWait,
		liveCheck: defaultLiveCheck,
	}
}

type CommandResult struct {
	Entered   bool
	Unknown   bool
	Text      string
	SessionID string
}

type offeredPrompt struct {
	id         string
	text       string
	command    string
	args       string
	done       func(CommandResult)
	timer      *time.Timer
	generation int
	stale      bool
}

func (p *offeredPrompt) disarm() {
	p.generation++

	if p.timer != nil {
		p.timer.Stop()

		p.timer = nil
	}
}

type promptLane struct {
	pending    []*offeredPrompt
	taken      map[string]*offeredPrompt
	waiting    int
	requestSeq int
	seen       time.Time
	wake       chan struct{}
	commands   []owned.Command
	listed     bool
	listing    int
	refresh    chan struct{}
}

func newPromptLane() *promptLane {
	return &promptLane{
		pending: nil, taken: map[string]*offeredPrompt{}, waiting: 0, requestSeq: 0, seen: time.Time{},
		wake: make(chan struct{}), commands: nil, listed: false, listing: 0,
		refresh: make(chan struct{}),
	}
}

func (l *promptLane) signal() {
	close(l.wake)

	l.wake = make(chan struct{})
}

func (l *promptLane) present(now time.Time, timing promptTiming) bool {
	return l.waiting > 0 || len(l.taken) > 0 ||
		!l.seen.IsZero() && now.Sub(l.seen) < timing.presence
}

func (l *promptLane) idle(now time.Time, timing promptTiming) bool {
	return len(l.pending) == 0 && l.listing == 0 && !l.present(now, timing)
}

type promptQueues struct {
	mutex  sync.Mutex
	lanes  map[string]*promptLane
	timing promptTiming
	alive  func(ctx context.Context, sessionID string) bool
}

func newPromptQueues(
	timing promptTiming, alive func(ctx context.Context, sessionID string) bool,
) *promptQueues {
	return &promptQueues{
		mutex: sync.Mutex{}, lanes: map[string]*promptLane{}, timing: timing, alive: alive,
	}
}

func (q *promptQueues) laneOf(sessionID string) *promptLane {
	current := q.lanes[sessionID]
	if current == nil {
		current = newPromptLane()
		q.lanes[sessionID] = current
	}

	return current
}

func (q *promptQueues) prune(now time.Time) {
	for sessionID, current := range q.lanes {
		if current.idle(now, q.timing) {
			delete(q.lanes, sessionID)
		}
	}
}

func (q *promptQueues) retime(sessionID string, current *promptLane) {
	for _, prompt := range current.pending {
		switch {
		case len(current.taken) > 0:
			prompt.disarm()
		case prompt.timer == nil:
			q.armTakeWait(sessionID, prompt)
		}
	}
}

func (q *promptQueues) startTakeWaitOfTaken(sessionID string, current *promptLane) {
	for _, prompt := range current.taken {
		if prompt.stale {
			continue
		}

		prompt.stale = true

		q.armTakeWait(sessionID, prompt)
	}
}

func (q *promptQueues) armTakeWait(sessionID string, prompt *offeredPrompt) {
	q.armTimer(prompt, q.timing.takeWait, func(generation int) {
		q.failUnserved(sessionID, prompt, generation)
	})
}

func (q *promptQueues) armLiveCheck(ctx context.Context, sessionID string, prompt *offeredPrompt) {
	q.armTimer(prompt, q.timing.liveCheck, func(generation int) {
		q.checkLive(ctx, sessionID, prompt, generation)
	})
}

func (q *promptQueues) armTimer(
	prompt *offeredPrompt, after time.Duration, fire func(generation int),
) {
	prompt.disarm()

	generation := prompt.generation

	prompt.timer = time.AfterFunc(after, func() { fire(generation) })
}

func (q *promptQueues) offer(sessionID, text string, done func(PromptResult)) error {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	current := q.lanes[sessionID]
	if current == nil || !current.present(time.Now(), q.timing) {
		return errNoAddOn
	}

	q.enqueue(sessionID, current, &offeredPrompt{
		id: rand.Text()[:idLength], text: text, command: "", args: "",
		done: func(result CommandResult) {
			if result.Entered {
				done(PromptEntered)
			} else {
				done(PromptFailed)
			}
		},
		timer: nil, generation: 0, stale: false,
	})

	return nil
}

func (q *promptQueues) enqueue(sessionID string, current *promptLane, prompt *offeredPrompt) {
	current.pending = append(current.pending, prompt)

	q.retime(sessionID, current)

	current.signal()
}

func (q *promptQueues) checkLive(
	ctx context.Context, sessionID string, prompt *offeredPrompt, generation int,
) {
	if q.keepsTaken(ctx, sessionID, prompt, generation) {
		q.mutex.Lock()
		defer q.mutex.Unlock()

		if prompt.generation == generation {
			q.armLiveCheck(ctx, sessionID, prompt)
		}

		return
	}

	q.failUnserved(sessionID, prompt, generation)
}

func (q *promptQueues) failUnserved(sessionID string, prompt *offeredPrompt, generation int) {
	q.mutex.Lock()

	current := q.lanes[sessionID]
	lost := false

	if current != nil && prompt.generation == generation {
		before := len(current.pending)

		current.pending = removePrompt(current.pending, prompt)
		lost = len(current.pending) < before

		if _, wasTaken := current.taken[prompt.id]; wasTaken {
			delete(current.taken, prompt.id)

			lost = true

			q.retime(sessionID, current)
		}
	}

	q.mutex.Unlock()

	if lost {
		prompt.done(failedResult())
	}
}

func (q *promptQueues) keepsTaken(
	ctx context.Context, sessionID string, prompt *offeredPrompt, generation int,
) bool {
	q.mutex.Lock()

	current := q.lanes[sessionID]
	waiting := current != nil && prompt.generation == generation && !prompt.stale &&
		current.taken[prompt.id] == prompt

	q.mutex.Unlock()

	return waiting && q.alive(ctx, sessionID)
}

func removePrompt(list []*offeredPrompt, prompt *offeredPrompt) []*offeredPrompt {
	for index, candidate := range list {
		if candidate == prompt {
			return append(list[:index:index], list[index+1:]...)
		}
	}

	return list
}

func (q *promptQueues) next(
	ctx, lifetime context.Context, sessionID string,
) (*offeredPrompt, bool) {
	deadline := time.NewTimer(q.timing.pollWait)
	defer deadline.Stop()

	q.mutex.Lock()
	q.prune(time.Now())

	current := q.laneOf(sessionID)
	current.waiting++
	current.requestSeq++
	mine := current.requestSeq

	q.startTakeWaitOfTaken(sessionID, current)

	current.signal()

	defer func() {
		current.waiting--
		current.seen = time.Now()

		q.mutex.Unlock()
	}()

	for {
		if current.requestSeq != mine {
			return nil, false
		}

		if len(current.pending) > 0 {
			return q.take(lifetime, sessionID, current), true
		}

		wake := current.wake

		q.mutex.Unlock()

		select {
		case <-wake:
			q.mutex.Lock()
		case <-deadline.C:
			q.mutex.Lock()

			return nil, false
		case <-ctx.Done():
			q.mutex.Lock()

			return nil, false
		}
	}
}

func (q *promptQueues) take(
	ctx context.Context, sessionID string, current *promptLane,
) *offeredPrompt {
	prompt := current.pending[0]
	current.pending = current.pending[1:]
	current.taken[prompt.id] = prompt

	q.armLiveCheck(ctx, sessionID, prompt)
	q.retime(sessionID, current)

	return prompt
}

func failedResult() CommandResult {
	return CommandResult{Entered: false, Unknown: false, Text: "", SessionID: ""}
}

func (q *promptQueues) report(sessionID, promptID string, entered bool) {
	q.finish(sessionID, promptID, CommandResult{
		Entered: entered, Unknown: false, Text: "", SessionID: "",
	})
}

func (q *promptQueues) finish(sessionID, promptID string, result CommandResult) {
	q.mutex.Lock()

	current := q.lanes[sessionID]

	var prompt *offeredPrompt

	if current != nil {
		prompt = current.taken[promptID]

		delete(current.taken, promptID)

		current.seen = time.Now()

		if prompt != nil {
			prompt.disarm()

			if result.SessionID != "" && result.SessionID != sessionID {
				q.follow(current, result.SessionID)
			} else {
				q.retime(sessionID, current)
			}
		}
	}

	q.mutex.Unlock()

	if prompt != nil {
		prompt.done(result)
	}
}

func (q *promptQueues) follow(old *promptLane, sessionID string) {
	next := q.laneOf(sessionID)
	next.commands, next.listed, next.seen = old.commands, old.listed, time.Now()

	for _, prompt := range old.pending {
		prompt.disarm()
	}

	next.pending = append(old.pending, next.pending...)
	old.pending = nil

	q.retime(sessionID, next)
	next.signal()
}

func (d *Driver) Offer(ctx context.Context, key, text string, done func(PromptResult)) error {
	sessionID, ok := d.laneID(ctx, key)
	if !ok {
		return errSessionGone
	}

	return d.prompts.offer(sessionID, text, done)
}
