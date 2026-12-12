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
	limit         int
	parts         []string
	current       strings.Builder
	used          int
	currentBlocks []block
	partBlocks    [][]block
}

func newPacker(limit int) *packer {
	return &packer{
		limit: limit, parts: nil, current: strings.Builder{}, used: 0,
		currentBlocks: nil, partBlocks: nil,
	}
}

func markdownPartsAndLastBlocks(text string) ([]string, []block) {
	pack := newPacker(messageLimit)

	for _, found := range parseBlocks(text) {
		pack.add(found)
	}

	pack.flush()

	parts := make([]string, 0, len(pack.parts))
	keptBlocks := make([][]block, 0, len(pack.parts))

	for index, part := range pack.parts {
		if strings.TrimSpace(visibleText(part)) != "" {
			parts = append(parts, part)
			keptBlocks = append(keptBlocks, pack.partBlocks[index])
		}
	}

	if len(keptBlocks) == 0 {
		return parts, nil
	}

	return parts, keptBlocks[len(keptBlocks)-1]
}

func (p *packer) flush() {
	if p.used > 0 || p.current.Len() > 0 {
		p.parts = append(p.parts, p.current.String())
		p.partBlocks = append(p.partBlocks, p.currentBlocks)
	}

	p.currentBlocks = nil

	p.current.Reset()

	p.used = 0
}

func (p *packer) add(found block) {
	size := found.units()

	switch {
	case p.current.Len() > 0 && p.used+blockGap+size <= p.limit:
		p.current.WriteString("\n\n" + found.html())

		p.currentBlocks = append(p.currentBlocks, found)

		p.used += blockGap + size
	case size <= p.limit:
		p.flush()
		p.current.WriteString(found.html())

		p.currentBlocks = append(p.currentBlocks, found)
		p.used = size
	default:
		p.flush()

		for _, piece := range found.split(p.limit) {
			p.flush()
			p.current.WriteString(piece.html())

			p.currentBlocks = append(p.currentBlocks, piece)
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

func SplitText(text string) []string {
	return splitWithin(text, messageLimit)
}

func splitWithin(text string, limit int) []string {
	parts := make([]string, 0)
	rest := []rune(text)

	for {
		window := fit(rest, limit)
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
	return cutToUnits(text, messageLimit)
}

func cutToUnits(text string, limit int) string {
	runes := []rune(text)
	if fit(runes, limit) == len(runes) {
		return text
	}

	return string(runes[:fit(runes, limit-utf16Units(ellipsis))]) + ellipsis
}

func FoldSpace(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func Shorten(text string, limit int) string {
	return cutText(FoldSpace(text), limit)
}

func fitWithNote(part string, blocks []block, note string, format TextFormat) string {
	switch format {
	case FormatPlain:
		return fitPlainWithNote(part, note, messageLimit)
	case FormatNotice:
		return noticeWithNote(part, note)
	case FormatMarkdown:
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

func fitPlainWithNote(part, note string, limit int) string {
	suffix := "\n\n" + note
	if utf16Units(part)+utf16Units(suffix) <= limit {
		return part + suffix
	}

	budget := limit - utf16Units(suffix)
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
