package owned

import "sync"

type eventQueue struct {
	events   chan Event
	quit     <-chan struct{}
	mutex    sync.Mutex
	queued   []Event
	finished bool
	wake     chan struct{}
}

func newEventQueue(quit <-chan struct{}) *eventQueue {
	return &eventQueue{
		events: make(chan Event, eventBuffer), quit: quit, mutex: sync.Mutex{},
		queued: nil, finished: false, wake: make(chan struct{}, 1),
	}
}

func (q *eventQueue) emit(event Event) {
	q.mutex.Lock()
	q.queued = append(q.queued, event)
	q.mutex.Unlock()

	q.wakePump()
}

func (q *eventQueue) finish() {
	q.mutex.Lock()
	q.finished = true
	q.mutex.Unlock()

	q.wakePump()
}

func (q *eventQueue) wakePump() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *eventQueue) pump() {
	defer close(q.events)

	for {
		q.mutex.Lock()
		batch := q.queued
		q.queued = nil
		finished := q.finished
		q.mutex.Unlock()

		for _, event := range batch {
			select {
			case q.events <- event:
			case <-q.quit:
				return
			}
		}

		if len(batch) > 0 {
			continue
		}

		if finished {
			return
		}

		select {
		case <-q.wake:
		case <-q.quit:
			return
		}
	}
}
