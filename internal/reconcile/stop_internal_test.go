package reconcile

import (
	"reflect"
	"testing"
)

func TestDroppedTextNamesTheCountOfWaitingMessages(t *testing.T) {
	t.Parallel()

	got := []string{droppedText(0), droppedText(1), droppedText(3)}
	want := []string{"", " 1 waiting message was not sent.", " 3 waiting messages were not sent."}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("texts = %q, want %q", got, want)
	}
}
