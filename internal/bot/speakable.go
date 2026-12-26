package bot

import (
	"regexp"
	"strings"
	"unicode"
)

const (
	spokenLimit = 1800
	wideUnits   = 3
)

var (
	markupTag    = regexp.MustCompile(`<[^>]*>`)
	quoteMarkers = regexp.MustCompile(`^(\s*>\s?)+`)
)

func SpeakableText(markdown string) (string, bool) {
	var lines []string

	for _, found := range parseBlocks(withoutSilentParts(markdown)) {
		for _, line := range found.lines {
			plain := unescape(markupTag.ReplaceAllString(line, ""))
			plain = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(plain), bulletMarker))

			if strings.ContainsFunc(plain, isWordRune) {
				lines = append(lines, plain)
			}
		}
	}

	return cutSpoken([]rune(strings.Join(lines, "\n")))
}

func withoutSilentParts(markdown string) string {
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	kept := make([]string, 0, len(lines))

	for index := 0; index < len(lines); {
		plain := quoteMarkers.ReplaceAllString(lines[index], "")
		rest := lines[index:]

		if plain != lines[index] {
			rest = quotedLines(rest)
		}

		used := silentLines(rest)
		if used == 0 {
			kept = append(kept, plain)
			index++

			continue
		}

		kept = append(kept, "")
		index += used
	}

	return strings.Join(kept, "\n")
}

func quotedLines(lines []string) []string {
	var quoted []string

	for _, line := range lines {
		if !quoteMarkers.MatchString(line) {
			break
		}

		quoted = append(quoted, quoteMarkers.ReplaceAllString(line, ""))
	}

	return quoted
}

func silentLines(lines []string) int {
	unmarked := append([]string{listPattern.ReplaceAllString(lines[0], "$3")}, lines[1:]...)

	if _, used, fenced := parseFence(unmarked); fenced {
		return used
	}

	for _, parse := range []blockParser{parseTable, parseRule} {
		if _, used, found := parse(lines); found {
			return used
		}
	}

	return 0
}

func cutSpoken(text []rune) (string, bool) {
	window := spokenWindow(text)
	if window == len(text) {
		return string(text), false
	}

	cut := 0

	for index := range window {
		if endsSentence(text, index) {
			cut = index + 1
		}
	}

	if cut == 0 {
		cut = window

		for index := range window {
			if unicode.IsSpace(text[index]) {
				cut = index
			}
		}
	}

	return strings.TrimSpace(string(text[:cut])), true
}

func spokenWindow(text []rune) int {
	units := 0

	for index, char := range text {
		units++

		if unicode.In(char, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			units += wideUnits - 1
		}

		if units > spokenLimit {
			return index
		}
	}

	return len(text)
}

func endsSentence(text []rune, index int) bool {
	switch text[index] {
	case '\n', '。', '！', '？':
		return true
	case '.', '!', '?':
		return (index+1 == len(text) || unicode.IsSpace(text[index+1])) && !endsListNumber(text, index)
	}

	return false
}

func endsListNumber(text []rune, index int) bool {
	if text[index] != '.' {
		return false
	}

	start := index
	for start > 0 && unicode.IsDigit(text[start-1]) {
		start--
	}

	return start < index && (start == 0 || text[start-1] == '\n')
}
