package attached

import (
	"regexp"
	"strings"
)

const (
	unknownWrapLine   = "System message: "
	taskNotification  = "task-notification"
	crossSessionLead  = "Another Claude session sent a message:"
	ciEventLine       = "CI event"
	taskEndedLine     = "Background task ended"
	scheduledTaskLine = "Scheduled task"
)

var (
	openTagPattern = regexp.MustCompile(`^\s*<([a-z][a-z0-9_-]*)(\s[^<>]*)?>`)
	nameAttribute  = regexp.MustCompile(`\bname="([^"]*)"`)
	prNumber       = regexp.MustCompile(`PR #(\d+)`)
	failingHeader  = regexp.MustCompile("(?m)^(Failing checks \\(|New on PR #\\d+: \\d+ failing|" +
		"[^>\\n].*`(failed_checks|checks_timed_out)`)")
	failingCheck  = regexp.MustCompile(`(?m)^> "(.+)"\s*$`)
	mergeConflict = regexp.MustCompile(
		"(?m)^[^>\\n].*(\\bmerge conflicts? with\\b|`merge_conflict`)")
	changesRequested = regexp.MustCompile(`(?m)^Comment \d+ — review summary \(changes requested`)
)

type wrapKind struct {
	lead string
	line func(blocks []wrapBlock) string
}

func isContextTag(name string) bool {
	switch name {
	case "system-reminder", "artifact-view-context", "comment-anchor-context",
		"launch-selected-element", "mobile-simulator-selected-element", "terminal-selection",
		"preview-annotation-context", "github_issue", "browser-output", "slack_context",
		"uploaded_files", "available-deferred-tools", "new-diagnostics",
		"critical_user_preferences_reminder", "persisted-output", "mcp-resource",
		"mcp-resource-update", "mcp-polling-update", "connected_office_files", "ide_opened_file",
		"ide_selection", "ide_diagnostics", "browser_instruction", "no-action-needed",
		"comprehensive-mode-instructions", "cu_window_hints", "sync_sources",
		"user-prompt-submit-hook", "pr-created":
		return true
	}

	return false
}

func isOwnerTag(name string) bool {
	return name == "pasted_content"
}

func wrapKindOf(name string) (wrapKind, bool) {
	switch name {
	case "create-pr-command":
		return wrapKind{lead: "", line: createPRLine}, true
	case "autofix-pr-command":
		return wrapKind{lead: "", line: fixedLine("Auto-fix PR")}, true
	case "ci-monitor-event":
		return wrapKind{lead: "", line: ciLine}, true
	case "side-sessions-event":
		return wrapKind{lead: "", line: fixedLine("The app asked Claude to report back")}, true
	case "fabled-glacier-event":
		return wrapKind{lead: "", line: fixedLine("The app asked Claude to continue")}, true
	case "github-webhook-activity":
		return wrapKind{lead: "", line: fixedLine("GitHub event")}, true
	case "cross-session-message":
		return wrapKind{lead: crossSessionLead, line: fixedLine("Message from another session")}, true
	case taskNotification:
		return wrapKind{lead: "", line: taskLine}, true
	case "scheduled-task":
		return wrapKind{lead: "", line: scheduledLine}, true
	case "command-name", "command-message":
		return wrapKind{lead: "", line: commandLine}, true
	case "bash-input":
		return wrapKind{lead: "", line: shellLine}, true
	}

	return wrapKind{lead: "", line: nil}, false
}

type wrapBlock struct {
	name  string
	attrs string
	body  string
}

type promptPiece struct {
	raw   string
	block *wrapBlock
}

func readPrompt(text string) (string, Notice) {
	none := Notice{Line: "", Detail: ""}
	pieces := promptPieces(text)
	kept := make([]promptPiece, 0, len(pieces))

	for _, piece := range pieces {
		if piece.block == nil || !isContextTag(piece.block.name) {
			kept = append(kept, piece)
		}
	}

	rest := text
	if len(kept) < len(pieces) {
		rest = strings.TrimSpace(joinPieces(kept))
	}

	visible := nonBlank(kept)
	if len(visible) == 0 {
		return "", none
	}

	line, ok := wrappedLine(visible)
	if !ok {
		return rest, none
	}

	return "", Notice{Line: strings.Join(strings.Fields(line), " "), Detail: strings.TrimSpace(rest)}
}

func wrappedLine(visible []promptPiece) (string, bool) {
	first := visible[0]

	if first.block == nil {
		if len(visible) < 2 || visible[1].block == nil {
			return "", false
		}

		kind, known := wrapKindOf(visible[1].block.name)
		if !known || kind.lead == "" || strings.TrimSpace(first.raw) != kind.lead {
			return "", false
		}

		return kind.line(blocksOf(visible[1:])), true
	}

	if isOwnerTag(first.block.name) {
		return "", false
	}

	if kind, known := wrapKindOf(first.block.name); known {
		return kind.line(blocksOf(visible)), true
	}

	if len(visible) == 1 && strings.ContainsAny(first.block.name, "-_") {
		return unknownWrapLine + first.block.name, true
	}

	return "", false
}

