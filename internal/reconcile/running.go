package reconcile

import (
	"context"
	"fmt"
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

type requestOwner interface {
	holdsRequests()
}

func (*liveSession) holdsRequests() {}

func (*deskSession) holdsRequests() {}

type answerTarget interface {
	AnswerQuestion(requestID string, answers [][]string) error
	ApprovePlan(requestID string) (mode string, modeLater bool, err error)
	RevisePlan(requestID, text string, stop bool) error
	QuestionFailure(err error) string
	PlanFailure(err error) string
	AfterAnswer(stopped bool)
}

type liveTarget struct {
	requestAnswers
}

func (t liveTarget) ApprovePlan(requestID string) (string, bool, error) {
	label, err := t.requestAnswers.ApprovePlan(requestID)
	if err != nil {
		return "", false, fmt.Errorf("approve the plan: %w", err)
	}

	return label, false, nil
}

func (t liveTarget) RevisePlan(requestID, text string, _ bool) error {
	err := t.requestAnswers.RevisePlan(requestID, text)
	if err != nil {
		return fmt.Errorf("revise the plan: %w", err)
	}

	return nil
}

func (liveTarget) QuestionFailure(err error) string { return outcomeOf(err) }

func (liveTarget) PlanFailure(err error) string { return outcomeOf(err) }

func (liveTarget) AfterAnswer(bool) {}

type sessionSettings interface {
	Setting(setting owned.Setting) (owned.SettingState, error)
	Match(setting owned.Setting, name string) (string, bool)
	Change(setting owned.Setting, key string) (string, error)
}

type sessionFacts interface {
	ID() string
	ProcessID() int
	SettingLabels() owned.SettingLabels
}

type commandLister interface {
	Commands() []owned.Command
}

type runningSession interface {
	requestAnswers
	sessionSettings
	sessionFacts
	commandLister
	Events() <-chan owned.Event
	Send(text string) error
	RequestTitle(text string) error
	Interrupt() error
	Stop()
}

type startedSession struct {
	session runningSession
	err     error
}

func startOwned(ctx context.Context, folder, sessionID string) startedSession {
	started, err := owned.Start(ctx, folder, sessionID)
	if err != nil {
		return startedSession{session: nil, err: err}
	}

	return startedSession{session: started, err: nil}
}

func continueOwned(ctx context.Context, folder, sessionID string, prompted bool) startedSession {
	started, err := owned.Continue(ctx, folder, sessionID, prompted)
	if err != nil {
		return startedSession{session: nil, err: err}
	}

	return startedSession{session: started, err: nil}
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
