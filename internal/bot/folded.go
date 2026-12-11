package bot

func (q *SendQueue) SendFolded(chatID, threadID int64, line, detail string) error {
	queued := newItem(chatID, threadID, []string{foldedMarkup(line, detail)}, levelMessage)
	queued.formatted = true
	queued.silent = true

	return q.enqueue(queued)
}

func foldedMarkup(line, detail string) string {
	line = CutToOneMessage(line)
	header := escapeHTML(line)

	budget := messageLimit - utf16Units(line) - 1
	if detail == "" || budget <= utf16Units(ellipsis) {
		return header
	}

	runes := []rune(detail)
	if cut := fit(runes, budget); cut < len(runes) {
		detail = string(runes[:fit(runes, budget-utf16Units(ellipsis))]) + ellipsis
	}

	return header + "\n<blockquote expandable>" + escapeHTML(detail) + "</blockquote>"
}
