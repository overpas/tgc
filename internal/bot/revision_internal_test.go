package bot

import "testing"

func TestARevisionKeepsItsTextOrRendersItsFormat(t *testing.T) {
	const source = "`/a` <b>"

	t.Parallel()

	plain := revisedText(Revision{Text: source, Rows: nil, Format: FormatPlain})
	markdown := revisedText(Revision{Text: source, Rows: nil, Format: FormatMarkdown})

	if plain != source || markdown != "<code>/a</code> &lt;b&gt;" {
		t.Fatalf("texts = %q and %q", plain, markdown)
	}
}
