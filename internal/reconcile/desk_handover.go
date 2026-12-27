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

type stoppedProcesses struct {
	until map[int]time.Time
}

func newStoppedProcesses() stoppedProcesses {
	return stoppedProcesses{until: map[int]time.Time{}}
}

func (s *stoppedProcesses) add(processID int) {
	s.until[processID] = time.Now().Add(stoppedProcessWait)
}

func (s *stoppedProcesses) has(processID int) bool {
	now := time.Now()

	for stopped, until := range s.until {
		if now.After(until) {
			delete(s.until, stopped)
		}
	}

	_, known := s.until[processID]

	return known
}

func (l *loop) takeOverUnlessOwn(event attached.Event) bool {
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

	if assistant := l.assistant.session; assistant != nil && assistant.ProcessID() == processID {
		return true
	}

	return l.stopped.has(processID)
}

func (l *loop) markStopped(processID int) {
	if processID != 0 {
		l.stopped.add(processID)
	}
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
	if found == nil {
		return
	}

	l.stopProcess(live)
	l.releaseLive(live, continuesAtDeskOutcome)
	l.sendNotice(live.key, continuesAtDeskText+droppedText(live.dropped))

	if l.deskKeyTaken(live.id, event.Key) {
		l.endRecorded(live.key.chatID, live.key.threadID, live.id, sessionEndedReason, nil)

		return
	}

	desk := l.followAtDesk(found, event)
	desk.seenName = cleanTopicName(event.Name)
}

func (l *loop) deskKeyTaken(liveID, key string) bool {
	return key != liveID && (l.desks.sessions[key] != nil || l.record(key) != nil)
}
