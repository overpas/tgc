package reconcile

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	latestSteps    = 8
	noteLimit      = 300
	lineLimit      = 80
	messageUnits   = 4096
	earlierReserve = 40
	secondsInMin   = 60
	ellipsis       = "…"
)

type progressState int

const (
	stateWorking progressState = iota
	stateDone
	stateStopped
)

func (s progressState) label() string {
	switch s {
	case stateDone:
		return "Done"
	case stateStopped:
		return "Stopped"
	case stateWorking:
	}

	return "Working"
}

func progressText(
	state progressState, steps []owned.Step, note string, elapsed time.Duration,
) string {
	count := fmt.Sprintf("%d steps", len(steps))
	if len(steps) == 1 {
		count = "1 step"
	}

	seconds := int(elapsed.Seconds())
	plainHeader := fmt.Sprintf("%s · %s · %d:%02d", state.label(), count, seconds/secondsInMin,
		seconds%secondsInMin)
	header := "<b>" + bot.EscapeHTML(plainHeader) + "</b>"

	if state == stateWorking {
		return workingText(header, steps, note)
	}

	return foldedText(header, plainHeader, steps)
}

func workingText(header string, steps []owned.Step, note string) string {
	var out strings.Builder

	out.WriteString(header)

	if text := cutText(strings.Join(strings.Fields(note), " "), noteLimit); text != "" {
		out.WriteString("\n<blockquote>" + bot.EscapeHTML(text) + "</blockquote>")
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

func foldedText(header, plainHeader string, steps []owned.Step) string {
	lines := make([]string, len(steps))
	sizes := make([]int, len(steps))
	total := unitsOf(plainHeader) + 1

	for index, folded := range steps {
		lines[index] = stepLine(folded)
		sizes[index] = unitsOf(stepPlain(folded)) + 1
		total += sizes[index]
	}

	first := 0

	if total > messageUnits {
		budget := messageUnits - unitsOf(plainHeader) - 1 - earlierReserve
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

func stepPlain(shown owned.Step) string {
	return cutText(strings.Join(strings.Fields(shown.Tool+" "+shown.Detail), " "), lineLimit)
}

func stepLine(shown owned.Step) string {
	return "<code>" + bot.EscapeHTML(stepPlain(shown)) + "</code>"
}

func cutText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}

	return string(runes[:limit-1]) + ellipsis
}

func unitsOf(text string) int {
	units := 0

	for _, char := range text {
		units += utf16.RuneLen(char)
	}

	return units
}
