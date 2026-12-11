package bot

const noticeMark = "⚙️ "

func noticeParts(text string) []string {
	parts := splitWithin(text, messageLimit-utf16Units(noticeMark))

	for index, part := range parts {
		parts[index] = noticeMark + "<i>" + escapeHTML(part) + "</i>"
	}

	return parts
}
