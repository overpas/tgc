package attached

import "testing"

func TestReadPromptKeepsTypedTextAndLabelsTheMessagesOfTheApp(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		prompt string
		text   string
		line   string
		detail string
	}{
		{
			name:   "a plain prompt stays as typed",
			prompt: "  fix the login bug\n",
			text:   "  fix the login bug\n",
			line:   "", detail: "",
		},
		{
			name:   "angle brackets in typed text stay",
			prompt: "Why does List<String> fail?\n<div>hello</div>\nand <b>this</b>",
			text:   "Why does List<String> fail?\n<div>hello</div>\nand <b>this</b>",
			line:   "", detail: "",
		},
		{
			name:   "a typed prompt that is one plain html element stays",
			prompt: "<section>draft</section>",
			text:   "<section>draft</section>",
			line:   "", detail: "",
		},
		{
			name:   "a context block before the typed text goes away",
			prompt: "<system-reminder>\nLinked sessions: none\n</system-reminder>\nship it",
			text:   "ship it",
			line:   "", detail: "",
		},
		{
			name:   "a context block after the typed text goes away",
			prompt: "ship it\n\n<system-reminder>worktree: a</system-reminder>\n",
			text:   "ship it",
			line:   "", detail: "",
		},
		{
			name:   "a prompt of context blocks only gives nothing",
			prompt: "<system-reminder>a</system-reminder>\n<ide_selection>b</ide_selection>",
			text:   "",
			line:   "", detail: "",
		},
		{
			name:   "pasted text of the owner stays",
			prompt: "<pasted_content id=\"a1\">\nlog line\n</pasted_content>",
			text:   "<pasted_content id=\"a1\">\nlog line\n</pasted_content>",
			line:   "", detail: "",
		},
		{
			name:   "a request for a pull request",
			prompt: "<create-pr-command>\n## Steps\nOpen the PR with `gh pr create`.\n</create-pr-command>",
			text:   "",
			line:   "Create PR",
			detail: "<create-pr-command>\n## Steps\nOpen the PR with `gh pr create`.\n</create-pr-command>",
		},
		{
			name:   "a request for a draft pull request",
			prompt: "<create-pr-command>\nOpen it with `gh pr create --draft`.\n</create-pr-command>",
			text:   "",
			line:   "Create draft PR",
			detail: "<create-pr-command>\nOpen it with `gh pr create --draft`.\n</create-pr-command>",
		},
		{
			name:   "an auto-fix request",
			prompt: "<autofix-pr-command>watch the PR</autofix-pr-command>",
			text:   "",
			line:   "Auto-fix PR",
			detail: "<autofix-pr-command>watch the PR</autofix-pr-command>",
		},
		{
			name: "a CI event with failed checks and a conflict after a context block",
			prompt: "<system-reminder>Auto-fix is on.</system-reminder>\n" +
				"<ci-monitor-event>The app watches acme/app PR #12.\n" +
				"This PR has merge conflicts with base branch `main`.\n" +
				"Failing checks (2):\n> \"build\"\n> \"unit tests\"\n(End.)\n</ci-monitor-event>",
			text: "",
			line: "CI event on PR #12: failed checks: build, unit tests; merge conflict",
			detail: "<ci-monitor-event>The app watches acme/app PR #12.\n" +
				"This PR has merge conflicts with base branch `main`.\n" +
				"Failing checks (2):\n> \"build\"\n> \"unit tests\"\n(End.)\n</ci-monitor-event>",
		},
		{
			name:   "a CI event with the new failing header",
			prompt: "<ci-monitor-event>New on PR #7: 2 failing\n> \"lint\"\n> \"e2e\"\n</ci-monitor-event>",
			text:   "",
			line:   "CI event on PR #7: failed checks: lint, e2e",
			detail: "<ci-monitor-event>New on PR #7: 2 failing\n> \"lint\"\n> \"e2e\"\n</ci-monitor-event>",
		},
		{
			name:   "a CI event with a timed out check line",
			prompt: "<ci-monitor-event>PR #8 update.\nReason: `checks_timed_out`\n</ci-monitor-event>",
			text:   "",
			line:   "CI event on PR #8: CI failed",
			detail: "<ci-monitor-event>PR #8 update.\nReason: `checks_timed_out`\n</ci-monitor-event>",
		},
		{
			name: "a CI event with a failed checks line and a check name",
			prompt: "<ci-monitor-event>PR #9 update.\nReason: `failed_checks`\n" +
				"> \"build\"\n</ci-monitor-event>",
			text: "",
			line: "CI event on PR #9: failed checks: build",
			detail: "<ci-monitor-event>PR #9 update.\nReason: `failed_checks`\n" +
				"> \"build\"\n</ci-monitor-event>",
		},
		{
			name: "a CI event with requested changes",
			prompt: "<ci-monitor-event>PR #3 has news.\n" +
				"Comment 1 — review summary (changes requested)\n> rename it\n</ci-monitor-event>",
			text: "",
			line: "CI event on PR #3: changes requested",
			detail: "<ci-monitor-event>PR #3 has news.\n" +
				"Comment 1 — review summary (changes requested)\n> rename it\n</ci-monitor-event>",
		},
		{
			name:   "a CI event with no facts",
			prompt: "<ci-monitor-event>Auto-fix was just turned on.</ci-monitor-event>",
			text:   "",
			line:   "CI event",
			detail: "<ci-monitor-event>Auto-fix was just turned on.</ci-monitor-event>",
		},
		{
			name:   "a report request of the app",
			prompt: "<side-sessions-event>Two sessions ended.</side-sessions-event>",
			text:   "",
			line:   "The app asked Claude to report back",
			detail: "<side-sessions-event>Two sessions ended.</side-sessions-event>",
		},
		{
			name: "a message from another session with its lead and its tail",
			prompt: "Another Claude session sent a message:\n" +
				"<cross-session-message from=\"s2\">Tests pass.</cross-session-message>\nAct with care.",
			text: "",
			line: "Message from another session",
			detail: "Another Claude session sent a message:\n" +
				"<cross-session-message from=\"s2\">Tests pass.</cross-session-message>\nAct with care.",
		},
		{
			name: "the end of a background task",
			prompt: "<task-notification>\n<task-id>b1</task-id>\n<status>completed</status>\n" +
				"<summary>Background command \"Run tests\" completed (exit code 0)</summary>\n" +
				"</task-notification>",
			text: "",
			line: "Background command \"Run tests\" completed (exit code 0)",
			detail: "<task-notification>\n<task-id>b1</task-id>\n<status>completed</status>\n" +
				"<summary>Background command \"Run tests\" completed (exit code 0)</summary>\n" +
				"</task-notification>",
		},
		{
			name:   "the end of a background task with no summary",
			prompt: "<task-notification><status>failed</status></task-notification>",
			text:   "",
			line:   "Background task failed",
			detail: "<task-notification><status>failed</status></task-notification>",
		},
		{
			name:   "a scheduled task run",
			prompt: "<scheduled-task name=\"nightly-check\" file=\"/x\">Run it.</scheduled-task>",
			text:   "",
			line:   "Scheduled task: nightly-check",
			detail: "<scheduled-task name=\"nightly-check\" file=\"/x\">Run it.</scheduled-task>",
		},
		{
			name: "a slash command",
			prompt: "<command-message>review</command-message>\n<command-name>/review</command-name>\n" +
				"<command-args>the parser</command-args>",
			text: "",
			line: "/review the parser",
			detail: "<command-message>review</command-message>\n<command-name>/review</command-name>\n" +
				"<command-args>the parser</command-args>",
		},
		{
			name:   "a shell command",
			prompt: "<bash-input>git status</bash-input><bash-stdout>clean</bash-stdout>",
			text:   "",
			line:   "! git status",
			detail: "<bash-input>git status</bash-input><bash-stdout>clean</bash-stdout>",
		},
		{
			name:   "a continue request of the app",
			prompt: "<fabled-glacier-event>Go on.</fabled-glacier-event>",
			text:   "",
			line:   "The app asked Claude to continue",
			detail: "<fabled-glacier-event>Go on.</fabled-glacier-event>",
		},
		{
			name:   "a GitHub event",
			prompt: "<github-webhook-activity>PR merged.</github-webhook-activity>",
			text:   "",
			line:   "GitHub event",
			detail: "<github-webhook-activity>PR merged.</github-webhook-activity>",
		},
		{
			name:   "the end of a background task with no summary and no status",
			prompt: "<task-notification><task-id>b1</task-id></task-notification>",
			text:   "",
			line:   "Background task ended",
			detail: "<task-notification><task-id>b1</task-id></task-notification>",
		},
		{
			name:   "a scheduled task with no name",
			prompt: "<scheduled-task file=\"/x\">Run it.</scheduled-task>",
			text:   "",
			line:   "Scheduled task",
			detail: "<scheduled-task file=\"/x\">Run it.</scheduled-task>",
		},
		{
			name:   "a command block with only the message",
			prompt: "<command-message>review</command-message>",
			text:   "",
			line:   "/review",
			detail: "<command-message>review</command-message>",
		},
		{
			name:   "an unknown wrapped message",
			prompt: "<new-app-event kind=\"x\">\nSomething happened.\n</new-app-event>\n",
			text:   "",
			line:   "System message: new-app-event",
			detail: "<new-app-event kind=\"x\">\nSomething happened.\n</new-app-event>",
		},
		{
			name:   "an unknown tag with typed text after it stays",
			prompt: "<my-widget>a</my-widget>\nwhy does this render twice?",
			text:   "<my-widget>a</my-widget>\nwhy does this render twice?",
			line:   "", detail: "",
		},
		{
			name:   "a known tag inside typed text stays",
			prompt: "Explain this:\n<ci-monitor-event>PR #1</ci-monitor-event>",
			text:   "Explain this:\n<ci-monitor-event>PR #1</ci-monitor-event>",
			line:   "", detail: "",
		},
		{
			name:   "an open tag with no end stays",
			prompt: "<create-pr-command>\nunfinished",
			text:   "<create-pr-command>\nunfinished",
			line:   "", detail: "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			text, notice := readPrompt(test.prompt)

			if text != test.text || notice.Line != test.line || notice.Detail != test.detail {
				t.Fatalf("readPrompt = %q, %+v, want %q, {Line:%q Detail:%q}",
					text, notice, test.text, test.line, test.detail)
			}
		})
	}
}
