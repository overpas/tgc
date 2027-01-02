package reconcile

import "strings"

type speechOrigin struct {
	spoken   bool
	language string
}

func typed() speechOrigin {
	return speechOrigin{spoken: false, language: ""}
}

type sessionPrompt struct {
	text    string
	ownText string
	origin  speechOrigin
}

func plainPrompt(text string) sessionPrompt {
	return sessionPrompt{text: text, ownText: text, origin: typed()}
}

func typedMessage(text string) sessionPrompt {
	return plainPrompt(withoutEscape(text))
}

func joinCaption(caption, body string) string {
	switch {
	case caption == "":
		return body
	case strings.HasPrefix(caption, "/"):
		return body + "\n" + caption
	}

	return caption + "\n" + body
}
