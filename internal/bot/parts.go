package bot

import (
	"slices"
	"strings"
	"unicode/utf16"
)

const (
	blockGap     = 2
	messageLimit = 4096
)

type packer struct {
	limit   int
	parts   []string
	current strings.Builder
	used    int
	members []block
	last    []block
}

func newPacker(limit int) *packer {
	return &packer{
		limit: limit, parts: nil, current: strings.Builder{}, used: 0, members: nil, last: nil,
	}
}

func markdownMessage(text string) ([]string, []block) {
	pack := newPacker(messageLimit)

	for _, found := range parseBlocks(text) {
		pack.add(found)
	}

	pack.flush()

	return slices.DeleteFunc(pack.parts, func(part string) bool {
		return strings.TrimSpace(visibleText(part)) == ""
	}), pack.last
}

func (p *packer) flush() {
	if p.used > 0 || p.current.Len() > 0 {
		p.parts = append(p.parts, p.current.String())
		p.last = p.members
	}

	p.members = nil

	p.current.Reset()

	p.used = 0
}

func (p *packer) add(found block) {
	size := found.units()

	switch {
	case p.current.Len() > 0 && p.used+blockGap+size <= p.limit:
		p.current.WriteString("\n\n" + found.html())

		p.members = append(p.members, found)

		p.used += blockGap + size
	case size <= p.limit:
		p.flush()
		p.current.WriteString(found.html())

		p.members = append(p.members, found)
		p.used = size
	default:
		p.flush()

		for _, piece := range found.split(p.limit) {
			p.flush()
			p.current.WriteString(piece.html())

			p.members = append(p.members, piece)
			p.used = piece.units()
		}
	}
}

func (b block) split(limit int) []block {
	pieces := make([]block, 0)
	current := block{open: b.open, close: b.close, lines: nil}
	used := 0

	for _, line := range b.lines {
		for _, cut := range cutLine(line, limit) {
			size := visibleUnits(cut)
			gap := 0

			if len(current.lines) > 0 {
				gap = 1
			}

			if used+gap+size > limit {
				pieces = append(pieces, current)
				current = block{open: b.open, close: b.close, lines: nil}
				used, gap = 0, 0
			}

			current.lines = append(current.lines, cut)
			used += gap + size
		}
	}

	return append(pieces, current)
}

func cutLine(line string, limit int) []string {
	if visibleUnits(line) <= limit {
		return []string{line}
	}

	pieces := make([]string, 0)
	units := 0

	var piece strings.Builder

	for _, char := range visibleText(line) {
		width := utf16.RuneLen(char)
		if units+width > limit {
			pieces = append(pieces, escapeHTML(piece.String()))
			piece.Reset()

			units = 0
		}

		piece.WriteRune(char)

		units += width
	}

	return append(pieces, escapeHTML(piece.String()))
}

func split(text string) []string {
	parts := make([]string, 0)
	rest := []rune(text)

	for {
		window := fit(rest, messageLimit)
		if window == len(rest) {
			break
		}

		cut, skip := window, 0

		if index := lastLineBreak(rest[:window]); index > 0 {
			cut, skip = index, 1
		}

		parts = append(parts, string(rest[:cut]))
		rest = rest[cut+skip:]
	}

	return append(parts, string(rest))
}

func fit(text []rune, limit int) int {
	units := 0

	for index, r := range text {
		units += utf16.RuneLen(r)
		if units > limit {
			return index
		}
	}

	return len(text)
}

func lastLineBreak(text []rune) int {
	for index, t := range slices.Backward(text) {
		if t == '\n' {
			return index
		}
	}

	return -1
}

func FitsOneMessage(text string) bool {
	return utf16Units(text) <= messageLimit
}

func CutToOneMessage(text string) string {
	runes := []rune(text)
	cut := fit(runes, messageLimit-1)

	if cut == len(runes) {
		return text
	}

	return string(runes[:cut]) + ellipsis
}

func Shorten(text string, limit int) string {
	return cutText(strings.Join(strings.Fields(text), " "), limit)
}

func fitWithNote(part string, blocks []block, note string, formatted bool) string {
	if !formatted {
		return fitPlainWithNote(part, note)
	}

	suffix := "\n\n" + escapeHTML(note)

	if visibleUnits(part)+visibleUnits(suffix) <= messageLimit {
		return part + suffix
	}

	budget := messageLimit - visibleUnits(suffix)
	if budget < 1 {
		return escapeHTML(note)
	}

	pack := newPacker(budget)
	for _, found := range blocks {
		pack.add(found)
	}

	pack.flush()

	if len(pack.parts) > 0 {
		part = pack.parts[0]
	}

	return part + suffix
}

func fitPlainWithNote(part, note string) string {
	suffix := "\n\n" + note
	if utf16Units(part)+utf16Units(suffix) <= messageLimit {
		return part + suffix
	}

	budget := messageLimit - utf16Units(suffix)
	if budget < 1 {
		return note
	}

	runes := []rune(part)
	cut := fit(runes, budget)

	if index := lastLineBreak(runes[:cut]); index > 0 {
		cut = index
	}

	return string(runes[:cut]) + suffix
}
