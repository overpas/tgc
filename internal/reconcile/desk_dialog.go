package reconcile

import (
	"errors"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
)

const (
	closedAtDeskText      = "Closed at the desk with no answer."
	notApprovedAtDeskText = "Not approved at the desk."
	planAtDeskText        = "The plan shows at the desk."
	approvedAtDeskPrefix  = "Approved at the desk."
)

var errDeskOff = errors.New("the desk answers are off")

type deskTarget struct {
	loop    *loop
	desk    *deskSession
	answer  func(id string, answers [][]string) error
	approve func(id string) error
	revise  func(id, text string, stop bool) error
}

func (t deskTarget) AnswerQuestion(requestID string, answers [][]string) error {
	if t.answer == nil {
		return errDeskOff
	}

	return t.answer(requestID, answers)
}

func (t deskTarget) ApprovePlan(requestID string) (string, bool, error) {
	if t.approve == nil {
		return "", false, errDeskOff
	}

	err := t.approve(requestID)
	if err != nil {
		return "", false, err
	}

	return "", true, nil
}

func (t deskTarget) RevisePlan(requestID, text string, stop bool) error {
	if t.revise == nil {
		return errDeskOff
	}

	return t.revise(requestID, text, stop)
}

func (t deskTarget) AwaitMode(asked *pendingPlan) {
	t.loop.desks.approved[asked.key] = asked

	asked.modeTimer = time.AfterFunc(t.loop.modeWait, func() {
		t.loop.post(func() {
			if t.loop.desks.approved[asked.key] == asked {
				t.loop.settleApproved(asked, approvalNote(approvedPrefix, ""))
			}
		})
	})
}

func (deskTarget) QuestionFailure(error) string { return endAtDesk.text(kindQuestion) }

func (deskTarget) PlanFailure(error) string { return endAtDesk.text(kindPlan) }

func (t deskTarget) AfterAnswer(stopped bool) {
	if stopped {
		t.desk.waiting = false

		t.loop.endDeskTurn(t.desk, bot.ProgressStopped)

		return
	}

	t.loop.settleDeskWait(t.desk.key, false)
}

func (l *loop) deskTargetOf(desk *deskSession) deskTarget {
	return deskTarget{
		loop: l, desk: desk, answer: l.options.DeskAnswer, approve: l.options.DeskApprove,
		revise: l.options.DeskRevise,
	}
}

func (l *loop) deskQuestion(desk *deskSession, event attached.Event) {
	desk.ensureTurn()
	l.closeDialogs(desk, endAtDesk)

	asked := l.sendQuestion(desk, desk.topic, l.deskTargetOf(desk), event.RequestID, event.Questions)
	if asked == nil {
		l.releaseRequest(event.RequestID)

		return
	}

	l.showDeskProgress(desk)
}

func (l *loop) deskPlan(desk *deskSession, event attached.Event) {
	desk.ensureTurn()
	l.closeDialogs(desk, endAtDesk)

	text := event.Text
	if text == "" {
		text = planAtDeskText
	}

	asked := l.sendPlan(desk, desk.topic, l.deskTargetOf(desk), event.RequestID, text)
	if asked == nil {
		l.releaseRequest(event.RequestID)

		return
	}

	l.showDeskProgress(desk)
}

func (l *loop) closeDialogs(desk *deskSession, end deskEnd) {
	for _, asked := range questionsOf(l.questions, desk) {
		l.closeQuestion(asked, end.text(kindQuestion), asked.index)
		l.releaseRequest(asked.requestID)
	}

	for _, asked := range plansOf(l.plans, desk) {
		l.settlePlan(asked, end.text(kindPlan))
		l.releaseRequest(asked.requestID)
	}
}

func (l *loop) deskDialogAnswered(desk *deskSession, answered *attached.DeskAnswer) bool {
	if answered.Kind == attached.DeskAnswerPlan {
		return l.planApprovedAtDesk(desk, answered.Mode)
	}

	return l.questionAnsweredAtDesk(desk, answered.Answers)
}

func (l *loop) planApprovedAtDesk(desk *deskSession, modeLabel string) bool {
	if approved := oldestPlan(l.desks.approved, desk); approved != nil {
		l.settleApproved(approved, approvalNote(approvedPrefix, modeLabel))

		return true
	}

	if open := oldestPlan(l.plans, desk); open != nil {
		l.settlePlan(open, approvalNote(approvedAtDeskPrefix, modeLabel))
		l.releaseRequest(open.requestID)
		l.settleDeskWait(desk.key, false)

		return true
	}

	return false
}

func (l *loop) questionAnsweredAtDesk(desk *deskSession, answers map[string]string) bool {
	for _, asked := range questionsOf(l.questions, desk) {
		if !answersEach(asked, answers) {
			continue
		}

		for index, question := range asked.questions {
			asked.given[index] = []string{answers[question.Text]}
		}

		l.closeQuestion(asked, answeredAtDeskText, len(asked.questions))
		l.releaseRequest(asked.requestID)
		l.settleDeskWait(desk.key, false)

		return true
	}

	return false
}

func answersEach(asked *pendingQuestion, answers map[string]string) bool {
	for _, question := range asked.questions {
		_, answered := answers[question.Text]
		if !answered {
			return false
		}
	}

	return true
}

func (l *loop) settleApproved(asked *pendingPlan, outcome string) {
	asked.modeTimer.Stop()
	delete(l.desks.approved, asked.key)

	err := l.sends.Note(asked.receipt, outcome)
	if err != nil {
		l.reportf("Cannot edit the plan message: %v", err)
	}
}

func (l *loop) discardDialogs(desk *deskSession) {
	for _, asked := range questionsOf(l.questions, desk) {
		delete(l.questions, asked.key)
		l.releaseRequest(asked.requestID)
	}

	for _, asked := range plansOf(l.plans, desk) {
		delete(l.plans, asked.key)
		l.releaseRequest(asked.requestID)
	}

	for _, asked := range plansOf(l.desks.approved, desk) {
		asked.modeTimer.Stop()
		delete(l.desks.approved, asked.key)
	}
}
