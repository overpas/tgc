package attached

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/overpas/tgc/internal/ipc"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	nextRoute       = "POST /next"
	resultRoute     = "POST /result"
	maxRequestBody  = 1 << 16
	headerWait      = 5 * time.Second
	idLength        = 12
	defaultPollWait = 20 * time.Second
	defaultPresence = 15 * time.Second
	defaultTakeWait = 30 * time.Second
	defaultEnterMax = time.Hour
)

var (
	ErrNoAddOn     = errors.New("the session has no add-on that takes messages")
	ErrSessionGone = errors.New("the session is not running")
)

type PromptResult int

const (
	PromptFailed PromptResult = iota
	PromptEntered
)

type promptTiming struct {
	pollWait   time.Duration
	presence   time.Duration
	takeWait   time.Duration
	enterLimit time.Duration
}

func defaultTiming() promptTiming {
	return promptTiming{
		pollWait: defaultPollWait, presence: defaultPresence, takeWait: defaultTakeWait,
		enterLimit: defaultEnterMax,
	}
}

type offeredPrompt struct {
	id    string
	text  string
	done  func(PromptResult)
	timer *time.Timer
}

type promptLane struct {
	pending []*offeredPrompt
	taken   map[string]*offeredPrompt
	waiting int
	seen    time.Time
	wake    chan struct{}
}

func newPromptLane() *promptLane {
	return &promptLane{
		pending: nil, taken: map[string]*offeredPrompt{}, waiting: 0, seen: time.Time{},
		wake: make(chan struct{}),
	}
}

func (l *promptLane) present(now time.Time, timing promptTiming) bool {
	return l.waiting > 0 || len(l.taken) > 0 ||
		!l.seen.IsZero() && now.Sub(l.seen) < timing.presence
}

func (l *promptLane) idle(now time.Time, timing promptTiming) bool {
	return len(l.pending) == 0 && !l.present(now, timing)
}

type promptQueues struct {
	mutex  sync.Mutex
	lanes  map[string]*promptLane
	timing promptTiming
}

func newPromptQueues(timing promptTiming) *promptQueues {
	return &promptQueues{mutex: sync.Mutex{}, lanes: map[string]*promptLane{}, timing: timing}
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

func (q *promptQueues) offer(sessionID, text string, done func(PromptResult)) error {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	current := q.lanes[sessionID]
	if current == nil || !current.present(time.Now(), q.timing) {
		return ErrNoAddOn
	}

	prompt := &offeredPrompt{id: rand.Text()[:idLength], text: text, done: done, timer: nil}
	prompt.timer = time.AfterFunc(q.timing.takeWait, func() { q.expire(sessionID, prompt) })

	current.pending = append(current.pending, prompt)

	close(current.wake)

	current.wake = make(chan struct{})

	return nil
}

func (q *promptQueues) expire(sessionID string, prompt *offeredPrompt) {
	q.mutex.Lock()

	current := q.lanes[sessionID]
	lost := false

	if current != nil {
		before := len(current.pending)

		current.pending = removePrompt(current.pending, prompt)
		lost = len(current.pending) < before

		if _, wasTaken := current.taken[prompt.id]; wasTaken {
			delete(current.taken, prompt.id)

			lost = true
		}
	}

	q.mutex.Unlock()

	if lost {
		prompt.done(PromptFailed)
	}
}

func removePrompt(list []*offeredPrompt, prompt *offeredPrompt) []*offeredPrompt {
	for index, candidate := range list {
		if candidate == prompt {
			return append(list[:index:index], list[index+1:]...)
		}
	}

	return list
}

func (q *promptQueues) next(ctx context.Context, sessionID string) (*offeredPrompt, bool) {
	deadline := time.NewTimer(q.timing.pollWait)
	defer deadline.Stop()

	q.mutex.Lock()
	q.prune(time.Now())

	current := q.laneOf(sessionID)
	current.waiting++

	defer func() {
		current.waiting--
		current.seen = time.Now()

		q.mutex.Unlock()
	}()

	for {
		if len(current.pending) > 0 {
			prompt := current.pending[0]
			current.pending = current.pending[1:]
			current.taken[prompt.id] = prompt

			prompt.timer.Reset(q.timing.enterLimit)

			return prompt, true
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

func (q *promptQueues) report(sessionID, promptID string, entered bool) {
	q.mutex.Lock()

	current := q.lanes[sessionID]

	var prompt *offeredPrompt

	if current != nil {
		prompt = current.taken[promptID]

		delete(current.taken, promptID)

		current.seen = time.Now()
	}

	q.mutex.Unlock()

	if prompt == nil {
		return
	}

	prompt.timer.Stop()

	if entered {
		prompt.done(PromptEntered)
	} else {
		prompt.done(PromptFailed)
	}
}

func (d *Driver) liveSessionID(key string) (string, bool) {
	for _, pid := range owned.LiveRecordPIDs(d.home) {
		found, ok := d.read(pid)
		if ok && found.SessionID != "" && found.key() == key && owned.ProcessAlive(pid) {
			return found.SessionID, true
		}
	}

	return "", false
}

func (d *Driver) Offer(key, text string, done func(PromptResult)) error {
	sessionID, ok := d.liveSessionID(key)
	if !ok {
		return ErrSessionGone
	}

	return d.prompts.offer(sessionID, text, done)
}

type nextRequest struct {
	Session string `json:"session"`
}

type nextAnswer struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type resultRequest struct {
	Session string `json:"session"`
	ID      string `json:"id"`
	Entered bool   `json:"entered"`
}

func (d *Driver) promptHandler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc(nextRoute, func(writer http.ResponseWriter, request *http.Request) {
		var body nextRequest
		if !decodeBody(writer, request, &body) || body.Session == "" {
			http.Error(writer, "bad request", http.StatusBadRequest)

			return
		}

		prompt, found := d.prompts.next(request.Context(), body.Session)
		if !found {
			writer.WriteHeader(http.StatusNoContent)

			return
		}

		writer.Header().Set("Content-Type", "application/json")

		_ = json.NewEncoder(writer).Encode(nextAnswer{ID: prompt.id, Text: prompt.text})
	})

	mux.HandleFunc(resultRoute, func(writer http.ResponseWriter, request *http.Request) {
		var body resultRequest
		if !decodeBody(writer, request, &body) {
			http.Error(writer, "bad request", http.StatusBadRequest)

			return
		}

		d.prompts.report(body.Session, body.ID, body.Entered)
		writer.WriteHeader(http.StatusNoContent)
	})

	return mux
}

func decodeBody(writer http.ResponseWriter, request *http.Request, target any) bool {
	err := json.NewDecoder(http.MaxBytesReader(writer, request.Body, maxRequestBody)).Decode(target)

	return err == nil
}

type PromptServer struct {
	server  *http.Server
	serving sync.WaitGroup
}

func (d *Driver) ServePrompts(ctx context.Context, path string) (*PromptServer, error) {
	listener, err := ipc.Bind(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("open the prompt socket: %w", err)
	}

	server := new(http.Server)
	server.Handler = d.promptHandler()
	server.ReadHeaderTimeout = headerWait

	current := &PromptServer{server: server, serving: sync.WaitGroup{}}

	current.serving.Go(func() { _ = current.server.Serve(listener) })

	return current, nil
}

func (s *PromptServer) Close() error {
	err := s.server.Close()

	s.serving.Wait()

	if err != nil {
		return fmt.Errorf("close the prompt socket: %w", err)
	}

	return nil
}
