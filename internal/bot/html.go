package bot

import (
	"strings"
	"unicode/utf16"
)

const linkTrail = len(`">`)

func escapeHTML(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}

func escapeAttribute(text string) string {
	return strings.ReplaceAll(escapeHTML(text), `"`, "&quot;")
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
			text, width := decodeEntity(markup[index:])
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
		return append(links, unescape(tag[len(anchor):len(tag)-linkTrail]))
	case tag == "</a>" && len(links) > 0:
		out.WriteString(" (" + links[len(links)-1] + ")")

		return links[:len(links)-1]
	}

	return links
}

func unescape(text string) string {
	var out strings.Builder

	for index := 0; index < len(text); {
		if text[index] != '&' {
			out.WriteByte(text[index])

			index++

			continue
		}

		decoded, width := decodeEntity(text[index:])
		out.WriteString(decoded)

		index += width
	}

	return out.String()
}

func decodeEntity(markup string) (string, int) {
	entities := [][2]string{{"&lt;", "<"}, {"&gt;", ">"}, {"&amp;", "&"}, {"&quot;", `"`}}

	for _, pair := range entities {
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
		units += unitWidth(r)
	}

	return units
}

func unitWidth(r rune) int {
	return utf16.RuneLen(r)
}
