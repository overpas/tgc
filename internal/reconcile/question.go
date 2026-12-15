package reconcile

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	questionPrefix = "q:"
	doneData       = "d"
	doneText       = "Done"
	questionClosed = "This question is no longer open."
	nothingMarked  = "Mark at least one option first."
	askedHeader    = "Claude asked"
	askingHeader   = "Claude asks"
	questionFields = 3
	noQuestions    = "The question has no choices."
)

type pendingQuestion struct {
	owner     requestOwner
	topic     topicKey
	target    answerTarget
	requestID string
	key       string
	receipt   *bot.Receipt
	questions []owned.Question
	given     [][]string
	marked    []bool
	index     int
	number    int
}

func newPendingQuestion(
	owner requestOwner, topic topicKey, target answerTarget, key string, number int,
	requestID string,
	questions []owned.Question,
) *pendingQuestion {
	asked := &pendingQuestion{
		owner: owner, topic: topic, target: target, requestID: requestID, key: key, receipt: nil,
		questions: questions, given: make([][]string, len(questions)), marked: nil, index: 0,
		number: number,
	}
	asked.resetMarks()

	return asked
}

func (q *pendingQuestion) resetMarks() {
	if q.index < len(q.questions) {
		q.marked = make([]bool, len(q.questions[q.index].Options))
	}
}

func (q *pendingQuestion) answerLine(index int) string {
	return q.questions[index].Header + ": " + strings.Join(q.given[index], ", ")
}

func (q *pendingQuestion) text() string {
	return q.textAt("", q.index)
}

func (q *pendingQuestion) textAt(outcome string, shown int) string {
	text := q.render(outcome, shown, bot.FoldSpace)
	if bot.FitsOneMessage(text) {
		return text
	}

	for _, limit := range []int{400, 120, 40} {
		text = q.render(outcome, shown, func(description string) string {
			return bot.Shorten(description, limit)
		})
		if bot.FitsOneMessage(text) {
			return text
		}
	}

	return bot.CutToOneMessage(q.render(outcome, shown, func(string) string { return "" }))
}

func (q *pendingQuestion) render(
	outcome string, shown int, describe func(string) string,
) string {
	lines := make([]string, 0)

	if shown >= len(q.questions) {
		lines = append(lines, askedHeader, "")

		for index := range q.questions {
			lines = append(lines, q.answerLine(index))
		}

		if outcome != "" {
			lines = append(lines, "", outcome)
		}

		return strings.Join(lines, "\n")
	}

	header := askingHeader
	if len(q.questions) > 1 {
		header += " · " + strconv.Itoa(shown+1) + " of " + strconv.Itoa(len(q.questions))
	}

	lines = append(lines, header, "")

	for index := range shown {
		lines = append(lines, q.answerLine(index))
	}

	if shown > 0 {
		lines = append(lines, "")
	}

	current := q.questions[shown]
	lines = append(lines, current.Header, current.Text)

	for _, option := range current.Options {
		line := "• " + option.Label

		if description := describe(option.Description); description != "" {
			line += ": " + description
		}

		lines = append(lines, line)
	}

	if outcome != "" {
		lines = append(lines, "", outcome)
	}

	return strings.Join(lines, "\n")
}

func (q *pendingQuestion) rows() [][]bot.Button {
	if q.index >= len(q.questions) {
		return nil
	}

	current := q.questions[q.index]
	prefix := questionPrefix + q.key + ":" + strconv.Itoa(q.index) + ":"
	rows := make([][]bot.Button, 0, len(current.Options)+1)

	for index, option := range current.Options {
		label := option.Label
		if q.marked[index] {
			label = checkMark + label
		}

		rows = append(rows, []bot.Button{{Text: label, Data: prefix + strconv.Itoa(index)}})
	}

	if current.Multi {
		rows = append(rows, []bot.Button{{Text: doneText, Data: prefix + doneData}})
	}

	return rows
}

func (q *pendingQuestion) markedLabels() []string {
	labels := make([]string, 0)

	for index, option := range q.questions[q.index].Options {
		if q.marked[index] {
			labels = append(labels, option.Label)
		}
	}

	return labels
}

func (l *loop) askQuestion(live *liveSession, event owned.Event) {
	if len(event.Questions) == 0 {
		err := live.session.Refuse(event.Request.ID, noQuestions)
		if err != nil {
			l.reportf("Cannot refuse an empty question: %v", err)
		}

		return
	}

	target := liveTarget{requestAnswers: live.session}

	l.sendQuestion(live, live.key, target, event.Request.ID, event.Questions)
}

