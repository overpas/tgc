package bot

const noticeMark = "⚙️ "

type TextFormat int

const (
	FormatPlain TextFormat = iota
	FormatMarkdown
	FormatNotice
)

func (f TextFormat) html() bool {
	return f != FormatPlain
}

func noticeBody(text string) []string {
	return splitWithin(text, messageLimit-utf16Units(noticeMark))
}

func noticeHTML(body string) string {
	return noticeMark + "<i>" + escapeHTML(body) + "</i>"
}

func noticeParts(text string) []string {
	parts := noticeBody(text)

	for index, part := range parts {
		parts[index] = noticeHTML(part)
	}

	return parts
}
