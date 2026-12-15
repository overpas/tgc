package reconcile

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/overpas/tgc/internal/session/attached"
)

const (
	closedAtDeskText      = "Closed at the desk with no answer."
	notApprovedAtDeskText = "Not approved at the desk."
	planAtDeskText        = "The plan shows at the desk."
	approvedAtDeskPrefix  = "Approved at the desk."
)

var (
	errModeLater = errors.New("the mode comes with the event after the plan")
	errDeskOff   = errors.New("the desk answers are off")
)

type answerTarget interface {
	AnswerQuestion(requestID string, answers [][]string) error
	ApprovePlan(requestID string) (string, error)
	RevisePlan(requestID, text string, stop bool) error
}

type liveTarget struct {
	requestAnswers
}

func (t liveTarget) RevisePlan(requestID, text string, _ bool) error {
	err := t.requestAnswers.RevisePlan(requestID, text)
	if err != nil {
		return fmt.Errorf("revise the plan: %w", err)
	}

	return nil
}

type deskTarget struct {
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

func (t deskTarget) ApprovePlan(requestID string) (string, error) {
	if t.approve == nil {
		return "", errDeskOff
	}

	err := t.approve(requestID)
	if err != nil {
		return "", err
	}

	return "", errModeLater
}

func (t deskTarget) RevisePlan(requestID, text string, stop bool) error {
	if t.revise == nil {
		return errDeskOff
	}

	return t.revise(requestID, text, stop)
}

func (q *pendingQuestion) failure(err error) string {
	if _, atDesk := q.owner.(*deskSession); atDesk {
		return closedAtDeskText
	}

	return outcomeOf(err)
}

func (p *pendingPlan) failure(err error) string {
	if _, atDesk := p.owner.(*deskSession); atDesk {
		return notApprovedAtDeskText
	}

	return outcomeOf(err)
}

func (l *loop) askEnded(owner any) {
	desk, atDesk := owner.(*deskSession)
	if atDesk {
		l.settleDeskWait(desk.key, false)
	}
}

func approvedAtDeskNote(modeLabel string) string {
	if modeLabel == "" {
		return approvedAtDeskPrefix
	}

	return approvedAtDeskPrefix + " Mode: " + modeLabel + "."
}

func isAsk(event attached.Event) bool {
	return event.Kind == attached.EventRequest || event.Kind == attached.EventQuestion ||
		event.Kind == attached.EventPlan
}

func (l *loop) deskTarget() deskTarget {
	return deskTarget{
		answer: l.options.DeskAnswer, approve: l.options.DeskApprove, revise: l.options.DeskRevise,
	}
}

func (l *loop) deskQuestion(desk *deskSession, event attached.Event) {
	desk.ensureTurn()

	if event.Dialog == nil {
		l.releaseRequest(event.RequestID)

		return
	}

	asked := l.sendQuestion(
		desk, desk.topic, l.deskTarget(), event.RequestID, event.Dialog.Questions,
	)
	if asked == nil {
		l.releaseRequest(event.RequestID)

		return
	}

	l.desks.requests[asked.key] = &deskRequest{
		key: asked.key, order: asked.number, requestID: event.RequestID, deskKey: desk.key,
		topic: desk.topic, inputKey: "", receipt: asked.receipt, question: asked, plan: nil,
	}

	l.showDeskProgress(desk)
}

func (l *loop) deskPlan(desk *deskSession, event attached.Event) {
	desk.ensureTurn()

	text := event.Text
	if text == "" {
		text = planAtDeskText
	}

	asked := l.sendPlan(desk, desk.topic, l.deskTarget(), event.RequestID, text)
	if asked == nil {
		l.releaseRequest(event.RequestID)

		return
	}

	l.desks.requests[asked.key] = &deskRequest{
		key: asked.key, order: asked.number, requestID: event.RequestID, deskKey: desk.key,
		topic: desk.topic, inputKey: "", receipt: asked.receipt, question: nil, plan: asked,
	}

	l.showDeskProgress(desk)
}

func (l *loop) answerDeskAsk(deskKey, text string) bool {
	desk := l.desks.sessions[deskKey]
	if desk == nil {
		return false
	}

	if asked := oldestQuestion(l.questions, desk); asked != nil {
		l.commitAnswer(asked, []string{text})

		return true
	}

	if asked := oldestPlan(l.plans, desk); asked != nil {
		l.revisePlan(asked, text, notApproved, false)

		return true
	}

	return false
}

func (l *loop) deskAskFinished(desk *deskSession, dialog *attached.Dialog) bool {
	if dialog.Plan {
		return l.planApprovedAtDesk(desk, dialog.Mode)
	}

	return l.questionAnsweredAtDesk(desk, dialog.Answers)
}

func (l *loop) planApprovedAtDesk(desk *deskSession, modeLabel string) bool {
	for _, asked := range l.approvedPlans(desk) {
		l.settlePlan(asked, approvedNote(modeLabel))

		return true
	}

	for _, request := range l.requestsOf(desk.key) {
		if request.plan != nil {
			l.settlePlan(request.plan, approvedAtDeskNote(modeLabel))
			l.releaseRequest(request.requestID)
			l.settleDeskWait(desk.key, false)

			return true
		}
	}

	return false
}

func (l *loop) questionAnsweredAtDesk(desk *deskSession, answers map[string]string) bool {
	for _, request := range l.requestsOf(desk.key) {
		asked := request.question
		if asked == nil || !answersEach(asked, answers) {
			continue
		}

		for index, question := range asked.questions {
			asked.given[index] = []string{answers[question.Text]}
		}

		l.closeQuestion(asked, answeredAtDeskText, len(asked.questions))
		l.releaseRequest(request.requestID)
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

func (l *loop) approvedPlans(desk *deskSession) []*pendingPlan {
	var found []*pendingPlan

	for _, asked := range maps.All(l.plans) {
		if asked.approved && asked.owner == desk {
			found = append(found, asked)
		}
	}

	slices.SortFunc(found, func(first, second *pendingPlan) int {
		return first.number - second.number
	})

	return found
}

func (l *loop) settleApprovedPlans(desk *deskSession) {
	for _, asked := range l.approvedPlans(desk) {
		l.settlePlan(asked, approvedNote(""))
	}
}

func (l *loop) discardApprovedPlans(match func(topic topicKey) bool) {
	for key, asked := range maps.All(l.plans) {
		if asked.approved && match(asked.topic) {
			delete(l.plans, key)
		}
	}
}
