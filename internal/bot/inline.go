package bot

import (
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	doubleWidth = 2
	linkTrail   = len(`">`)
)

func EscapeHTML(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}

func escapeAttribute(text string) string {
	return strings.ReplaceAll(EscapeHTML(text), `"`, "&quot;")
}

func visibleText(markup string) string {
	var out strings.Builder

	var links []string

	for index := 0; index < len(markup); {
		switch markup[index] {
		case '<':
			end := strings.IndexByte(markup[index:], '>')
			if end < 0 {
				out.WriteString(markup[index:])

				return out.String()
			}

			links = noteLink(&out, markup[index:index+end+1], links)
			index += end + 1
		case '&':
			text, width := entityText(markup[index:])
			out.WriteString(text)

			index += width
		default:
			out.WriteByte(markup[index])

			index++
		}
	}

	return out.String()
}

func noteLink(out *strings.Builder, tag string, links []string) []string {
	const anchor = `<a href="`

	switch {
	case strings.HasPrefix(tag, anchor):
		return append(links, entityFree(tag[len(anchor):len(tag)-linkTrail]))
	case tag == "</a>" && len(links) > 0:
		out.WriteString(" (" + links[len(links)-1] + ")")

		return links[:len(links)-1]
	}

	return links
}

func entityFree(text string) string {
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&amp;", "&").Replace(text)
}

func entityText(markup string) (string, int) {
	for _, pair := range [][2]string{{"&lt;", "<"}, {"&gt;", ">"}, {"&amp;", "&"}, {"&quot;", `"`}} {
		if strings.HasPrefix(markup, pair[0]) {
			return pair[1], len(pair[0])
		}
	}

	return "&", 1
}

func visibleUnits(markup string) int {
	return utf16Units(visibleText(markup))
}

func utf16Units(text string) int {
	units := 0

	for _, r := range text {
		units += utf16.RuneLen(r)
	}

	return units
}

func renderInline(text string) string {
	var out strings.Builder

	for index := 0; index < len(text); {
		markup, next := inlineToken(text, index)
		out.WriteString(markup)

		index = next
	}

	return out.String()
}

func inlineToken(text string, index int) (string, int) {
	switch text[index] {
	case '\\':
		if index+1 < len(text) && isPunctuation(text[index+1]) {
			return EscapeHTML(text[index+1 : index+doubleWidth]), index + doubleWidth
		}
	case '`':
		return codeSpan(text, index)
	case '*', '_':
		return emphasis(text, index)
	case '~':
		return strike(text, index)
	case '[':
		return link(text, index)
	}

	return EscapeHTML(text[index : index+1]), index + 1
}

func isPunctuation(char byte) bool {
	return char < utf8.RuneSelf && unicode.IsPunct(rune(char)) ||
		strings.IndexByte("$+<=>^`|~", char) >= 0
}

func runLength(text string, index int) int {
	length := 0
	for index+length < len(text) && text[index+length] == text[index] {
		length++
	}

	return length
}

func codeSpan(text string, index int) (string, int) {
	width := runLength(text, index)

	for search := index + width; search < len(text); {
		if text[search] != '`' {
			search++

			continue
		}

		closing := runLength(text, search)
		if closing == width {
			content := text[index+width : search]
			if len(content) > 1 && content[0] == ' ' && content[len(content)-1] == ' ' {
				content = content[1 : len(content)-1]
			}

			return "<code>" + EscapeHTML(content) + "</code>", search + width
		}

		search += closing
	}

	return text[index : index+width], index + width
}

func emphasis(text string, index int) (string, int) {
	char := text[index]
	width := runLength(text, index)
	literal := text[index : index+width]
	after := index + width

	if width > emphasisBoth || after >= len(text) || unicode.IsSpace(firstRune(text[after:])) ||
		char == '_' && index > 0 && isWordRune(lastRune(text[:index])) {
		return literal, after
	}

	closing := findCloser(text, after, char, width)
	if closing < 0 {
		return literal, after
	}

	inner := renderInline(text[after:closing])
	next := closing + width

	switch width {
	case emphasisBoth:
		return "<b><i>" + inner + "</i></b>", next
	case emphasisBold:
		return "<b>" + inner + "</b>", next
	}

	return "<i>" + inner + "</i>", next
}

func findCloser(text string, from int, char byte, width int) int {
	for search := from; search < len(text); {
		if text[search] == '`' {
			search += runLength(text, search)

			continue
		}

		if text[search] != char {
			search++

			continue
		}

		run := runLength(text, search)
		next := search + run

		if run == width && search > from && !unicode.IsSpace(lastRune(text[:search])) &&
			(char != '_' || next >= len(text) || !isWordRune(firstRune(text[next:]))) {
			return search
		}

		search = next
	}

	return -1
}

func strike(text string, index int) (string, int) {
	if !strings.HasPrefix(text[index:], "~~") {
		return "~", index + 1
	}

	after := index + doubleWidth
	if after >= len(text) || unicode.IsSpace(firstRune(text[after:])) {
		return "~~", after
	}

	closing := strings.Index(text[after:], "~~")
	if closing <= 0 || unicode.IsSpace(lastRune(text[:after+closing])) {
		return "~~", after
	}

	inner := renderInline(text[after : after+closing])

	return "<s>" + inner + "</s>", after + closing + doubleWidth
}

func link(text string, index int) (string, int) {
	label, next, found := bracketed(text, index, '[', ']')
	if !found || next >= len(text) || text[next] != '(' {
		return "[", index + 1
	}

	target, end, found := bracketed(text, next, '(', ')')
	if !found {
		return "[", index + 1
	}

	address, _, _ := strings.Cut(strings.TrimSpace(target), " ")

	for _, scheme := range []string{"http://", "https://", "tg://", "mailto:"} {
		if strings.HasPrefix(strings.ToLower(address), scheme) {
			return `<a href="` + escapeAttribute(address) + `">` + renderInline(label) + "</a>", end
		}
	}

	return "[", index + 1
}

func bracketed(text string, index int, open, closing byte) (string, int, bool) {
	depth := 0

	for position := index; position < len(text); position++ {
		switch text[position] {
		case '\\':
			position++
		case open:
			depth++
		case closing:
			depth--

			if depth == 0 {
				return text[index+1 : position], position + 1, true
			}
		}
	}

	return "", 0, false
}

func firstRune(text string) rune {
	r, _ := utf8.DecodeRuneInString(text)

	return r
}

func lastRune(text string) rune {
	r, _ := utf8.DecodeLastRuneInString(text)

	return r
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
