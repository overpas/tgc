package bot

type TextFormat int

const (
	FormatPlain TextFormat = iota
	FormatMarkdown
	FormatNotice
)

func (f TextFormat) html() bool {
	return f != FormatPlain
}