func (l *loop) sendQuestion(
	owner requestOwner, topic topicKey, target answerTarget, requestID string,
	questions []owned.Question,
) *pendingQuestion {
	key, number := l.newButtonKey()
	asked := newPendingQuestion(owner, topic, target, key, number, requestID, questions)

	receipt, err := l.sends.Send(bot.Outgoing{
		ChatID: topic.chatID, ThreadID: topic.threadID, Text: asked.text(),
		Format: bot.FormatPlain, Urgent: true, Silent: false, ReplyTo: 0, Rows: asked.rows(),
	})
	if err != nil {
		l.reportf("Cannot send a question: %v", err)

		return nil
	}

	asked.receipt = receipt
	l.questions[asked.key] = asked

	return asked
}

func oldestQuestion(questions map[string]*pendingQuestion, owner requestOwner) *pendingQuestion {
	var oldest *pendingQuestion

	for _, asked := range questions {
		if asked.owner == owner && (oldest == nil || asked.number < oldest.number) {
			oldest = asked
		}
	}

	return oldest
}

func questionsOf(questions map[string]*pendingQuestion, owner requestOwner) []*pendingQuestion {
	var found []*pendingQuestion

	for _, asked := range questions {
		if asked.owner == owner {
			found = append(found, asked)
		}
	}

	slices.SortFunc(found, func(first, second *pendingQuestion) int {
		return first.number - second.number
	})

	return found
}

func (l *loop) answerWithText(owner requestOwner, text string) bool {
	if asked := oldestQuestion(l.questions, owner); asked != nil {
		l.commitAnswer(asked, []string{text})

		return true
	}

	if asked := oldestPlan(l.plans, owner); asked != nil {
		l.revisePlan(asked, text, notApproved, false)

		return true
	}

	return false
}

func (l *loop) showQuestion(asked *pendingQuestion) {
	err := l.sends.Revise(asked.receipt, bot.Revision{
		Text: asked.text(), Rows: asked.rows(),
	})
	if err != nil {
		l.reportf("Cannot edit the question message: %v", err)
	}
}

func (l *loop) closeQuestion(asked *pendingQuestion, outcome string, shown int) {
	delete(l.questions, asked.key)

	err := l.sends.Revise(asked.receipt, bot.Revision{
		Text: asked.textAt(outcome, shown), Rows: nil,
	})
	if err != nil {
		l.reportf("Cannot edit the question message: %v", err)
	}
}

func (l *loop) tapQuestion(ctx context.Context, callback bot.Callback) {
	parts := strings.Split(strings.TrimPrefix(callback.Data, questionPrefix), ":")

	asked, found := l.questions[parts[0]]
	if !found || len(parts) != questionFields || asked.topic.chatID != callback.ChatID {
		l.answer(ctx, callback.ID, questionClosed)

		return
	}

	if parts[1] != strconv.Itoa(asked.index) {
		l.answer(ctx, callback.ID, questionClosed)

		return
	}

	current := asked.questions[asked.index]

	if parts[2] == doneData {
		if !current.Multi || len(asked.markedLabels()) == 0 {
			l.answer(ctx, callback.ID, nothingMarked)

			return
		}

		l.answer(ctx, callback.ID, "")
		l.commitAnswer(asked, asked.markedLabels())

		return
	}

	option, err := strconv.Atoi(parts[2])
	if err != nil || option < 0 || option >= len(current.Options) {
		l.answer(ctx, callback.ID, questionClosed)

		return
	}

	l.answer(ctx, callback.ID, "")

	if !current.Multi {
		l.commitAnswer(asked, []string{current.Options[option].Label})

		return
	}

	asked.marked[option] = !asked.marked[option]
	l.showQuestion(asked)
}

func (l *loop) commitAnswer(asked *pendingQuestion, labels []string) {
	asked.given[asked.index] = labels
	asked.index++
	asked.resetMarks()

	if asked.index < len(asked.questions) {
		l.showQuestion(asked)

		return
	}

	err := asked.target.AnswerQuestion(asked.requestID, asked.given)
	if err != nil {
		l.closeQuestion(asked, asked.target.QuestionFailure(err), len(asked.questions)-1)
		asked.target.AfterAnswer(false)

		return
	}

	l.closeQuestion(asked, "", len(asked.questions))
	asked.target.AfterAnswer(false)
}
