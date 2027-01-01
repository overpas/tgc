package bot

import (
	"errors"
	"testing"
)

func TestARevisionKeepsItsTextOrRendersItsFormat(t *testing.T) {
	const source = "`/a` <b>"

	t.Parallel()

	plain, plainErr := revisedText(Revision{Text: source, Rows: nil, Format: FormatPlain})
	markdown, markdownErr := revisedText(Revision{Text: source, Rows: nil, Format: FormatMarkdown})

	if errors.Join(plainErr, markdownErr) != nil || plain != source ||
		markdown != "<code>/a</code> &lt;b&gt;" {
		t.Fatalf("texts = %q and %q", plain, markdown)
	}
}
