package reconcile

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/overpas/tgc/internal/session/owned"
)

const (
	toolBash = "Bash"
	toolRead = "Read"
	fileA    = "a.go"
)

func TestProgressTextShowsTheTurnInEachState(t *testing.T) {
	t.Parallel()

	many := make([]owned.Step, 0, 10)
	for index := range 10 {
		many = append(many, owned.Step{Tool: toolBash, Detail: fmt.Sprintf("run %d", index)})
	}

	cases := []struct {
		name    string
		state   progressState
		steps   []owned.Step
		note    string
		elapsed time.Duration
		want    string
	}{
		{
			"working with one step", stateWorking,
			[]owned.Step{{Tool: toolRead, Detail: fileA}},
			"", 3 * time.Second,
			"<b>Working · 1 step · 0:03</b>\n<code>Read a.go</code>",
		},
		{
			"working with a note", stateWorking,
			[]owned.Step{{Tool: toolRead, Detail: fileA}, {Tool: "Glob", Detail: ""}},
			"Checking\nthe  code", 62 * time.Second,
			"<b>Working · 2 steps · 1:02</b>\n<blockquote>Checking the code</blockquote>\n" +
				"<code>Read a.go</code>\n<code>Glob</code>",
		},
		{
			"working with more than eight steps", stateWorking, many, "", 0,
			"<b>Working · 10 steps · 0:00</b>\n2 earlier steps\n<code>Bash run 2</code>\n" +
				"<code>Bash run 3</code>\n<code>Bash run 4</code>\n<code>Bash run 5</code>\n" +
				"<code>Bash run 6</code>\n<code>Bash run 7</code>\n<code>Bash run 8</code>\n" +
				"<code>Bash run 9</code>",
		},
		{
			"working escapes tags", stateWorking,
			[]owned.Step{{Tool: toolBash, Detail: "echo <b> && x"}},
			"a < b", 0,
			"<b>Working · 1 step · 0:00</b>\n<blockquote>a &lt; b</blockquote>\n" +
				"<code>Bash echo &lt;b&gt; &amp;&amp; x</code>",
		},
		{
			"done folds all steps", stateDone,
			[]owned.Step{{Tool: toolRead, Detail: fileA}, {Tool: "Edit", Detail: "b.go"}},
			"ignored",
			72 * time.Second,
			"<b>Done · 2 steps · 1:12</b>\n<blockquote expandable><code>Read a.go</code>\n" +
				"<code>Edit b.go</code></blockquote>",
		},
		{
			"stopped folds all steps", stateStopped,
			[]owned.Step{{Tool: toolRead, Detail: fileA}},
			"", 20 * time.Second,
			"<b>Stopped · 1 step · 0:20</b>\n<blockquote expandable><code>Read a.go</code></blockquote>",
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := progressText(test.state, test.steps, test.note, test.elapsed)

			if got != test.want {
				t.Fatalf("progressText() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestProgressTextCutsANoteAndALine(t *testing.T) {
	t.Parallel()

	note := strings.Repeat("n", 400)
	detail := strings.Repeat("d", 200)

	got := progressText(stateWorking, []owned.Step{{Tool: toolBash, Detail: detail}}, note, 0)

	wantNote := "<blockquote>" + strings.Repeat("n", 299) + "…</blockquote>"
	wantLine := "<code>Bash " + strings.Repeat("d", 74) + "…</code>"

	if !strings.Contains(got, wantNote) || !strings.Contains(got, wantLine) {
		t.Fatalf("progressText() = %q, want a note of 300 and a line of 80 characters", got)
	}
}

func TestProgressTextFoldsTheOldestStepsWhenDoneDoesNotFit(t *testing.T) {
	t.Parallel()

	steps := make([]owned.Step, 0, 300)

	for index := range 300 {
		detail := fmt.Sprintf("n%d %s", index, strings.Repeat("x", 100))
		steps = append(steps, owned.Step{Tool: toolBash, Detail: detail})
	}

	got := progressText(stateDone, steps, "", time.Minute)

	plain := strings.NewReplacer("<b>", "", "</b>", "", "<blockquote expandable>", "",
		"</blockquote>", "", "<code>", "", "</code>", "").Replace(got)

	if units := len(utf16.Encode([]rune(plain))); units > 4096 {
		t.Fatalf("done text has %d units, want at most 4096", units)
	}

	if !strings.Contains(got, " earlier steps\n") || !strings.Contains(got, "Bash n299 ") ||
		strings.Contains(got, "Bash n0 ") {
		t.Fatalf("done text = %.200q, want the oldest steps folded into a count", got)
	}
}
