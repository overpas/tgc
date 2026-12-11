package reconcile

import (
	"context"
	"os"

	"github.com/overpas/tgc/internal/session/owned"
)

const deskText = "This session is open at the desk. Close it there first, " +
	"then write here again."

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

func (l *loop) openContinued(
	ctx context.Context, topic topicKey, folder, conversationID string,
	prompted bool, stays string,
) *liveSession {
	_, statErr := os.Stat(folder)
	if statErr != nil {
		l.sendNotice(topic, "Cannot continue this session. "+folderGoneText(folder)+stays)

		return nil
	}

	if owned.OpenElsewhere(l.options.Home, conversationID) {
		l.sendNotice(topic, deskText)

		return nil
	}

	resumed := l.startContinued(ctx, folder, conversationID, prompted)
	if resumed.err != nil {
		l.sendNotice(topic, "Cannot continue this session: "+resumed.err.Error()+"."+stays)

		return nil
	}

	return l.adopt(topic, resumed.session, prompted)
}