func promptPieces(text string) []promptPiece {
	pieces := make([]promptPiece, 0)
	free := 0
	position := 0

	for position < len(text) {
		found, end, ok := blockAt(text, position)
		if ok {
			if free < position {
				pieces = append(pieces, promptPiece{raw: text[free:position], block: nil})
			}

			pieces = append(pieces, promptPiece{raw: text[position:end], block: &found})
			position, free = end, end

			continue
		}

		next := strings.IndexByte(text[position:], '\n')
		if next < 0 {
			break
		}

		position += next + 1
	}

	if free < len(text) {
		pieces = append(pieces, promptPiece{raw: text[free:], block: nil})
	}

	return pieces
}

func blockAt(text string, position int) (wrapBlock, int, bool) {
	none := wrapBlock{name: "", attrs: "", body: ""}

	match := openTagPattern.FindStringSubmatchIndex(text[position:])
	if match == nil {
		return none, 0, false
	}

	name := text[position+match[2] : position+match[3]]
	attrs := ""

	if match[4] >= 0 {
		attrs = text[position+match[4] : position+match[5]]
	}

	bodyStart := position + match[1]
	closing := "</" + name + ">"

	length := strings.Index(text[bodyStart:], closing)
	if length < 0 {
		return none, 0, false
	}

	return wrapBlock{name: name, attrs: attrs, body: text[bodyStart : bodyStart+length]},
		bodyStart + length + len(closing), true
}

func joinPieces(pieces []promptPiece) string {
	var out strings.Builder

	for _, piece := range pieces {
		out.WriteString(piece.raw)
	}

	return out.String()
}

func nonBlank(pieces []promptPiece) []promptPiece {
	visible := make([]promptPiece, 0, len(pieces))

	for _, piece := range pieces {
		if piece.block != nil || strings.TrimSpace(piece.raw) != "" {
			visible = append(visible, piece)
		}
	}

	return visible
}

func blocksOf(pieces []promptPiece) []wrapBlock {
	blocks := make([]wrapBlock, 0, len(pieces))

	for _, piece := range pieces {
		if piece.block != nil {
			blocks = append(blocks, *piece.block)
		}
	}

	return blocks
}

func fixedLine(line string) func([]wrapBlock) string {
	return func([]wrapBlock) string {
		return line
	}
}

func createPRLine(blocks []wrapBlock) string {
	if strings.Contains(blocks[0].body, "`gh pr create --draft`") {
		return "Create draft PR"
	}

	return "Create PR"
}

func ciLine(blocks []wrapBlock) string {
	found := blocks[0]

	line := ciEventLine
	if number := prNumber.FindStringSubmatch(found.body); number != nil {
		line += " on PR #" + number[1]
	}

	facts := make([]string, 0)

	if header := failingHeader.FindStringIndex(found.body); header != nil {
		matches := failingCheck.FindAllStringSubmatch(found.body[header[0]:], -1)
		checks := make([]string, 0, len(matches))

		for _, check := range matches {
			checks = append(checks, check[1])
		}

		if len(checks) > 0 {
			facts = append(facts, "failed checks: "+strings.Join(checks, ", "))
		} else {
			facts = append(facts, "CI failed")
		}
	}

	if mergeConflict.MatchString(found.body) {
		facts = append(facts, "merge conflict")
	}

	if changesRequested.MatchString(found.body) {
		facts = append(facts, "changes requested")
	}

	if len(facts) == 0 {
		return line
	}

	return line + ": " + strings.Join(facts, "; ")
}

func taskLine(blocks []wrapBlock) string {
	found := blocks[0]
	if summary := innerText(found.body, "summary"); summary != "" {
		return summary
	}

	if status := innerText(found.body, "status"); status != "" {
		return "Background task " + status
	}

	return taskEndedLine
}

func scheduledLine(blocks []wrapBlock) string {
	found := blocks[0]

	name := nameAttribute.FindStringSubmatch(found.attrs)
	if name == nil || name[1] == "" {
		return scheduledTaskLine
	}

	return scheduledTaskLine + ": " + name[1]
}

func commandLine(blocks []wrapBlock) string {
	name := bodyOf(blocks, "command-name")
	if name == "" {
		name = bodyOf(blocks, "command-message")
	}

	args := bodyOf(blocks, "command-args")

	return strings.TrimSpace("/" + strings.TrimPrefix(name, "/") + " " + args)
}

func shellLine(blocks []wrapBlock) string {
	return "! " + strings.TrimSpace(blocks[0].body)
}

func bodyOf(blocks []wrapBlock, name string) string {
	for _, found := range blocks {
		if found.name == name {
			return strings.TrimSpace(found.body)
		}
	}

	return ""
}

func innerText(text, name string) string {
	start := strings.Index(text, "<"+name+">")
	if start < 0 {
		return ""
	}

	start += len(name) + len("<>")

	length := strings.Index(text[start:], "</"+name+">")
	if length < 0 {
		return ""
	}

	return strings.TrimSpace(text[start : start+length])
}
