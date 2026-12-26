package bot

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	listIndentWidth = 2
	ruleText        = "────────────────"
	bulletMarker    = "•"
	emphasisBold    = 2
	emphasisBoth    = 3
	indentUnit      = "  "
	oneLine         = 1
	minRuleChars    = 3
	ruleChars       = "-*_"
)

var (
	fencePattern     = regexp.MustCompile("^\\s*(`{3,}|~{3,})\\s*([^\\s`]*)")
	headingPattern   = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.*?)(?:\s+#+)?\s*$`)
	listPattern      = regexp.MustCompile(`^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$`)
	quotePattern     = regexp.MustCompile(`^\s{0,3}>\s?(.*)$`)
	separatorPattern = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)
	languagePattern  = regexp.MustCompile(`^[A-Za-z0-9_+#.-]+$`)
)

func EscapeMarkdown(text string) string {
	var out strings.Builder

	for _, char := range text {
		if strings.ContainsRune("\\`*_~[]", char) {
			out.WriteRune('\\')
		}

		out.WriteRune(char)
	}

	return out.String()
}

type block struct {
	open  string
	close string
	lines []string
}

func (b block) html() string {
	return b.open + strings.Join(b.lines, "\n") + b.close
}

func (b block) units() int {
	total := 0

	for _, line := range b.lines {
		total += visibleUnits(line)
	}

	return total + max(len(b.lines)-1, 0)
}

func blank() block {
	return block{open: "", close: "", lines: nil}
}

type blockParser func(lines []string) (block, int, bool)

func parseBlocks(text string) []block {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	parsers := []blockParser{
		parseFence, parseTable, parseHeading, parseRule, parseQuote, parseList,
	}
	blocks := make([]block, 0)

	for index := 0; index < len(lines); {
		if strings.TrimSpace(lines[index]) == "" {
			index++

			continue
		}

		found, used := parseAny(lines[index:], parsers)

		blocks = append(blocks, found)
		index += used
	}

	return blocks
}

func parseAny(lines []string, parsers []blockParser) (block, int) {
	for _, parse := range parsers {
		if parsed, consumed, ok := parse(lines); ok {
			return parsed, consumed
		}
	}

	return parseParagraph(lines, parsers)
}

func startsBlock(line string, rest []string, parsers []blockParser) bool {
	if strings.TrimSpace(line) == "" {
		return true
	}

	for _, parse := range parsers {
		if _, _, ok := parse(rest); ok {
			return true
		}
	}

	return false
}

func parseParagraph(lines []string, parsers []blockParser) (block, int) {
	found := block{open: "", close: "", lines: []string{renderInline(lines[0])}}
	used := oneLine

	for used < len(lines) && !startsBlock(lines[used], lines[used:], parsers) {
		found.lines = append(found.lines, renderInline(lines[used]))
		used++
	}

	return found, used
}

func parseFence(lines []string) (block, int, bool) {
	match := fencePattern.FindStringSubmatch(lines[0])
	if match == nil {
		return blank(), 0, false
	}

	fence := match[1]
	if fence[0] == '`' && strings.Count(lines[0], "`") > len(fence) {
		return blank(), 0, false
	}

	body := make([]string, 0)
	used := oneLine

	for used < len(lines) {
		line := lines[used]
		used++

		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
			break
		}

		body = append(body, escapeHTML(line))
	}

	opening, closing := "<pre>", "</pre>"
	if languagePattern.MatchString(match[2]) {
		opening = `<pre><code class="language-` + match[2] + `">`
		closing = "</code></pre>"
	}

	return block{open: opening, close: closing, lines: body}, used, true
}

func parseHeading(lines []string) (block, int, bool) {
	match := headingPattern.FindStringSubmatch(lines[0])
	if match == nil || match[1] == "" {
		return blank(), 0, false
	}

	return block{
		open: "", close: "", lines: []string{"<b>" + renderInline(match[1]) + "</b>"},
	}, oneLine, true
}

