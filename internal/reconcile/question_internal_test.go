package reconcile

import (
	"reflect"
	"strings"
	"testing"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	optionRed   = "Red"
	optionApple = "Apple"
	optionPlum  = "Plum"
)

func TestQuestionTextShowsTheNumberTheOptionsAndTheAnsweredLines(t *testing.T) {
	t.Parallel()

	asked := newPendingQuestion(
		nil, topicKey{chatID: 0, threadID: 0}, nil, "7", 7, "r1", []owned.Question{
			{
				Header: "Color", Text: "Which color?", Multi: false,
				Options: []owned.Option{{Label: optionRed, Description: "Warm"}},
			},
			{
				Header: "Fruit", Text: "Which fruits?", Multi: true,
				Options: []owned.Option{
					{Label: optionApple, Description: "Round"}, {Label: optionPlum, Description: ""},
				},
			},
		})

	first := asked.text()

	asked.given[0] = []string{optionRed}
	asked.index = 1

	second := asked.text()
	stopped := asked.textAt(turnStoppedText, asked.index)

	asked.given[1] = []string{optionApple, optionPlum}
	asked.index = 2

	final := asked.text()

	wantFirst := "Claude asks · 1 of 2\n\nColor\nWhich color?\n• Red: Warm"
	wantSecond := "Claude asks · 2 of 2\n\nColor: Red\n\nFruit\nWhich fruits?\n• Apple: Round\n• Plum"

	if first != wantFirst || second != wantSecond ||
		stopped != wantSecond+"\n\nNot answered: the turn stopped." ||
		final != "Claude asked\n\nColor: Red\nFruit: Apple, Plum" {
		t.Fatalf("texts = %q, %q, %q, %q", first, second, stopped, final)
	}
}

func TestQuestionTextOfASingleQuestionHasNoNumber(t *testing.T) {
	t.Parallel()

	asked := newPendingQuestion(
		nil, topicKey{chatID: 0, threadID: 0}, nil, "7", 7, "r1", []owned.Question{{
			Header: "Color", Text: "Which color?", Multi: false,
			Options: []owned.Option{{Label: optionRed, Description: "Warm"}},
		}})

	if got := asked.text(); !strings.HasPrefix(got, "Claude asks\n") {
		t.Fatalf("text = %q, want the header with no number", got)
	}
}

func TestQuestionTextCutsLongDescriptionsToFitOneMessage(t *testing.T) {
	t.Parallel()

	options := make([]owned.Option, 0, 4)
	for range 4 {
		options = append(options, owned.Option{
			Label: "Option", Description: strings.Repeat("long ", 400),
		})
	}

	asked := newPendingQuestion(
		nil, topicKey{chatID: 0, threadID: 0}, nil, "7", 7, "r1", []owned.Question{{
			Header: "Choice", Text: "Which?", Multi: false, Options: options,
		}})

	got := asked.text()

	if !bot.FitsOneMessage(got) || !strings.Contains(got, "Choice\nWhich?\n• Option: long") ||
		!strings.Contains(got, "…") {
		t.Fatalf("text = %d bytes, want a cut text within one message", len(got))
	}
}

func TestQuestionRowsMarkTheChosenOptionsAndAddDoneForMoreThanOneChoice(t *testing.T) {
	t.Parallel()

	asked := newPendingQuestion(
		nil, topicKey{chatID: 0, threadID: 0}, nil, "7", 7, "r1", []owned.Question{{
			Header: "Fruit", Text: "Which fruits?", Multi: true,
			Options: []owned.Option{
				{Label: optionApple, Description: ""}, {Label: optionPlum, Description: ""},
			},
		}})

	asked.marked[1] = true

	want := [][]bot.Button{
		{{Text: optionApple, Data: "q:7:0:0"}},
		{{Text: "✓ Plum", Data: "q:7:0:1"}},
		{{Text: "Done", Data: "q:7:0:d"}},
	}

	if got := asked.rows(); !reflect.DeepEqual(got, want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
}

func TestOldestQuestionOfASessionStaysWhenANewerOneCloses(t *testing.T) {
	t.Parallel()

	first := new(liveSession)
	other := new(liveSession)
	older := newPendingQuestion(first, topicKey{chatID: 0, threadID: 0}, nil, "3", 3, "r3", nil)
	newer := newPendingQuestion(first, topicKey{chatID: 0, threadID: 0}, nil, "5", 5, "r5", nil)
	foreign := newPendingQuestion(other, topicKey{chatID: 0, threadID: 0}, nil, "1", 1, "r1", nil)
	questions := map[string]*pendingQuestion{"3": older, "5": newer, "1": foreign}

	before := oldestQuestion(questions, first)

	delete(questions, "3")

	afterOlder := oldestQuestion(questions, first)

	delete(questions, "5")

	if before != older || afterOlder != newer || oldestQuestion(questions, first) != nil ||
		oldestQuestion(questions, other) != foreign {
		t.Fatal("oldestQuestion() did not follow the open questions of the session")
	}
}
