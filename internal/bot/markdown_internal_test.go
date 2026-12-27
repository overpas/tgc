package bot

import "testing"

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
		{
			"inline code in three backticks at the start of a line",
			"```npm i``` installs\n\nThe end.",
			"<code>npm i</code> installs\n\nThe end.",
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

			parts, _ := markdownPartsAndLastBlocks(test.text)

			if len(parts) != 1 || parts[0] != test.want {
				t.Fatalf("markdownPartsAndLastBlocks(%q) = %q, want [%q]", test.text, parts, test.want)
			}
		})
	}
}

func TestEscapeMarkdownKeepsTextLiteral(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		text string
	}{
		{"marks", "a *b* _c_ ~d~ `e`"},
		{"link brackets", "[name](https://x.y)"},
		{"backslash", `a\b`},
		{"plain", "plain words"},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := renderInline(EscapeMarkdown(test.text))

			if want := escapeHTML(test.text); got != want {
				t.Fatalf("renderInline(EscapeMarkdown(%q)) = %q, want %q", test.text, got, want)
			}
		})
	}
}
