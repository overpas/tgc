package bot

type TextFormat int

const (
	FormatPlain TextFormat = iota
	FormatMarkdown
	FormatNotice
)

func (f TextFormat) sendsHTML() bool {
	return f != FormatPlain
}
