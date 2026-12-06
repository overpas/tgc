package bot

import (
	"slices"
	"strings"
	"unicode/utf16"
)

const blockGap = 2

type packer struct {
	limit   int
	parts   []string
	current strings.Builder
	used    int
}

func markdownParts(text string) []string {
	pack := &packer{limit: messageLimit, parts: nil, current: strings.Builder{}, used: 0}

	for _, found := range parseBlocks(text) {
		pack.add(found)
	}

	pack.flush()

	return slices.DeleteFunc(pack.parts, func(part string) bool {
		return strings.TrimSpace(visibleText(part)) == ""
	})
}

func (p *packer) flush() {
	if p.used > 0 || p.current.Len() > 0 {
		p.parts = append(p.parts, p.current.String())
	}

	p.current.Reset()

	p.used = 0
}

func (p *packer) add(found block) {
	size := found.units()

	switch {
	case p.current.Len() > 0 && p.used+blockGap+size <= p.limit:
		p.current.WriteString("\n\n" + found.html())

		p.used += blockGap + size
	case size <= p.limit:
		p.flush()
		p.current.WriteString(found.html())

		p.used = size
	default:
		p.flush()

		for _, piece := range found.split(p.limit) {
			p.flush()
			p.current.WriteString(piece.html())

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
