package bot

func foldedMarkup(line, detail string) string {
	line = cutToUnits(line, noticeLimit())
	header := noticeHTML(line)

	budget := noticeLimit() - utf16Units(line) - 1
	if detail == "" || budget <= utf16Units(ellipsis) {
		return header
	}

	return header + "\n<blockquote expandable>" + escapeHTML(cutToUnits(detail, budget)) +
		"</blockquote>"
}
