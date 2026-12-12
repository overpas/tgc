package bot

import (
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"
)

func TestFoldedMessageShowsTheLineAndTheDetailInAnExpandableQuote(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	err := queue.SendFolded(7, 42, "CI event on PR #5", "<ci-event>\nbuild & lint\n</ci-event>")
	queue.process(t.Context())

	if err != nil || len(sent.calls) != 1 {
		t.Fatalf("SendFolded = %v and sent %d calls, want 1 call", err, len(sent.calls))
	}

	call := sent.calls[0]
	want := "⚙️ <i>CI event on PR #5</i>\n<blockquote expandable>" +
		"&lt;ci-event&gt;\nbuild &amp; lint\n&lt;/ci-event&gt;</blockquote>"

	if call.text != want || !call.formatted || !call.silent || call.chatID != 7 ||
		call.threadID != 42 {
		t.Fatalf("sent %+v, want silent HTML %q to chat 7, thread 42", call, want)
	}
}

func TestFoldedMessageCutsALongDetailToOneMessage(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	_ = queue.SendFolded(7, 42, "Create PR", strings.Repeat("a step ", 1000))
	queue.process(t.Context())

	visible := visibleText(sent.calls[0].text)
	units := len(utf16.Encode([]rune(visible)))

	if len(sent.calls) != 1 || units > 4096 || !strings.HasSuffix(visible, "…") ||
		!strings.HasPrefix(visible, "⚙️ Create PR\na step a") {
		t.Fatalf("sent %d calls with %d visible units, want one message of at most 4096 "+
			"that starts with the line and ends with an ellipsis", len(sent.calls), units)
	}
}

func TestFoldedMessageWithNoDetailIsTheLineOnly(t *testing.T) {
	t.Parallel()

	sent := &fakeSender{mutex: sync.Mutex{}, calls: nil, failures: map[int]error{}, nextID: 0}
	timeSource := &fakeClock{mutex: sync.Mutex{}, now: time.Unix(1000, 0)}
	queue := newSendQueue(sent, timeSource, func(error) {}, func(int64, int64) {}, func(int64) {})

	_ = queue.SendFolded(7, 42, "Tests <unit> passed", "")
	queue.process(t.Context())

	if got := sent.calls[0].text; got != "⚙️ <i>Tests &lt;unit&gt; passed</i>" {
		t.Fatalf("sent %q, want the escaped line only, in the notice look", got)
	}
}
