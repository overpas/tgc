package attached

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/overpas/tgc/internal/session/owned"
)

const (
	skillName   = "deploy"
	skillLine   = skillName + " prod"
	mcpName     = "plugin:acme:ask (MCP)"
	compactName = "compact"
	effortName  = "effort"
)

func TestOnlyACommandThatIsSafeAtTheDeskReachesTheSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		line        string
		wantCommand string
		wantArgs    string
		wantRefusal string
	}{
		{
			name: "a skill", line: skillLine,
			wantCommand: skillName, wantArgs: "prod",
			wantRefusal: "",
		},
		{
			name: "an MCP name with arguments", line: mcpName + " why now",
			wantCommand: mcpName, wantArgs: "why now",
			wantRefusal: "",
		},
		{
			name: "a tested command", line: compactName,
			wantCommand: compactName, wantArgs: "",
			wantRefusal: "",
		},
		{
			name: "effort with an argument", line: effortName + " high",
			wantCommand: effortName, wantArgs: "high",
			wantRefusal: "",
		},
		{
			name: "effort with no argument", line: effortName,
			wantCommand: "", wantArgs: "",
			wantRefusal: "/effort works only at the desk, because it can open a window there.",
		},
		{
			name: "a window", line: "config",
			wantCommand: "", wantArgs: "",
			wantRefusal: "/config works only at the desk, because it can open a window there.",
		},
		{
			name: "an alias", line: "cost",
			wantCommand: "", wantArgs: "",
			wantRefusal: "This session has no command /cost.",
		},
		{
			name: "a longer name", line: "deployment",
			wantCommand: "", wantArgs: "",
			wantRefusal: "This session has no command /deployment.",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			queues := newPromptQueues(promptTiming{
				pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
			}, func(context.Context, string) bool { return false })
			_, _ = queues.next(t.Context(), t.Context(), "a")
			queues.list(t.Context(), t.Context(), "a", []owned.Command{
				{Name: skillName, Description: "", Origin: owned.OriginOwner},
				{Name: mcpName, Description: "", Origin: owned.OriginPlugin},
				{Name: compactName, Description: "", Origin: owned.OriginAgent},
				{Name: effortName, Description: "", Origin: owned.OriginAgent},
				{Name: "config", Description: "", Origin: owned.OriginAgent},
			})

			err := queues.offerCommand("a", test.line, func(CommandResult) {})
			prompt, found := queues.next(t.Context(), t.Context(), "a")

			if test.wantRefusal != "" {
				if err == nil || err.Error() != test.wantRefusal || found {
					t.Fatalf("error = %v, handed = %v, want %q", err, found, test.wantRefusal)
				}

				return
			}

			if err != nil || !found || prompt.command != test.wantCommand || prompt.args != test.wantArgs {
				t.Fatalf("error = %v, handed = %+v", err, prompt)
			}
		})
	}
}

func TestPromptsAndCommandsOfOneSessionLeaveInOrderAndNeverToAnother(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	skill := []owned.Command{{Name: skillName, Description: "", Origin: owned.OriginOwner}}

	_, _ = queues.next(t.Context(), t.Context(), "a")
	_, _ = queues.next(t.Context(), t.Context(), "b")
	queues.list(t.Context(), t.Context(), "a", skill)

	errs := []error{
		queues.offer("a", "first", func(PromptResult) {}),
		queues.offerCommand("a", skillName, func(CommandResult) {}),
		queues.offer("a", "last", func(PromptResult) {}),
	}
	refused := queues.offerCommand("b", skillName, func(CommandResult) {})

	var got []string

	for range 3 {
		prompt, found := queues.next(t.Context(), t.Context(), "a")
		if found {
			got = append(got, prompt.text+prompt.command)
		}
	}

	_, foundB := queues.next(t.Context(), t.Context(), "b")

	if errors.Join(errs...) != nil || !errors.Is(refused, errNoCommands) || foundB ||
		!slices.Equal(got, []string{"first", skillName, "last"}) {
		t.Fatalf("errors = %v %v, got = %v, b = %v", errs, refused, got, foundB)
	}
}

func TestASessionAfterAClearKeepsItsListAndItsWaitingMessages(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	results := make(chan CommandResult, 1)

	_, _ = queues.next(t.Context(), t.Context(), "old")
	queues.list(t.Context(), t.Context(), "old",
		[]owned.Command{{Name: "clear", Description: "", Origin: owned.OriginAgent}})

	offered := queues.offerCommand("old", "clear", func(result CommandResult) { results <- result })
	clearing, _ := queues.next(t.Context(), t.Context(), "old")
	waiting := queues.offer("old", "after", func(PromptResult) {})

	queues.finish("old", clearing.id, CommandResult{
		Entered: true, Unknown: false, Text: "", SessionID: "new",
	})

	list, listErr := queues.catalog("new")
	after, found := queues.next(t.Context(), t.Context(), "new")

	if offered != nil || waiting != nil || listErr != nil || len(list) != 1 || !found ||
		after.text != "after" || (<-results).SessionID != "new" {
		t.Fatalf("errors = %v %v %v, list = %v, after = %v", offered, waiting, listErr, list, found)
	}
}

func TestAResultGivesItsTextElseTheEntriesForTheOwner(t *testing.T) {
	t.Parallel()

	withText := resultRequest{
		Session: "a", ID: "1", Entered: true, Text: "done", Context: []string{"other"},
		Unknown: false, SessionNow: "a",
	}.result()
	withContext := resultRequest{
		Session: "a", ID: "1", Entered: true, Text: "",
		Context: []string{"<system-reminder>hidden</system-reminder>", "## Context", "more"},
		Unknown: false, SessionNow: "a",
	}.result()

	if withText.Text != "done" || withContext.Text != "## Context\nmore" {
		t.Fatalf("texts = %q and %q", withText.Text, withContext.Text)
	}
}
