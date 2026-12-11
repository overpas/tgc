package bot

const noticeMark = "⚙️ "

func noticeBody(text string) []string {
	return splitWithin(text, messageLimit-utf16Units(noticeMark))
}

func noticeHTML(body string) string {
	return noticeMark + "<i>" + escapeHTML(body) + "</i>"
}
