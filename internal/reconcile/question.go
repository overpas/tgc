package reconcile

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	questionPrefix  = "q:"
	doneData        = "d"
	doneText        = "Done"
	checkMark       = "✓ "
	messageUnits    = 4000
	questionClosed  = "This question is no longer open."
	nothingMarked   = "Mark at least one option first."
	askedHeader     = "Claude asked"
	askingHeader    = "Claude asks"
	turnStoppedText = "Not answered: the turn stopped."
	cutMark         = "…"
	questionFields  = 3
	wholeText       = 1 << 20
)

type pendingQuestion struct {
	live      *liveSession
	requestID string
	key       string
	receipt   *bot.Receipt
	questions []owned.Question
	given     [][]string
	marked    []bool
	index     int
}

func newPendingQuestion(
	live *liveSession, key, requestID string, questions []owned.Question,
) *pendingQuestion {
	asked := &pendingQuestion{
		live: live, requestID: requestID, key: key, receipt: nil, questions: questions,
		given: make([][]string, len(questions)), marked: nil, index: 0,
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

func (q *pendingQuestion) text(outcome string) string {
	for _, limit := range []int{wholeText, 400, 120, 40, 0} {
		text := q.render(outcome, limit)
		if utf16Units(text) <= messageUnits {
			return text
		}
	}

	return cutUnits(q.render(outcome, 0), messageUnits)
}

func (q *pendingQuestion) render(outcome string, descriptionLimit int) string {
	lines := make([]string, 0)

	if q.index >= len(q.questions) {
		lines = append(lines, askedHeader, "")

		for index := range q.questions {
			lines = append(lines, q.answerLine(index))
		}

		return strings.Join(lines, "\n")
	}

	header := askingHeader
	if len(q.questions) > 1 {
		header += " · " + strconv.Itoa(q.index+1) + " of " + strconv.Itoa(len(q.questions))
	}

	lines = append(lines, header, "")

	for index := range q.index {
		lines = append(lines, q.answerLine(index))
	}

	if q.index > 0 {
		lines = append(lines, "")
	}

	current := q.questions[q.index]
	lines = append(lines, current.Header, current.Text)

	for _, option := range current.Options {
		line := "• " + option.Label

		if description := cutRunes(option.Description, descriptionLimit); description != "" {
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
	l.nextRequest++

	asked := newPendingQuestion(
		live, strconv.Itoa(l.nextRequest), event.Request.ID, event.Questions,
	)

	receipt, err := l.sends.Send(bot.Outgoing{
		ChatID: live.key.chatID, ThreadID: live.key.threadID, Text: asked.text(""),
		Markdown: false, Urgent: true, Rows: asked.rows(),
	})
	if err != nil {
		l.reportf("Cannot send a question: %v", err)

		return
	}

	asked.receipt = receipt
	l.questions[asked.key] = asked
	live.question = asked
}

func (l *loop) showQuestion(asked *pendingQuestion, outcome string) {
	err := l.sends.Revise(asked.receipt, bot.Revision{
		Text: asked.text(outcome), Rows: asked.rows(), Formatted: false, Urgent: true,
	})
	if err != nil {
		l.reportf("Cannot edit the question message: %v", err)
	}
}

func (l *loop) settleQuestion(asked *pendingQuestion, outcome string) {
	delete(l.questions, asked.key)

	if asked.live.question == asked {
		asked.live.question = nil
	}

	err := l.sends.Revise(asked.receipt, bot.Revision{
		Text: asked.text(outcome), Rows: nil, Formatted: false, Urgent: true,
	})
	if err != nil {
		l.reportf("Cannot edit the question message: %v", err)
	}
}

func (l *loop) tapQuestion(ctx context.Context, callback bot.Callback) {
	parts := strings.Split(strings.TrimPrefix(callback.Data, questionPrefix), ":")

	asked, found := l.questions[parts[0]]
	if !found || len(parts) != questionFields {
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
	l.showQuestion(asked, "")
}

func (l *loop) answerQuestionText(asked *pendingQuestion, text string) {
	l.commitAnswer(asked, []string{text})
}

func (l *loop) commitAnswer(asked *pendingQuestion, labels []string) {
	asked.given[asked.index] = labels
	asked.index++
	asked.resetMarks()

	if asked.index < len(asked.questions) {
		l.showQuestion(asked, "")

		return
	}

	err := asked.live.session.AnswerQuestion(asked.requestID, asked.given)
	if err != nil {
		asked.index = len(asked.questions) - 1
		asked.given[asked.index] = nil
		asked.resetMarks()

		l.settleQuestion(asked, sessionEndedOutcome)

		return
	}

	delete(l.questions, asked.key)

	if asked.live.question == asked {
		asked.live.question = nil
	}

	l.showQuestion(asked, "")
}

func cutRunes(text string, limit int) string {
	if limit <= 0 {
		return ""
	}

	runes := []rune(strings.Join(strings.Fields(text), " "))

	if len(runes) <= limit {
		return string(runes)
	}

	return string(runes[:limit-1]) + cutMark
}

func utf16Units(text string) int {
	units := 0

	for _, r := range text {
		units += utf16.RuneLen(r)
	}

	return units
}

func cutUnits(text string, limit int) string {
	units := 0

	for index, r := range text {
		units += utf16.RuneLen(r)
		if units > limit-1 {
			return text[:index] + cutMark
		}
	}

	return text
}
