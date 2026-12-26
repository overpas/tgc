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

var markupTag = regexp.MustCompile(`<[^>]*>`)

func SpeakableText(markdown string) (string, bool) {
	var lines []string

	for _, found := range parseBlocks(markdown) {
		if strings.HasPrefix(found.open, "<pre>") || strings.HasPrefix(found.open, "<pre><code") {
			continue
		}

		for _, line := range found.lines {
			if line == ruleText {
				continue
			}

			plain := unescape(markupTag.ReplaceAllString(line, ""))
			plain = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(plain), "•"))

			if strings.ContainsFunc(plain, isWordRune) {
				lines = append(lines, plain)
			}
		}
	}

	return cutSpoken([]rune(strings.Join(lines, "\n")))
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
		return index+1 == len(text) || unicode.IsSpace(text[index+1])
	}

	return false
}