func parseRule(lines []string) (block, int, bool) {
	trimmed := strings.ReplaceAll(strings.TrimSpace(lines[0]), " ", "")
	if len(trimmed) < minRuleChars || strings.Trim(trimmed, trimmed[:1]) != "" ||
		!strings.Contains(ruleChars, trimmed[:1]) {
		return blank(), 0, false
	}

	return block{open: "", close: "", lines: []string{ruleText}}, oneLine, true
}

func parseQuote(lines []string) (block, int, bool) {
	if !quotePattern.MatchString(lines[0]) {
		return blank(), 0, false
	}

	found := block{open: "<blockquote>", close: "</blockquote>", lines: nil}
	used := 0

	for used < len(lines) {
		match := quotePattern.FindStringSubmatch(lines[used])
		if match == nil {
			break
		}

		found.lines = append(found.lines, renderInline(match[1]))
		used++
	}

	return found, used, true
}

func parseList(lines []string) (block, int, bool) {
	if !listPattern.MatchString(lines[0]) {
		return blank(), 0, false
	}

	found := block{open: "", close: "", lines: nil}
	used := 0

	for used < len(lines) {
		line := lines[used]

		if match := listPattern.FindStringSubmatch(line); match != nil {
			marker := match[2]
			if strings.ContainsAny(marker, "-*+") {
				marker = bulletMarker
			}

			found.lines = append(
				found.lines, indentOf(match[1])+marker+" "+renderInline(match[3]),
			)
			used++

			continue
		}

		if strings.TrimSpace(line) == "" || !unicode.IsSpace(rune(line[0])) {
			break
		}

		found.lines = append(
			found.lines, indentOf(line[:len(line)-len(strings.TrimLeft(line, " \t"))])+
				renderInline(strings.TrimSpace(line)),
		)
		used++
	}

	return found, used, true
}

func indentOf(space string) string {
	width := len(strings.ReplaceAll(space, "\t", indentUnit))

	return strings.Repeat(indentUnit, width/listIndentWidth)
}

func parseTable(lines []string) (block, int, bool) {
	if len(lines) < 2 || !strings.Contains(lines[0], "|") || !separatorPattern.MatchString(lines[1]) ||
		!strings.Contains(lines[1], "|") {
		return blank(), 0, false
	}

	rows := [][]string{splitCells(lines[0])}
	used := 2

	for used < len(lines) && strings.Contains(lines[used], "|") {
		rows = append(rows, splitCells(lines[used]))
		used++
	}

	return block{open: "<pre>", close: "</pre>", lines: alignRows(rows)}, used, true
}

func splitCells(line string) []string {
	trimmed := strings.TrimSpace(line)
	trimmed = strings.TrimPrefix(trimmed, "|")
	trimmed = strings.TrimSuffix(trimmed, "|")
	cells := strings.Split(strings.ReplaceAll(trimmed, `\|`, "\x00"), "|")

	noise := strings.NewReplacer("`", "", "**", "")

	for index, cell := range cells {
		cells[index] = noise.Replace(strings.TrimSpace(strings.ReplaceAll(cell, "\x00", "|")))
	}

	return cells
}

func alignRows(rows [][]string) []string {
	columns := 0
	for _, row := range rows {
		columns = max(columns, len(row))
	}

	widths := make([]int, columns)

	for _, row := range rows {
		for index, cell := range row {
			widths[index] = max(widths[index], utf8.RuneCountInString(cell))
		}
	}

	lines := make([]string, 0, len(rows)+1)

	for index, row := range rows {
		lines = append(lines, escapeHTML(formatRow(row, widths)))

		if index == 0 {
			dashes := make([]string, len(widths))
			for column, width := range widths {
				dashes[column] = strings.Repeat("-", width)
			}

			lines = append(lines, strings.Join(dashes, "-+-"))
		}
	}

	return lines
}

func formatRow(row []string, widths []int) string {
	cells := make([]string, len(widths))

	for index, width := range widths {
		cell := ""
		if index < len(row) {
			cell = row[index]
		}

		cells[index] = cell + strings.Repeat(" ", width-utf8.RuneCountInString(cell))
	}

	return strings.TrimRight(strings.Join(cells, " | "), " ")
}
