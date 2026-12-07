package reconcile

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/overpas/tgc/internal/session/owned"
)

func TestDroppedTextNamesTheCountOfWaitingMessages(t *testing.T) {
	t.Parallel()

	got := []string{droppedText(0), droppedText(1), droppedText(3)}
	want := []string{"", " 1 waiting message was not sent.", " 3 waiting messages were not sent."}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("texts = %q, want %q", got, want)
	}
}

var errClosedPipe = errors.New("closed pipe")

func TestOutcomeOfAnUnknownRequestIsTheStopOfTheTurn(t *testing.T) {
	t.Parallel()

	unknown := fmt.Errorf("answer: %w", owned.ErrUnknownRequest)

	if got := outcomeOf(unknown); got != turnStoppedText {
		t.Fatalf("outcomeOf(unknown) = %q, want %q", got, turnStoppedText)
	}

	if got := outcomeOf(errClosedPipe); got != sessionEndedOutcome {
		t.Fatalf("outcomeOf(other) = %q, want %q", got, sessionEndedOutcome)
	}
}
