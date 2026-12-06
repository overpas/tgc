package bot

import "testing"

func TestVisibleTextReadsEntitiesAndLinks(t *testing.T) {
	t.Parallel()

	text := visibleText(
		`<b>a &lt; b &amp; c</b> <a href="https://x.org/?a=1&amp;b=2">docs</a> <code>x</code>`,
	)

	if text != "a < b & c docs (https://x.org/?a=1&b=2) x" {
		t.Fatalf("visibleText() = %q", text)
	}
}
