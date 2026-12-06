package bot

import (
	"strings"
	"testing"
)

func TestMarkdownRendersTelegramHTML(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		text string
		want string
	}{
		{"bold", "a **bold** and __also__ b", "a <b>bold</b> and <b>also</b> b"},
		{"italic", "an *it* and _it2_ b", "an <i>it</i> and <i>it2</i> b"},
		{"strikethrough", "x ~~gone~~ y", "x <s>gone</s> y"},
		{"inline code", "run `go test` now", "run <code>go test</code> now"},
		{"nested", "**bold *both* done**", "<b>bold <i>both</i> done</b>"},
		{"snake case stays", "use snake_case_name here", "use snake_case_name here"},
		{"spaced stars stay", "5 * 3 * 2", "5 * 3 * 2"},
		{"escaped star", `a \*b\* c`, "a *b* c"},
		{
			"link", "see [docs](https://x.org/a?b=1&c=2)",
			`see <a href="https://x.org/a?b=1&amp;c=2">docs</a>`,
		},
		{"link with a bad scheme", "[x](javascript:alert(1))", "[x](javascript:alert(1))"},
		{"heading", "## Title here\n\ntext", "<b>Title here</b>\n\ntext"},
		{"quote", "> one\n> two", "<blockquote>one\ntwo</blockquote>"},
		{"bullets", "- a\n* b\n  - c", "• a\n• b\n  • c"},
		{"numbers", "1. a\n2) b", "1. a\n2) b"},
		{"rule", "a\n\n---\n\nb", "a\n\n────────────────\n\nb"},
		{"paragraph lines", "one\ntwo", "one\ntwo"},
		{
			"escapes angle and amp", "a < b && c > d <b>x</b>",
			"a &lt; b &amp;&amp; c &gt; d &lt;b&gt;x&lt;/b&gt;",
		},
		{"code is escaped", "`<a&b>`", "<code>&lt;a&amp;b&gt;</code>"},
		{
			"fenced code with language",
			"```go\nx := a < b\n```\nafter",
			"<pre><code class=\"language-go\">x := a &lt; b</code></pre>\n\nafter",
		},
		{"fenced code without language", "```\nraw *text*\n```", "<pre>raw *text*</pre>"},
		{
			"unclosed fence keeps the text", "```py\nprint(1)\nmore",
			"<pre><code class=\"language-py\">print(1)\nmore</code></pre>",
		},
		{"unclosed bold keeps the text", "a **b c", "a **b c"},
		{
			"table with aligned columns",
			"| name | n |\n|---|---|\n| a | 100 |\n| `longer` | 2 |",
			"<pre>name   | n\n-------+----\na      | 100\nlonger | 2</pre>",
		},
		{
			"a pipe line before a rule is no table", "a | b\n---\nc",
			"a | b\n\n────────────────\n\nc",
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			parts := markdownParts(test.text)

			if len(parts) != 1 || parts[0] != test.want {
				t.Fatalf("markdownParts(%q) = %q, want [%q]", test.text, parts, test.want)
			}
		})
	}
}

func TestVisibleTextReadsEntitiesAndLinks(t *testing.T) {
	t.Parallel()

	text := visibleText(
		`<b>a &lt; b &amp; c</b> <a href="https://x.org/?a=1&amp;b=2">docs</a> <code>x</code>`,
	)

	if text != "a < b & c docs (https://x.org/?a=1&b=2) x" {
		t.Fatalf("visibleText() = %q", text)
	}
}

func TestMarkdownPartsCutBetweenBlocks(t *testing.T) {
	t.Parallel()

	first := strings.Repeat("a", 3000)
	second := strings.Repeat("b", 3000)

	parts := markdownParts(first + "\n\n" + second)

	if len(parts) != 2 || parts[0] != first || parts[1] != second {
		t.Fatalf("parts = %d, want the two paragraphs apart", len(parts))
	}
}

func TestMarkdownPartsCutALongCodeBlockAtLineBreaks(t *testing.T) {
	t.Parallel()

	line := strings.Repeat("x", 99)
	code := "```go\n" + strings.Repeat(line+"\n", 100) + "```"

	parts := markdownParts(code)

	if len(parts) != 3 {
		t.Fatalf("parts = %d, want 3", len(parts))
	}

	total := 0

	for index, part := range parts {
		if !strings.HasPrefix(part, `<pre><code class="language-go">`) ||
			!strings.HasSuffix(part, "</code></pre>") || visibleUnits(part) > 4096 {
			t.Fatalf("part %d is not a code block of at most 4096 units: %.60q", index, part)
		}

		total += strings.Count(part, line)
	}

	if total != 100 {
		t.Fatalf("code lines in parts = %d, want 100", total)
	}
}

func TestMarkdownPartsCountVisibleUTF16Units(t *testing.T) {
	t.Parallel()

	text := "**" + strings.Repeat("😀", 2100) + "**"

	parts := markdownParts(text)

	if len(parts) != 2 {
		t.Fatalf("parts = %d, want 2", len(parts))
	}

	for index, part := range parts {
		if units := visibleUnits(part); units > 4096 {
			t.Fatalf("part %d has %d units, want at most 4096", index, units)
		}
	}

	if strings.Count(visibleText(parts[0])+visibleText(parts[1]), "😀") != 2100 {
		t.Fatal("the parts lose text")
	}
}

func TestMarkdownPartsDropPartsWithNoVisibleText(t *testing.T) {
	t.Parallel()

	for _, text := range []string{"```\n```", "```go\n```", "", "  \n\n "} {
		if parts := markdownParts(text); len(parts) != 0 {
			t.Fatalf("markdownParts(%q) = %q, want no part", text, parts)
		}
	}
}

func TestMarkdownPartsCutALineLongerThanOnePartIntoPlainText(t *testing.T) {
	t.Parallel()

	text := "**" + strings.Repeat("a", 5000) + "** and [docs](https://x.org)"

	parts := markdownParts(text)

	if len(parts) != 2 || strings.Contains(parts[0]+parts[1], "<") ||
		!strings.Contains(parts[1], "docs (https://x.org)") {
		t.Fatalf("parts = %q, want plain text parts (the formatting of such a line is lost)", parts)
	}
}
