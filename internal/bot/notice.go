package bot

const noticeMark = "⚙️ "

func noticeLimit() int {
	return messageLimit - utf16Units(noticeMark)
}

func splitNotice(text string) []string {
	return splitWithin(text, noticeLimit())
}

func noticeHTML(body string) string {
	return noticeMark + "<i>" + escapeHTML(body) + "</i>"
}

func noticeWithNote(body, note string) string {
	return noticeHTML(fitPlainWithNote(body, note, messageLimit-utf16Units(noticeMark)))
}
