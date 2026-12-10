package reconcile

import (
	"context"

	"github.com/overpas/tgc/internal/session/owned"
)

type requestAnswers interface {
	Allow(requestID string) error
	Refuse(requestID, message string) error
	ApprovePlan(requestID string) (string, error)
	RevisePlan(requestID, text string) error
	AnswerQuestion(requestID string, answers [][]string) error
}

type sessionSettings interface {
	Setting(setting owned.Setting) (owned.SettingState, error)
	Match(setting owned.Setting, name string) (string, bool)
	Change(setting owned.Setting, key string) (string, error)
}

type runningSession interface {
	requestAnswers
	sessionSettings
	ID() string
	ProcessID() int
	Events() <-chan owned.Event
	Send(text string) error
	Interrupt() error
	Stop()
}

type continued struct {
	session runningSession
	err     error
}

func continueOwned(ctx context.Context, folder, sessionID string, prompted bool) continued {
	started, err := owned.Continue(ctx, folder, sessionID, prompted)
	if err != nil {
		return continued{session: nil, err: err}
	}

	return continued{session: started, err: nil}
}
