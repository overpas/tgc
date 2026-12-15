package bot

import (
	"fmt"
	"strings"
	"time"
)

type Step struct {
	Tool   string
	Detail string
}

const (
	latestSteps     = 8
	noteLimit       = 300
	lineLimit       = 80
	earlierReserve  = 40
	secondsInMin    = 60
	ellipsis        = "…"
	NotFollowedText = "Not followed: tgc stopped."
)

type ProgressState int

const (
	ProgressWorking ProgressState = iota
	ProgressDone
	ProgressStopped
	ProgressWaitsAtDesk
	ProgressNotFollowed
	ProgressWaitsForYou
)

func (s ProgressState) live() bool {
	return s == ProgressWorking || s == ProgressWaitsAtDesk || s == ProgressWaitsForYou
}

func (s ProgressState) label() string {
	switch s {
	case ProgressDone:
		return "Done"
	case ProgressStopped:
		return "Stopped"
	case ProgressWaitsAtDesk:
		return "Waits for you at the desk"
	case ProgressWaitsForYou:
		return "Waits for you"
	case ProgressNotFollowed:
		return NotFollowedText
	case ProgressWorking:
	}

	return "Working"
}

func ProgressMarkup(
	state ProgressState, steps []Step, note string, elapsed time.Duration,
) string {
	count := fmt.Sprintf("%d steps", len(steps))
	if len(steps) == 1 {
		count = "1 step"
	}

	seconds := int(elapsed.Seconds())
	plainHeader := fmt.Sprintf("%s · %s · %d:%02d", state.label(), count, seconds/secondsInMin,
		seconds%secondsInMin)
	header := "<b>" + escapeHTML(plainHeader) + "</b>"

	if state.live() {
		return workingText(header, steps, note)
	}

	return foldedText(header, plainHeader, steps)
}

func workingText(header string, steps []Step, note string) string {
	var out strings.Builder

	out.WriteString(header)

	if text := cutText(strings.Join(strings.Fields(note), " "), noteLimit); text != "" {
		out.WriteString("\n<blockquote>" + escapeHTML(text) + "</blockquote>")
	}

	shown := steps[max(len(steps)-latestSteps, 0):]

	if hidden := len(steps) - len(shown); hidden > 0 {
		out.WriteString("\n" + earlierText(hidden))
	}

	for _, shownStep := range shown {
		out.WriteString("\n" + stepLine(shownStep))
	}

	return out.String()
}

func foldedText(header, plainHeader string, steps []Step) string {
	if len(steps) == 0 {
		return header
	}

	lines := make([]string, len(steps))
	sizes := make([]int, len(steps))
	total := utf16Units(plainHeader) + 1

	for index, folded := range steps {
		lines[index] = stepLine(folded)
		sizes[index] = utf16Units(stepPlain(folded)) + 1
		total += sizes[index]
	}

	first := 0

	if total > messageLimit {
		budget := messageLimit - utf16Units(plainHeader) - 1 - earlierReserve
		first = len(steps)

		for first > 0 && budget >= sizes[first-1] {
			first--
			budget -= sizes[first]
		}
	}

	var out strings.Builder

	out.WriteString(header + "\n<blockquote expandable>")

	if first > 0 {
		out.WriteString(earlierText(first) + "\n")
	}

	out.WriteString(strings.Join(lines[first:], "\n") + "</blockquote>")

	return out.String()
}

func earlierText(hidden int) string {
	if hidden == 1 {
		return "1 earlier step"
	}

	return fmt.Sprintf("%d earlier steps", hidden)
}

func stepPlain(shown Step) string {
	return Shorten(shown.Tool+" "+shown.Detail, lineLimit)
}

func stepLine(shown Step) string {
	return "<code>" + escapeHTML(stepPlain(shown)) + "</code>"
}

func cutText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}

	return string(runes[:limit-1]) + ellipsis
}
