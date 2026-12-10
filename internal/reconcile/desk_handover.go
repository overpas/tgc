package reconcile

import (
	"time"

	"github.com/overpas/tgc/internal/session/attached"
)

const (
	continuesAtDeskText    = "This session continues at the desk."
	continuesAtDeskOutcome = "Not answered: the session continues at the desk."
	stoppedProcessWait     = time.Minute
)

func (l *loop) liveOf(event attached.Event) *liveSession {
	for _, live := range l.live {
		if live.id == event.Key || live.id == event.SessionID {
			return live
		}
	}

	return nil
}

func (l *loop) fromOwnProcess(event attached.Event) bool {
	if l.ownsProcess(event.ProcessID) {
		return true
	}

	l.takeOverLive(event)

	return false
}

func (l *loop) ownsProcess(processID int) bool {
	if processID == 0 {
		return false
	}

	for _, live := range l.live {
		if live.session.ProcessID() == processID {
			return true
		}
	}

	now := time.Now()

	for stopped, until := range l.stopped {
		if now.After(until) {
			delete(l.stopped, stopped)
		}
	}

	_, known := l.stopped[processID]

	return known
}

func (l *loop) takeOverLive(event attached.Event) {
	if event.Kind == attached.EventEnd {
		return
	}

	live := l.liveOf(event)
	if live != nil {
		l.handOverToDesk(live, event)
	}
}

func (l *loop) handOverToDesk(live *liveSession, event attached.Event) {
	found := l.record(live.id)
	if found == nil || l.deskKeyTaken(live.id, event.Key) {
		return
	}

	l.stopProcess(live)
	l.releaseLive(live, continuesAtDeskOutcome)
	l.send(live.key, continuesAtDeskText+droppedText(live.dropped+len(live.queue)))

	desk := l.followAtDesk(found, event)
	desk.seenName = cleanTopicName(event.Name)
}

func (l *loop) deskKeyTaken(liveID, key string) bool {
	return key != liveID && (l.desks.sessions[key] != nil || l.record(key) != nil)
}
